package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestBlitScreen(t *testing.T) {
	img, err := blitScreen(0, 0, 64, 48)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 48 {
		t.Fatalf("bounds %v", img.Bounds())
	}
	path := filepath.Join(t.TempDir(), "shot.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		t.Fatal(err)
	}
	file.Close()
}
