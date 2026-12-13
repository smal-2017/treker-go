package main

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"treker-go/internal/domain"
)

const (
	demBlockSize    = 2048
	demBlockX       = 28
	demBlockY       = 32
	demSpacingX     = 24
	demSpacingY     = 28
	// demHeader is the byte where the height samples begin: the 22-byte
	// prefix is Q(8) bitmap + i(4) lat + i(4) lon + H(2) crc + H(2) version + H(2) spacing.
	demHeader = 22
	demScale        = 0.011131884502145034
	profileStepM    = 40.0
	profileMaxSteps = 8000
)

var demName = regexp.MustCompile(`(?i)^([NS])(\d{2})([EW])(\d{3})$`)

type demTile struct {
	south, west int
	path        string
}

type demGrid struct {
	z           []int16
	z32         []float32
	rows, cols  int
	south, west float64
	north, east float64
	spacing     float64
	kind        string
}

type demCache struct {
	mu    sync.Mutex
	dir   string
	index map[[2]int]demTile
	grids map[[2]int]*demGrid
	cogs  map[[2]int]*cogDEM
}

func newDemCache() *demCache {
	return &demCache{grids: map[[2]int]*demGrid{}, cogs: map[[2]int]*cogDEM{}}
}

func (c *demCache) setDir(dir string) (int, error) {
	tiles, err := listDemTiles(dir)
	if err != nil {
		return 0, err
	}
	if len(tiles) == 0 {
		return 0, nil
	}
	c.mu.Lock()
	c.dir = dir
	c.index = map[[2]int]demTile{}
	c.grids = map[[2]int]*demGrid{}
	c.cogs = map[[2]int]*cogDEM{}
	for _, tile := range tiles {
		c.index[[2]int{tile.south, tile.west}] = tile
	}
	c.mu.Unlock()
	return len(tiles), nil
}

func listDemTiles(dir string) ([]demTile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	byCell := map[[2]int]demTile{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		stem := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		var lat, lon int
		switch ext {
		case ".dat":
			match := demName.FindStringSubmatch(stem)
			if match == nil {
				continue
			}
			lat, _ = strconv.Atoi(match[2])
			lon, _ = strconv.Atoi(match[4])
			if strings.EqualFold(match[1], "S") {
				lat = -lat
			}
			if strings.EqualFold(match[3], "W") {
				lon = -lon
			}
		case ".tif", ".tiff":
			var ok bool
			lat, lon, ok = parseCopernicusName(stem)
			if !ok {
				continue
			}
		default:
			continue
		}
		key := [2]int{lat, lon}
		tile := demTile{south: lat, west: lon, path: filepath.Join(dir, entry.Name())}
		// Copernicus covers the same 1° cell more densely than .DAT, so it wins.
		if prev, exists := byCell[key]; exists && ext == ".dat" && isCopernicusPath(prev.path) {
			continue
		}
		byCell[key] = tile
	}
	tiles := make([]demTile, 0, len(byCell))
	for _, tile := range byCell {
		tiles = append(tiles, tile)
	}
	return tiles, nil
}

func isCopernicusPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".tif" || ext == ".tiff"
}

func (c *demCache) ready() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.index) > 0
}

func (c *demCache) grid(south, west int) *demGrid {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := [2]int{south, west}
	if grid, ok := c.grids[key]; ok {
		return grid
	}
	tile, ok := c.index[key]
	if !ok {
		c.grids[key] = nil
		return nil
	}
	path := tile.path
	c.mu.Unlock()
	var grid *demGrid
	var err error
	if isCopernicusPath(path) {
		grid, err = readCopernicus(path, south, west)
	} else {
		grid, err = readDem(path, south, west)
	}
	if err != nil {
		grid = nil
	}
	c.mu.Lock()
	if c.index == nil || c.index[key].path != path {
		// The folder changed while the file was being read; drop the result.
		return nil
	}
	c.grids[key] = grid
	return grid
}

