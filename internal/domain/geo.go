// Пакет domain хранит модель трека и чистые географические функции.
// Здесь нет окон, файлов и сети: пакет можно вызывать из любого слоя.
package domain

import "math"

// EarthRadiusM — средний радиус Земли в метрах для формулы гаверсинусов.
const EarthRadiusM = 6_371_000.0

// HaversineM возвращает длину дуги большого круга между двумя точками, в метрах.
func HaversineM(lat1, lon1, lat2, lon2 float64) float64 {
	phi1 := lat1 * math.Pi / 180
	phi2 := lat2 * math.Pi / 180
	dPhi := (lat2 - lat1) * math.Pi / 180
	dLon := (lon2 - lon1) * math.Pi / 180
	chord := math.Sin(dPhi/2)*math.Sin(dPhi/2) + math.Cos(phi1)*math.Cos(phi2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	// Погрешность float64 иногда выводит аргумент чуть за [0, 1], а Asin этого не принимает.
	if chord > 1 {
		chord = 1
	}
	if chord < 0 {
		chord = 0
	}
	return 2 * EarthRadiusM * math.Asin(math.Sqrt(chord))
}

// FormatLength печатает расстояние так же, как подписи на карте:
// короче километра — «X.X м», иначе «X.X км».
func FormatLength(meters float64) string {
	if meters < 1000 {
		return formatFixed(meters, 1) + " м"
	}
	return formatFixed(meters/1000, 1) + " км"
}

// formatFixed округляет v до digits знаков после запятой и печатает без экспоненты.
func formatFixed(v float64, digits int) string {
	pow := math.Pow(10, float64(digits))
	rounded := math.Round(v*pow) / pow
	// Иначе ноль со знаком минус печатается как «-0.0».
	if rounded == 0 {
		rounded = 0
	}
	s := strconvFormat(rounded, digits)
	return s
}

// Bounds — прямоугольник широты и долготы: юг, запад, север, восток.
// У пустого набора точек OK равен false.
type Bounds struct {
	South, West, North, East float64
	OK                       bool
}

// BBox возвращает описанный прямоугольник точек. Долготу через антимеридиан не склеивает.
func BBox(points []Point) Bounds {
	if len(points) == 0 {
		return Bounds{}
	}
	b := Bounds{
		South: points[0].Lat, North: points[0].Lat,
		West: points[0].Lon, East: points[0].Lon,
		OK: true,
	}
	for _, p := range points[1:] {
		if p.Lat < b.South {
			b.South = p.Lat
		}
		if p.Lat > b.North {
			b.North = p.Lat
		}
		if p.Lon < b.West {
			b.West = p.Lon
		}
		if p.Lon > b.East {
			b.East = p.Lon
		}
	}
	return b
}

// TrackLengthM — сумма отрезков между соседними точками, в метрах.
func TrackLengthM(points []Point) float64 {
	var total float64
	for i := 1; i < len(points); i++ {
		total += HaversineM(points[i-1].Lat, points[i-1].Lon, points[i].Lat, points[i].Lon)
	}
	return total
}

// ValidLatLon сообщает, лежит ли пара в диапазонах широты и долготы.
// NaN и бесконечность отвергаются: иначе они проходят обычные сравнения.
func ValidLatLon(lat, lon float64) bool {
	if math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) {
		return false
	}
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}
