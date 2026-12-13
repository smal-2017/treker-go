package domain

import (
	"math"
	"strings"
	"testing"
)

func TestHaversineOneDegreeEquator(t *testing.T) {
	length := HaversineM(0, 0, 0, 1)
	if math.Abs(length-111195)/111195 > 0.005 {
		t.Fatalf("got %v, want ~111195", length)
	}
	formatted := FormatLength(length)
	if !strings.HasSuffix(formatted, "км") {
		t.Fatalf("format %q", formatted)
	}
	if FormatLength(320) != "320.0 м" && FormatLength(320) != "320 м" {
		// TZ FR-7: metres below 1000 are "X.X м".
		t.Fatalf("format metres %q", FormatLength(320))
	}
	if FormatLength(320.04) != "320.0 м" {
		t.Fatalf("format 320.04 = %q", FormatLength(320.04))
	}
}

func TestBBoxAndLength(t *testing.T) {
	pts := []Point{
		{Lat: 55, Lon: 37, Comment: "100"},
		{Lat: 56, Lon: 38, Comment: "нет"},
		{Lat: 54.5, Lon: 39, Comment: "120"},
	}
	b := BBox(pts)
	if !b.OK || b.South != 54.5 || b.West != 37 || b.North != 56 || b.East != 39 {
		t.Fatalf("%+v", b)
	}
	if BBox(nil).OK {
		t.Fatal("empty bbox should be invalid")
	}
	if TrackLengthM(pts[:1]) != 0 {
		t.Fatal("single point has no length")
	}
}

func TestValidLatLon(t *testing.T) {
	if !ValidLatLon(90, 180) || !ValidLatLon(-90, -180) {
		t.Fatal("edges")
	}
	if ValidLatLon(90.1, 0) || ValidLatLon(0, 180.1) || ValidLatLon(math.NaN(), 0) {
		t.Fatal("out of range accepted")
	}
}

func TestClipboard(t *testing.T) {
	text := "51.8243202 32.7667236\r\n51.8243202, 32.7667236\nLAT/LON: 51.1, 32.2\n\n"
	pts, err := ParseClipboardCoordinates(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 3 || pts[0].Lat != 51.8243202 || pts[1].Lon != 32.7667236 || pts[2].Lat != 51.1 {
		t.Fatalf("%+v", pts)
	}
	nbsp := "51.5\u00a032.5"
	pts, err = ParseClipboardCoordinates(nbsp)
	if err != nil || len(pts) != 1 {
		t.Fatalf("nbsp: %v %+v", err, pts)
	}
	if _, err := ParseClipboardCoordinates("51 32\nне пара\n"); err == nil {
		t.Fatal("bad line must reject the whole paste")
	}
	if _, err := ParseClipboardCoordinates("91 10"); err == nil {
		t.Fatal("out of range must reject")
	}
	if name := UniqueClipboardName(nil); name != "Буфер обмена" {
		t.Fatal(name)
	}
	if name := UniqueClipboardName([]string{"Буфер обмена", "Буфер обмена 2"}); name != "Буфер обмена 3" {
		t.Fatal(name)
	}
}

func TestGroupName(t *testing.T) {
	if GroupTrackName(`C:\a\2. coordinates.xlsx`, 0, 1) != "2. coordinates.xlsx" {
		t.Fatal(GroupTrackName(`C:\a\2. coordinates.xlsx`, 0, 1))
	}
	if GroupTrackName(`C:\a\t.xlsx`, 2, 3) != "t.xlsx (группа 2)" {
		t.Fatal(GroupTrackName(`C:\a\t.xlsx`, 2, 3))
	}
}

func TestDefaultStylePalette(t *testing.T) {
	if DefaultStyle(1).LineColor != "#ff3b30" {
		t.Fatal(DefaultStyle(1))
	}
	if DefaultStyle(9).LineColor != DefaultStyle(1).LineColor {
		t.Fatal("palette must wrap")
	}
}