func readDem(path string, south, west int) (*demGrid, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blocks := len(data) / demBlockSize
	type cell struct{ gx, gy int }
	found := map[cell][]int16{}
	spacing := 30
	maxGX, maxGY := 0, 0
	for i := 0; i < blocks; i++ {
		block := data[i*demBlockSize : (i+1)*demBlockSize]
		// Header is Q i i H H H: bitmap(0), lat(8), lon(12), crc(16), version(18), spacing(20).
		// Heights start right after it, at byte 22.
		if len(block) < demHeader+demBlockX*demBlockY*2+4 {
			continue
		}
		version := binary.LittleEndian.Uint16(block[18:20])
		step := binary.LittleEndian.Uint16(block[20:22])
		if version == 0 && step == 0 {
			continue
		}
		if step != 0 {
			spacing = int(step)
		}
		heights := make([]int16, demBlockX*demBlockY)
		for n := 0; n < len(heights); n++ {
			off := demHeader + n*2
			heights[n] = int16(binary.LittleEndian.Uint16(block[off : off+2]))
		}
		meta := demHeader + demBlockX*demBlockY*2
		gx := int(binary.LittleEndian.Uint16(block[meta : meta+2]))
		gy := int(binary.LittleEndian.Uint16(block[meta+2 : meta+4]))
		found[cell{gx, gy}] = heights
		if gx > maxGX {
			maxGX = gx
		}
		if gy > maxGY {
			maxGY = gy
		}
	}
	if len(found) == 0 {
		return nil, os.ErrInvalid
	}
	rows := maxGX*demSpacingX + demBlockX
	cols := maxGY*demSpacingY + demBlockY
	grid := make([]int16, rows*cols)
	for cell, heights := range found {
		r0 := cell.gx * demSpacingX
		c0 := cell.gy * demSpacingY
		for r := 0; r < demBlockX; r++ {
			copy(grid[(r0+r)*cols+c0:(r0+r)*cols+c0+demBlockY], heights[r*demBlockY:(r+1)*demBlockY])
		}
	}
	return &demGrid{
		z: grid, rows: rows, cols: cols,
		south: float64(south), west: float64(west), north: float64(south) + 1, east: float64(west) + 1,
		spacing: float64(spacing), kind: "dat",
	}, nil
}

func (g *demGrid) sample(lat, lon float64) (float64, bool) {
	if g == nil {
		return 0, false
	}
	if g.kind == "copernicus" {
		return g.sampleCopernicus(lat, lon)
	}
	north, east := g.north, g.east
	if north == 0 && east == 0 {
		north, east = g.south+1, g.west+1
	}
	if lat < g.south || lat > north || lon < g.west || lon > east {
		return 0, false
	}
	lat1 := int64(math.Round(g.south * 1e7))
	lon1 := int64(math.Round(g.west * 1e7))
	dlat := int64(math.Round(lat*1e7)) - lat1
	dlon := int64(math.Round(lon*1e7)) - lon1
	cos := math.Cos(((lat + g.south) * 0.5) * math.Pi / 180)
	if cos < 0.01 {
		cos = 0.01
	}
	ix := float64(dlat) * demScale / g.spacing
	iy := float64(dlon) * demScale * cos / g.spacing
	if ix < 0 || iy < 0 || ix >= float64(g.rows-1) || iy >= float64(g.cols-1) {
		return 0, false
	}
	// Rows in a .DAT grid run south to north, opposite to Copernicus.
	r := ix
	c := iy
	r0, c0 := int(math.Floor(r)), int(math.Floor(c))
	if r0 < 0 || c0 < 0 || r0 >= g.rows-1 || c0 >= g.cols-1 {
		return 0, false
	}
	dr, dc := r-float64(r0), c-float64(c0)
	at := func(row, col int) float64 { return float64(g.z[row*g.cols+col]) }
	z00, z01, z10, z11 := at(r0, c0), at(r0, c0+1), at(r0+1, c0), at(r0+1, c0+1)
	// .DAT marks missing heights as -32768; skip any sample that touches one.
	if z00 <= -32000 || z01 <= -32000 || z10 <= -32000 || z11 <= -32000 {
		return 0, false
	}
	value := z00*(1-dr)*(1-dc) + z01*(1-dr)*dc + z10*dr*(1-dc) + z11*dr*dc
	return value, true
}

