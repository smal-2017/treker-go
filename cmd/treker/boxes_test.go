package main

import (
	"testing"

	"treker-go/internal/domain"
)

func TestSplitByBoxesKeepsOrderAcrossAreas(t *testing.T) {
	points := []domain.Point{
		{Lat: 1, Lon: 1},
		{Lat: 10, Lon: 10},
		{Lat: 2, Lon: 2},
		{Lat: 20, Lon: 20},
	}
	boxes := []geoBox{{South: 0, West: 0, North: 3, East: 3}, {South: 19, West: 19, North: 21, East: 21}}
	inside, outside := splitByBoxes(points, boxes)
	if len(inside) != 3 || inside[0].Lat != 1 || inside[1].Lat != 2 || inside[2].Lat != 20 {
		t.Fatalf("inside %+v", inside)
	}
	if len(outside) != 1 || outside[0].Lat != 10 {
		t.Fatalf("outside %+v", outside)
	}
}

func TestUniqueExtractName(t *testing.T) {
	if uniqueName([]string{"трек"}, "трек (выделение)") != "трек (выделение)" {
		t.Fatal(uniqueName([]string{"трек"}, "трек (выделение)"))
	}
	if uniqueName([]string{"трек (выделение)"}, "трек (выделение)") != "трек (выделение) 2" {
		t.Fatal(uniqueName([]string{"трек (выделение)"}, "трек (выделение)"))
	}
}
