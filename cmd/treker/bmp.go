package main

import (
	"encoding/binary"
	"image"
	"io"
)

// writeBMP writes a 24-bit uncompressed bitmap. Padding rows to 4 bytes.
func writeBMP(w io.Writer, img image.Image) error {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	stride := (width*3 + 3) &^ 3
	pixels := make([]byte, stride*height)
	for y := 0; y < height; y++ {
		row := pixels[(height-1-y)*stride:]
		for x := 0; x < width; x++ {
			r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			i := x * 3
			row[i] = byte(b >> 8)
			row[i+1] = byte(g >> 8)
			row[i+2] = byte(r >> 8)
		}
	}
	header := make([]byte, 54)
	header[0], header[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(header[2:], uint32(54+len(pixels)))
	binary.LittleEndian.PutUint32(header[10:], 54)
	binary.LittleEndian.PutUint32(header[14:], 40)
	binary.LittleEndian.PutUint32(header[18:], uint32(width))
	binary.LittleEndian.PutUint32(header[22:], uint32(height))
	binary.LittleEndian.PutUint16(header[26:], 1)
	binary.LittleEndian.PutUint16(header[28:], 24)
	binary.LittleEndian.PutUint32(header[34:], uint32(len(pixels)))
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(pixels)
	return err
}