func (g *demGrid) sampleCopernicus(lat, lon float64) (float64, bool) {
	north, east := g.north, g.east
	if north == 0 {
		north = g.south + 1
	}
	if east == 0 {
		east = g.west + 1
	}
	if lat < g.south || lat > north || lon < g.west || lon > east || g.rows < 2 || g.cols < 2 {
		return 0, false
	}
	latStep := (north - g.south) / float64(g.rows)
	lonStep := (east - g.west) / float64(g.cols)
	r := (north-lat)/latStep - 0.5
	c := (lon-g.west)/lonStep - 0.5
	if r < 0 {
		r = 0
	}
	if c < 0 {
		c = 0
	}
	maxR := float64(g.rows-1) - 1e-6
	maxC := float64(g.cols-1) - 1e-6
	if r > maxR {
		r = maxR
	}
	if c > maxC {
		c = maxC
	}
	r0 := int(math.Floor(r))
	c0 := int(math.Floor(c))
	if r0 > g.rows-2 {
		r0 = g.rows - 2
	}
	if c0 > g.cols-2 {
		c0 = g.cols - 2
	}
	if r0 < 0 || c0 < 0 {
		return 0, false
	}
	dr := r - float64(r0)
	dc := c - float64(c0)
	at := func(row, col int) float64 { return float64(g.z32[row*g.cols+col]) }
	z00, z01, z10, z11 := at(r0, c0), at(r0, c0+1), at(r0+1, c0), at(r0+1, c0+1)
	if z00 < -400 || z01 < -400 || z10 < -400 || z11 < -400 {
		return 0, false
	}
	value := z00*(1-dr)*(1-dc) + z01*(1-dr)*dc + z10*dr*(1-dc) + z11*dr*dc
	return value, true
}

type profilePoint struct {
	DistanceKm float64 `json:"distanceKm"`
	Elevation  float64 `json:"elevation"`
	Ok         bool    `json:"ok"`
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
}

type profileVertex struct {
	DistanceKm float64 `json:"distanceKm"`
	Elevation  float64 `json:"elevation"`
	Ok         bool    `json:"ok"`
	Mark       float64 `json:"mark"`
	MarkOk     bool    `json:"markOk"`
}

type profileDTO struct {
	OK       bool            `json:"ok"`
	Name     string          `json:"name"`
	Error    string          `json:"error"`
	Missing  int             `json:"missing"`
	LengthKm float64         `json:"lengthKm"`
	Source   string          `json:"source"`
	Points   []profilePoint  `json:"points"`
	Vertices []profileVertex `json:"vertices"`
}

func (a *app) SetDemFolder(path string) viewDTO {
	count, err := a.dem.setDir(path)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil || count == 0 {
		a.errText = "В папке нет тайлов рельефа (.DAT или Copernicus .tif)"
		a.status = a.errText
		return a.snapshotLocked()
	}
	a.demDir = path
	a.errText = ""
	a.status = "Рельеф: " + path + " (" + itoa(count) + " тайлов)"
	a.persistLocked()
	return a.snapshotLocked()
}

func (c *demCache) sampleMany(lats, lons []float64) ([]float64, []bool) {
	out := make([]float64, len(lats))
	ok := make([]bool, len(lats))
	type group struct {
		idxs []int
		lats []float64
		lons []float64
	}
	groups := map[[2]int]*group{}
	for i := range lats {
		if i >= len(lons) {
			break
		}
		key := [2]int{int(math.Floor(lats[i])), int(math.Floor(lons[i]))}
		item := groups[key]
		if item == nil {
			item = &group{}
			groups[key] = item
		}
		item.idxs = append(item.idxs, i)
		item.lats = append(item.lats, lats[i])
		item.lons = append(item.lons, lons[i])
	}
	for key, item := range groups {
		values, hits := c.sampleCell(key[0], key[1], item.lats, item.lons)
		for n, idx := range item.idxs {
			if n < len(hits) && hits[n] {
				out[idx] = values[n]
				ok[idx] = true
			}
		}
	}
	return out, ok
}

