package domain

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	clipboardPrefix = regexp.MustCompile(`(?i)^\s*lat\s*/\s*lon\s*:\s*`)
	clipboardPair   = regexp.MustCompile(`^\s*([+-]?\d+(?:\.\d+)?)\s*(?:,|\s)\s*([+-]?\d+(?:\.\d+)?)\s*$`)
)

// ClipboardError возвращается, если хотя бы одна непустая строка — не пара координат.
// Вся вставка отвергается целиком, как в эталоне на Python.
type ClipboardError struct {
	Line int
	Text string
}

func (e *ClipboardError) Error() string {
	return "строка " + itoa(e.Line) + " не является парой координат: " + e.Text
}

// ClipboardExamples — подсказка, которую показывают при отказе вставки.
const ClipboardExamples = "Примеры: «51.8243202 32.7667236», «51.8243202, 32.7667236», «LAT/LON: 51.8243202, 32.7667236»."

// ParseClipboardCoordinates читает пары «широта долгота», по одной паре на строку.
// Годятся формы «51.82 32.76», «51.82, 32.76» и «LAT/LON: 51.82, 32.76».
// Неразрывный пробел становится обычным, CR и CRLF — переводом строки.
// Любая непустая неверная строка отменяет всю вставку.
func ParseClipboardCoordinates(text string) ([]Point, error) {
	normalized := strings.ReplaceAll(text, "\u00a0", " ")
	normalized = strings.ReplaceAll(normalized, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	var points []Point
	for i, raw := range strings.Split(normalized, "\n") {
		line := clipboardPrefix.ReplaceAllString(raw, "")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := clipboardPair.FindStringSubmatch(line)
		if m == nil {
			return nil, &ClipboardError{Line: i + 1, Text: strings.TrimSpace(raw)}
		}
		lat, err1 := strconv.ParseFloat(m[1], 64)
		lon, err2 := strconv.ParseFloat(m[2], 64)
		if err1 != nil || err2 != nil || !ValidLatLon(lat, lon) {
			return nil, &ClipboardError{Line: i + 1, Text: strings.TrimSpace(raw)}
		}
		points = append(points, Point{Lat: lat, Lon: lon})
	}
	if points == nil {
		points = []Point{}
	}
	return points, nil
}

// UniqueClipboardName возвращает «Буфер обмена», затем «Буфер обмена 2» и далее,
// пока имя не окажется свободным среди уже открытых треков.
func UniqueClipboardName(existing []string) string {
	taken := map[string]bool{}
	for _, name := range existing {
		taken[name] = true
	}
	const base = "Буфер обмена"
	if !taken[base] {
		return base
	}
	for n := 2; ; n++ {
		candidate := base + " " + itoa(n)
		if !taken[candidate] {
			return candidate
		}
	}
}
