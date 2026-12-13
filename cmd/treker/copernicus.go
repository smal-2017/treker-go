package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Copernicus DEM GeoTIFF: 1° cell, north at the top, float32 metres.
// Files from the local catalog are tiled, little-endian, zlib, predictor 3.
var copName = regexp.MustCompile(`(?i)^Copernicus_DSM_COG_\d+_([NS])(\d{2})_(\d{2})_([EW])(\d{3})_(\d{2})_DEM$`)

func parseCopernicusName(stem string) (south, west int, ok bool) {
	match := copName.FindStringSubmatch(stem)
	if match == nil {
		return 0, 0, false
	}
	lat, _ := strconv.Atoi(match[2])
	lon, _ := strconv.Atoi(match[5])
	if strings.EqualFold(match[1], "S") {
		lat = -lat
	}
	if strings.EqualFold(match[4], "W") {
		lon = -lon
	}
	return lat, lon, true
}

type cogDEM struct {
	file                   *os.File
	data                   []byte
	width, height          int
	tileW, tileH           int
	colsTiles              int
	compression, predictor int
	offsets, counts        []int
	south, west            float64
	north, east            float64
	mu                     sync.Mutex
	tiles                  map[int][]float32
}

func openCog(path string, south, west int) (*cogDEM, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	data, err := syscallMmap(file, int(info.Size()))
	if err != nil {
		file.Close()
		return nil, err
	}
	ifd, err := readTIFFIFD(data)
	if err != nil {
		file.Close()
		return nil, err
	}
	north, east := float64(south)+1, float64(west)+1
	southF, westF := float64(south), float64(west)
	if math.Abs(ifd.south-southF) > 1e-3 || math.Abs(ifd.west-westF) > 1e-3 ||
		math.Abs(ifd.north-north) > 1e-3 || math.Abs(ifd.east-east) > 1e-3 {
		southF, westF, north, east = ifd.south, ifd.west, ifd.north, ifd.east
	}
	return &cogDEM{
		file: file, data: data, width: ifd.width, height: ifd.height,
		tileW: ifd.tileW, tileH: ifd.tileH, colsTiles: (ifd.width + ifd.tileW - 1) / ifd.tileW,
		compression: ifd.compression, predictor: ifd.predictor,
		offsets: ifd.offsets, counts: ifd.counts,
		south: southF, west: westF, north: north, east: east,
		tiles: map[int][]float32{},
	}, nil
}

func (c *cogDEM) tile(index int) ([]float32, error) {
	// Several profiles can sample the same tile at once, so the decoded-tile
	// cache needs its own lock. The compressed bytes are read-only and stay
	// outside it, so only one goroutine decodes a given tile.
	c.mu.Lock()
	if tile, ok := c.tiles[index]; ok {
		c.mu.Unlock()
		return tile, nil
	}
	c.mu.Unlock()
	if index < 0 || index >= len(c.offsets) || index >= len(c.counts) {
		return nil, os.ErrInvalid
	}
	off, count := c.offsets[index], c.counts[index]
	if off < 0 || count < 0 || off+count > len(c.data) {
		return nil, os.ErrInvalid
	}
	tile, err := decodeTIFFTile(c.data[off:off+count], c.compression, c.predictor, c.tileW, c.tileH)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if existing, ok := c.tiles[index]; ok {
		c.mu.Unlock()
		return existing, nil
	}
	c.tiles[index] = tile
	c.mu.Unlock()
	return tile, nil
}

func (c *cogDEM) at(row, col int) (float64, bool) {
	if row < 0 || col < 0 || row >= c.height || col >= c.width {
		return 0, false
	}
	tx, ty := col/c.tileW, row/c.tileH
	tile, err := c.tile(ty*c.colsTiles + tx)
	if err != nil {
		return 0, false
	}
	value := tile[(row-ty*c.tileH)*c.tileW+(col-tx*c.tileW)]
	if value < -400 || value > 9000 {
		return 0, false
	}
	return float64(value), true
}

func (c *cogDEM) sample(lats, lons []float64) ([]float64, []bool) {
	out := make([]float64, len(lats))
	ok := make([]bool, len(lats))
	if c.height < 2 || c.width < 2 {
		return out, ok
	}
	latStep := (c.north - c.south) / float64(c.height)
	lonStep := (c.east - c.west) / float64(c.width)
	for i := range lats {
		if i >= len(lons) {
			break
		}
		lat, lon := lats[i], lons[i]
		if lat < c.south || lat > c.north || lon < c.west || lon > c.east {
			continue
		}
		r := (c.north-lat)/latStep - 0.5
		col := (lon-c.west)/lonStep - 0.5
		if r < 0 {
			r = 0
		}
		if col < 0 {
			col = 0
		}
		maxR := float64(c.height-1) - 1e-6
		maxC := float64(c.width-1) - 1e-6
		if r > maxR {
			r = maxR
		}
		if col > maxC {
			col = maxC
		}
		r0, c0 := int(math.Floor(r)), int(math.Floor(col))
		if r0 > c.height-2 {
			r0 = c.height - 2
		}
		if c0 > c.width-2 {
			c0 = c.width - 2
		}
		z00, a := c.at(r0, c0)
		z01, b := c.at(r0, c0+1)
		z10, d := c.at(r0+1, c0)
		z11, e := c.at(r0+1, c0+1)
		if !(a && b && d && e) {
			continue
		}
		dr, dc := r-float64(r0), col-float64(c0)
		out[i] = z00*(1-dr)*(1-dc) + z01*(1-dr)*dc + z10*dr*(1-dc) + z11*dr*dc
		ok[i] = true
	}
	return out, ok
}

