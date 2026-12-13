package main

import (
	"math"

	"treker-go/internal/domain"
)

func buildProfile(name string, points []domainPoint, sample func([]float64, []float64) ([]float64, []bool)) profileDTO {
	distances := make([]float64, len(points))
	for i := 1; i < len(points); i++ {
		distances[i] = distances[i-1] + domain.HaversineM(points[i-1].Lat, points[i-1].Lon, points[i].Lat, points[i].Lon)
	}
	total := distances[len(distances)-1]
	if total < 1 {
		return profileDTO{Error: "Трек слишком короткий для разреза"}
	}
	count := int(math.Ceil(total/profileStepM)) + 1
	if count > profileMaxSteps {
		count = profileMaxSteps
	}
	if count < 2 {
		count = 2
	}
	samples := make([]profilePoint, count)
	lats := make([]float64, count+len(points))
	lons := make([]float64, count+len(points))
	segment := 0
	for i := 0; i < count; i++ {
		distance := total * float64(i) / float64(count-1)
		for segment < len(distances)-2 && distance > distances[segment+1] {
			segment++
		}
		span := distances[segment+1] - distances[segment]
		t := 0.0
		if span > 0 {
			t = (distance - distances[segment]) / span
		}
		if t < 0 {
			t = 0
		}
		if t > 1 {
			t = 1
		}
		lat := points[segment].Lat + (points[segment+1].Lat-points[segment].Lat)*t
		lon := points[segment].Lon + (points[segment+1].Lon-points[segment].Lon)*t
		lats[i], lons[i] = lat, lon
		samples[i] = profilePoint{DistanceKm: distance / 1000, Lat: lat, Lon: lon}
	}
	for i, point := range points {
		lats[count+i], lons[count+i] = point.Lat, point.Lon
	}
	elev, ok := sample(lats, lons)
	missing := 0
	for i := range samples {
		if i < len(ok) && ok[i] {
			samples[i].Elevation = elev[i]
			samples[i].Ok = true
		} else {
			missing++
		}
	}
	vertices := make([]profileVertex, len(points))
	for i, point := range points {
		j := count + i
		hit := j < len(ok) && ok[j]
		elevV := 0.0
		if hit {
			elevV = elev[j]
		}
		vertices[i] = profileVertex{
			DistanceKm: distances[i] / 1000,
			Elevation:  elevV,
			Ok:         hit,
			Mark:       point.Mark,
			MarkOk:     point.MarkOk,
		}
	}
	if missing == len(samples) {
		return profileDTO{Error: "На линии трека нет тайлов рельефа"}
	}
	return profileDTO{OK: true, Name: name, Missing: missing, LengthKm: total / 1000, Points: samples, Vertices: vertices}
}