func (c *demCache) sampleCell(south, west int, lats, lons []float64) ([]float64, []bool) {
	if cog := c.cog(south, west); cog != nil {
		return cog.sample(lats, lons)
	}
	grid := c.grid(south, west)
	out := make([]float64, len(lats))
	ok := make([]bool, len(lats))
	for i := range lats {
		if i >= len(lons) {
			break
		}
		out[i], ok[i] = grid.sample(lats[i], lons[i])
	}
	return out, ok
}

func (c *demCache) cog(south, west int) *cogDEM {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := [2]int{south, west}
	if cog, ok := c.cogs[key]; ok {
		return cog
	}
	tile, ok := c.index[key]
	if !ok || !isCopernicusPath(tile.path) {
		c.cogs[key] = nil
		return nil
	}
	path := tile.path
	c.mu.Unlock()
	cog, err := openCog(path, south, west)
	if err != nil {
		cog = nil
	}
	c.mu.Lock()
	if c.index == nil || c.index[key].path != path {
		return nil
	}
	c.cogs[key] = cog
	return cog
}

func (c *demCache) clear() {
	c.mu.Lock()
	c.dir = ""
	c.index = map[[2]int]demTile{}
	c.grids = map[[2]int]*demGrid{}
	c.cogs = map[[2]int]*cogDEM{}
	c.mu.Unlock()
}

func (a *app) PickDemFolder() string {
	return pickFolder(a.hwnd(), "Каталог тайлов рельефа (.DAT или Copernicus)")
}

func (a *app) TrackProfile(id int) profileDTO {
	a.mu.Lock()
	track := a.find(id)
	if track == nil || len(track.Points) < 2 {
		a.mu.Unlock()
		return profileDTO{Error: "Выберите трек хотя бы из двух точек"}
	}
	name := track.Name
	src := append([]domainPoint(nil), toDomain(track.Points)...)
	source := a.onlineRelief
	a.mu.Unlock()
	if source == "" && (a.dem == nil || !a.dem.ready()) {
		return profileDTO{Error: "Укажите в настройках автономную карту рельефа или онлайн-рельеф"}
	}
	// This binding is called from the WebView thread. Sampling tiles or the
	// network here would stop the window from painting until it returns.
	return a.profileInBackground(name, src, source)
}

// profileInBackground samples elevations off the UI thread and opens the
// profile window when the result is ready.
func (a *app) profileInBackground(name string, src []domainPoint, source string) profileDTO {
	if a.ui == nil {
		return profileDTO{Error: "Окно программы ещё не готово"}
	}
	local := a.dem != nil && a.dem.ready()
	go func() {
		var dto profileDTO
		if local {
			dto = buildProfile(name, src, a.dem.sampleMany)
			dto.Source = "локальные тайлы"
		} else {
			var err error
			dto, err = buildOnlineProfile(name, src, source)
			if err != nil {
				dto = profileDTO{Error: err.Error()}
			}
		}
		a.ui(func() {
			if !dto.OK {
				messageBox("Разрез", dto.Error)
				return
			}
			if err := a.openProfileWindow(dto); err != nil {
				messageBox("Разрез", err.Error())
			}
		})
	}()
	return profileDTO{OK: true, Name: name}
}

type domainPoint struct {
	Lat, Lon float64
	Mark     float64
	MarkOk   bool
}

func toDomain(points []domain.Point) []domainPoint {
	out := make([]domainPoint, len(points))
	for i, point := range points {
		mark, ok := parseMark(point.Comment)
		out[i] = domainPoint{Lat: point.Lat, Lon: point.Lon, Mark: mark, MarkOk: ok}
	}
	return out
}

func parseMark(text string) (float64, bool) {
	text = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(text, ",", ".")))
	for _, suffix := range []string{"м.", "м", "m.", "m"} {
		if strings.HasSuffix(text, suffix) {
			text = strings.TrimSpace(strings.TrimSuffix(text, suffix))
			break
		}
	}
	if text == "" {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}
