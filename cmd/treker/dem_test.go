package main

import (
	"math"
	"os"
	"testing"
)

func TestReadCopernicusTile(t *testing.T) {
	path := `D:\PROEKT\TERRAINCopernicus\Copernicus_DSM_COG_10_N37_00_E049_00_DEM.tif`
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	grid, err := readCopernicus(path, 37, 49)
	if err != nil {
		t.Fatal(err)
	}
	if grid.rows != 3600 || grid.cols != 3600 || grid.kind != "copernicus" {
		t.Fatalf("grid %s %dx%d", grid.kind, grid.rows, grid.cols)
	}
	checks := []struct {
		lat, lon float64
		want     float64
	}{
		{37.5, 49.5, -28},
		{37.0, 49.0, 1577.623911877196},
		{38.0, 50.0, -28},
		{37.25, 49.75, 3.6387550830841064},
		{37.1, 49.2, 875.3553924559217},
	}
	for _, check := range checks {
		value, ok := grid.sample(check.lat, check.lon)
		if !ok {
			t.Fatalf("miss %v %v", check.lat, check.lon)
		}
		if math.Abs(value-check.want) > 0.05 {
			t.Fatalf("%v %v got %v want %v", check.lat, check.lon, value, check.want)
		}
	}
}

func TestCogSamplesMatchFullTile(t *testing.T) {
	path := `D:\PROEKT\TERRAINCopernicus\Copernicus_DSM_COG_10_N37_00_E049_00_DEM.tif`
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	cog, err := openCog(path, 37, 49)
	if err != nil {
		t.Fatal(err)
	}
	lats := []float64{37.5, 37.0, 38.0, 37.25, 37.1}
	lons := []float64{49.5, 49.0, 50.0, 49.75, 49.2}
	values, ok := cog.sample(lats, lons)
	want := []float64{-28, 1577.623911877196, -28, 3.6387550830841064, 875.3553924559217}
	for i, expected := range want {
		if !ok[i] || math.Abs(values[i]-expected) > 0.05 {
			t.Fatalf("%d got %v %v want %v", i, values[i], ok[i], expected)
		}
	}
	if len(cog.tiles) > 4 {
		t.Fatalf("decoded %d tiles, want only the tiles under the samples", len(cog.tiles))
	}
}

func TestReadDemTile(t *testing.T) {
	path := `D:\PROEKT\TERRAIN\N37E050.DAT`
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	grid, err := readDem(path, 37, 50)
	if err != nil {
		t.Fatal(err)
	}
	if grid.rows < 100 || grid.cols < 100 {
		t.Fatalf("grid %dx%d", grid.rows, grid.cols)
	}
	value, ok := grid.sample(37.5, 50.5)
	if !ok {
		t.Fatalf("sample missed the tile rows=%d cols=%d spacing=%v", grid.rows, grid.cols, grid.spacing)
	}
	if value < -500 || value > 9000 {
		t.Fatalf("elevation %v", value)
	}
}
