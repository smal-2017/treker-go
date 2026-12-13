package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanTiles(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "tiles", "5", "12")
	if err := os.MkdirAll(file, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(file, "7.jpg"), []byte("jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	scan := ScanTiles(root)
	if !scan.OK || scan.MinZoom != 5 || scan.MaxZoom != 5 || scan.Ext != ".jpg" || scan.Count != 1 {
		t.Fatalf("%+v", scan)
	}
	if ScanTiles(filepath.Join(root, "missing")).OK {
		t.Fatal("missing folder reported tiles")
	}
}

func TestValidTilePath(t *testing.T) {
	if !validTilePath("5/12/7.jpg") {
		t.Fatal("plain tile rejected")
	}
	for _, bad := range []string{"../5/1.png", `5\1.png`, "5//1.png", "C:/x.png", "5/../1.png"} {
		if validTilePath(bad) {
			t.Fatal("accepted", bad)
		}
	}
}