func syscallMmap(file *os.File, size int) ([]byte, error) {
	if size <= 0 {
		return nil, os.ErrInvalid
	}
	handle, err := windows.CreateFileMapping(windows.Handle(file.Fd()), nil, windows.PAGE_READONLY, 0, 0, nil)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(handle)
	addr, err := windows.MapViewOfFile(handle, windows.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		return nil, err
	}
	defer windows.UnmapViewOfFile(addr)
	// Copy out of the OS mapping into memory the garbage collector owns.
	// unsafe.Slice is sound here: MapViewOfFile just returned addr for exactly
	// `size` bytes, and the copy below does not keep a reference to it.
	buf := make([]byte, size)
	copy(buf, unsafe.Slice((*byte)(unsafe.Pointer(addr)), size))
	return buf, nil
}

func readCopernicus(path string, south, west int) (*demGrid, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ifd, err := readTIFFIFD(data)
	if err != nil {
		return nil, err
	}
	if ifd.width < 2 || ifd.height < 2 || ifd.tileW < 1 || ifd.tileH < 1 || len(ifd.offsets) == 0 {
		return nil, os.ErrInvalid
	}
	colsTiles := (ifd.width + ifd.tileW - 1) / ifd.tileW
	grid := make([]float32, ifd.width*ifd.height)
	for i, off := range ifd.offsets {
		if i >= len(ifd.counts) || off < 0 || ifd.counts[i] < 0 || off+ifd.counts[i] > len(data) {
			return nil, os.ErrInvalid
		}
		tile, err := decodeTIFFTile(data[off:off+ifd.counts[i]], ifd.compression, ifd.predictor, ifd.tileW, ifd.tileH)
		if err != nil {
			return nil, err
		}
		tx := i % colsTiles
		ty := i / colsTiles
		x0 := tx * ifd.tileW
		y0 := ty * ifd.tileH
		w := ifd.tileW
		if x0+w > ifd.width {
			w = ifd.width - x0
		}
		h := ifd.tileH
		if y0+h > ifd.height {
			h = ifd.height - y0
		}
		for row := 0; row < h; row++ {
			copy(grid[(y0+row)*ifd.width+x0:(y0+row)*ifd.width+x0+w], tile[row*ifd.tileW:row*ifd.tileW+w])
		}
	}
	for i, value := range grid {
		if math.IsNaN(float64(value)) || value < -400 || value > 9000 {
			grid[i] = -9999
		}
	}
	north := float64(south) + 1
	east := float64(west) + 1
	if math.Abs(ifd.south-float64(south)) > 1e-3 || math.Abs(ifd.west-float64(west)) > 1e-3 ||
		math.Abs(ifd.north-north) > 1e-3 || math.Abs(ifd.east-east) > 1e-3 {
		southF, westF, north, east := ifd.south, ifd.west, ifd.north, ifd.east
		return &demGrid{
			z32: grid, rows: ifd.height, cols: ifd.width,
			south: southF, west: westF, north: north, east: east, kind: "copernicus",
		}, nil
	}
	return &demGrid{
		z32: grid, rows: ifd.height, cols: ifd.width,
		south: float64(south), west: float64(west), north: north, east: east, kind: "copernicus",
	}, nil
}

type tiffIFD struct {
	width, height   int
	tileW, tileH    int
	compression     int
	predictor       int
	offsets, counts []int
	south, west     float64
	north, east     float64
}

func readTIFFIFD(data []byte) (tiffIFD, error) {
	var out tiffIFD
	if len(data) < 8 || string(data[:2]) != "II" || binary.LittleEndian.Uint16(data[2:4]) != 42 {
		return out, os.ErrInvalid
	}
	ifd := int(binary.LittleEndian.Uint32(data[4:8]))
	if ifd < 8 || ifd+2 > len(data) {
		return out, os.ErrInvalid
	}
	count := int(binary.LittleEndian.Uint16(data[ifd : ifd+2]))
	tags := map[uint16]tiffValue{}
	pos := ifd + 2
	for i := 0; i < count; i++ {
		if pos+12 > len(data) {
			return out, os.ErrInvalid
		}
		tag := binary.LittleEndian.Uint16(data[pos : pos+2])
		kind := binary.LittleEndian.Uint16(data[pos+2 : pos+4])
		n := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		raw := data[pos+8 : pos+12]
		tags[tag] = tiffValue{kind: kind, count: n, raw: raw, file: data}
		pos += 12
	}
	out.width = tags[256].intAt(0)
	out.height = tags[257].intAt(0)
	out.compression = tags[259].intAt(0)
	out.predictor = tags[317].intAt(0)
	out.tileW = tags[322].intAt(0)
	out.tileH = tags[323].intAt(0)
	out.offsets = tags[324].ints()
	out.counts = tags[325].ints()
	scale := tags[33550].float64s()
	tie := tags[33922].float64s()
	if len(scale) < 2 || len(tie) < 5 || out.width < 2 || out.height < 2 {
		return out, os.ErrInvalid
	}
	out.west = tie[3]
	out.north = tie[4]
	out.east = out.west + scale[0]*float64(out.width)
	out.south = out.north - scale[1]*float64(out.height)
	if tags[339].intAt(0) != 0 && tags[339].intAt(0) != 3 {
		return out, os.ErrInvalid
	}
	if tags[258].intAt(0) != 0 && tags[258].intAt(0) != 32 {
		return out, os.ErrInvalid
	}
	return out, nil
}

type tiffValue struct {
	kind  uint16
	count int
	raw   []byte
	file  []byte
}

func (v tiffValue) payload() []byte {
	size := tiffTypeSize(v.kind) * v.count
	if size <= 4 {
		if size < 0 {
			size = 0
		}
		if size > len(v.raw) {
			size = len(v.raw)
		}
		return v.raw[:size]
	}
	if len(v.raw) < 4 || len(v.file) < 4 {
		return nil
	}
	off := int(binary.LittleEndian.Uint32(v.raw))
	if off < 0 || off+size > len(v.file) {
		return nil
	}
	return v.file[off : off+size]
}

func tiffTypeSize(kind uint16) int {
	switch kind {
	case 1, 2, 6, 7:
		return 1
	case 3, 8:
		return 2
	case 4, 9, 11:
		return 4
	case 5, 10, 12:
		return 8
	default:
		return 0
	}
}

func (v tiffValue) intAt(index int) int {
	buf := v.payload()
	size := tiffTypeSize(v.kind)
	if size == 0 || index < 0 || (index+1)*size > len(buf) {
		return 0
	}
	off := index * size
	switch v.kind {
	case 1, 7:
		return int(buf[off])
	case 3:
		return int(binary.LittleEndian.Uint16(buf[off:]))
	case 4:
		return int(binary.LittleEndian.Uint32(buf[off:]))
	case 8:
		return int(int16(binary.LittleEndian.Uint16(buf[off:])))
	case 9:
		return int(int32(binary.LittleEndian.Uint32(buf[off:])))
	default:
		return 0
	}
}

func (v tiffValue) ints() []int {
	if v.count <= 0 {
		return nil
	}
	out := make([]int, v.count)
	for i := 0; i < v.count; i++ {
		out[i] = v.intAt(i)
	}
	return out
}

func (v tiffValue) float64s() []float64 {
	buf := v.payload()
	if v.kind != 12 || len(buf) < 8 {
		return nil
	}
	n := len(buf) / 8
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(buf[i*8:]))
	}
	return out
}

func decodeTIFFTile(blob []byte, compression, predictor, tileW, tileH int) ([]float32, error) {
	raw := blob
	if compression == 8 {
		reader, err := zlib.NewReader(bytes.NewReader(blob))
		if err != nil {
			return nil, err
		}
		decoded, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			return nil, err
		}
		raw = decoded
	} else if compression != 1 {
		return nil, os.ErrInvalid
	}
	rowBytes := tileW * 4
	if len(raw) < rowBytes*tileH {
		return nil, os.ErrInvalid
	}
	if predictor == 3 {
		raw = undoFloatPredictor(raw, tileW, tileH)
	}
	out := make([]float32, tileW*tileH)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return out, nil
}

// undoFloatPredictor reverses TIFF predictor 3 (floating point) for 32-bit
// little-endian samples, one row at a time. Byte order of the planes is
// high-byte first, matching the Copernicus COG tiles.
func undoFloatPredictor(src []byte, tileW, tileH int) []byte {
	rowBytes := tileW * 4
	out := make([]byte, rowBytes*tileH)
	acc := make([]byte, rowBytes)
	for row := 0; row < tileH; row++ {
		copy(acc, src[row*rowBytes:(row+1)*rowBytes])
		for i := 1; i < rowBytes; i++ {
			acc[i] = acc[i] + acc[i-1]
		}
		dest := out[row*rowBytes : (row+1)*rowBytes]
		for i := 0; i < tileW; i++ {
			for b := 0; b < 4; b++ {
				dest[4*i+b] = acc[(3-b)*tileW+i]
			}
		}
	}
	return out
}
