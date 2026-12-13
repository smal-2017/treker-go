package xlsxio

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// floatRE принимает ячейку целиком, а не первое число внутри произвольного текста.
// Полушарие N/S/E/W и знак градуса допустимы; «точка 1» и «12.5.6» — нет.
var floatRE = regexp.MustCompile(`^(?P<hemi1>[nsew])?(?P<num>[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?)(?:°|º)?(?P<hemi2>[nsew])?$`)

// ToFloat разбирает ячейку так же, как эталонный читатель.
// Запятая и точка — оба десятичные разделители, экспонента допустима.
// Число, встроенное в текст («точка 1»), отвергается. ok ложен, если это не число.
func ToFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case nil:
		return 0, false
	case bool:
		return 0, false
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case string:
		return parseFloatText(v)
	default:
		return 0, false
	}
}

// parseFloatText чистит пробелы, меняет запятую на точку и применяет floatRE.
// Южное и западное полушария делают положительное число отрицательным.
// Два полушария сразу («N12E») числом не считаются.
func parseFloatText(raw string) (float64, bool) {
	text := strings.TrimSpace(raw)
	text = strings.ReplaceAll(text, "\u00a0", "")
	text = strings.ReplaceAll(text, " ", "")
	if text == "" {
		return 0, false
	}
	text = strings.ReplaceAll(text, ",", ".")
	m := floatRE.FindStringSubmatch(strings.ToLower(text))
	if m == nil {
		return 0, false
	}
	hemi1 := m[floatRE.SubexpIndex("hemi1")]
	num := m[floatRE.SubexpIndex("num")]
	hemi2 := m[floatRE.SubexpIndex("hemi2")]
	if hemi1 != "" && hemi2 != "" {
		return 0, false
	}
	val, err := strconv.ParseFloat(num, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	hemi := hemi1
	if hemi == "" {
		hemi = hemi2
	}
	if (hemi == "s" || hemi == "w") && val > 0 {
		val = -val
	}
	return val, true
}

// CommentText сохраняет комментарий как в файле, включая крайние пробелы.
// Пустота, «nan» и «none» становятся пустой строкой — комментария нет.
func CommentText(value any) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case bool:
		return ""
	case float64:
		if math.IsNaN(v) {
			return ""
		}
		txt := strconv.FormatFloat(v, 'g', 12, 64)
		if isBlankToken(txt) {
			return ""
		}
		return txt
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case string:
		txt := strings.ReplaceAll(v, "\r\n", "\n")
		txt = strings.ReplaceAll(txt, "\r", "\n")
		if isBlankToken(txt) {
			return ""
		}
		return txt
	default:
		return ""
	}
}

func isBlankToken(txt string) bool {
	low := strings.ToLower(strings.TrimSpace(txt))
	return low == "" || low == "nan" || low == "none"
}

// CellText — обрезанный текст ячейки для заголовков. Пустота, «nan» и «none» дают пустую строку.
func CellText(value any) string {
	if value == nil {
		return ""
	}
	var txt string
	switch v := value.(type) {
	case string:
		txt = strings.TrimSpace(v)
	case float64:
		if math.IsNaN(v) {
			return ""
		}
		txt = strconv.FormatFloat(v, 'g', 12, 64)
	case int:
		txt = strconv.Itoa(v)
	case int64:
		txt = strconv.FormatInt(v, 10)
	case bool:
		return ""
	default:
		return ""
	}
	if strings.EqualFold(txt, "nan") || strings.EqualFold(txt, "none") {
		return ""
	}
	return txt
}

// IsBlankRow сообщает, что в строке нет содержимого: пустые ячейки, пробелы, nan и none.
// Любое число, даже ноль, делает строку непустой и не рвёт группу трека.
func IsBlankRow(row []any) bool {
	for _, value := range row {
		if value == nil {
			continue
		}
		switch v := value.(type) {
		case string:
			text := strings.TrimSpace(v)
			if text != "" && !strings.EqualFold(text, "nan") && !strings.EqualFold(text, "none") {
				return false
			}
		case bool:
			return false
		default:
			return false
		}
	}
	return true
}

// NormalizeHeader обрезает пробелы, переводит в нижний регистр и складывает ё в е.
func NormalizeHeader(value any) string {
	text := strings.TrimSpace(CellText(value))
	if text == "" {
		if s, ok := value.(string); ok {
			text = strings.TrimSpace(s)
		}
	}
	text = strings.ToLower(text)
	return strings.ReplaceAll(text, "ё", "е")
}

var headerSplit = regexp.MustCompile(`[^0-9a-zа-яё.]+`)

// headerTokens режет заголовок на слова. «широта (гр)» даёт «широта» и «гр»,
// поэтому подпись узнаётся и внутри длинной фразы.
func headerTokens(value string) []string {
	parts := headerSplit.Split(value, -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

var (
	latExact = map[string]bool{"lat": true, "latitude": true, "y": true}
	lonExact = map[string]bool{"lon": true, "lng": true, "long": true, "longitude": true, "x": true}
)

// isLatHeader узнаёт столбец широты. Одинокое «y» слишком частое и принимается
// только вместе с парным слабым заголовком долготы (allowWeak).
func isLatHeader(value string, allowWeak bool) bool {
	for _, token := range headerTokens(value) {
		if token == "y" && !allowWeak {
			continue
		}
		if latExact[token] || strings.HasPrefix(token, "широт") || token == "шир" || token == "шир." {
			return true
		}
	}
	return false
}

// isLonHeader узнаёт столбец долготы. Одинокое «x» — слабый признак, как «y» у широты.
func isLonHeader(value string, allowWeak bool) bool {
	for _, token := range headerTokens(value) {
		if token == "x" && !allowWeak {
			continue
		}
		if lonExact[token] || strings.HasPrefix(token, "долгот") || token == "долг" || token == "долг." {
			return true
		}
	}
	return false
}

// isCommentHeader узнаёт столбец комментария или высоты по подстроке, не по целому слову.
func isCommentHeader(value string) bool {
	for _, token := range []string{"comment", "note", "опис", "коммент", "высот", "altitude", "height", "alt"} {
		if strings.Contains(value, token) {
			return true
		}
	}
	return false
}

const headerScanRows = 30

// FindHeaderRow ищет строку заголовков в первых 30 строках. Нет пары широта/долгота — возвращает -1.
func FindHeaderRow(rows [][]any) int {
	limit := len(rows)
	if limit > headerScanRows {
		limit = headerScanRows
	}
	for idx := 0; idx < limit; idx++ {
		var headers []string
		for _, v := range rows[idx] {
			if CellText(v) == "" {
				continue
			}
			headers = append(headers, NormalizeHeader(v))
		}
		if len(headers) == 0 {
			continue
		}
		strongLat, strongLon := false, false
		anyLat, anyLon := false, false
		for _, h := range headers {
			if isLatHeader(h, false) {
				strongLat = true
			}
			if isLonHeader(h, false) {
				strongLon = true
			}
			if isLatHeader(h, true) {
				anyLat = true
			}
			if isLonHeader(h, true) {
				anyLon = true
			}
		}
		if strongLat && strongLon {
			return idx
		}
		if anyLat && anyLon {
			return idx
		}
	}
	return -1
}

// profile считает по столбцу: сколько чисел, сколько внутри ±90,
// сколько годится только в долготу (|v| от 90 до 180) и сколько вовсе вне диапазона.
type profile struct {
	numeric, inside, lonOnly, invalid int
}

// columnProfiles смотрит не больше sampleRows строк данных и строит профиль каждого столбца.
func columnProfiles(rows [][]any, start, sampleRows int) []profile {
	end := start + sampleRows
	if end > len(rows) {
		end = len(rows)
	}
	sample := rows[start:end]
	maxCols := 0
	for _, row := range sample {
		if len(row) > maxCols {
			maxCols = len(row)
		}
	}
	profiles := make([]profile, maxCols)
	for col := 0; col < maxCols; col++ {
		for _, row := range sample {
			if col >= len(row) {
				continue
			}
			val, ok := ToFloat(row[col])
			if !ok {
				continue
			}
			profiles[col].numeric++
			mag := math.Abs(val)
			switch {
			case mag <= 90:
				profiles[col].inside++
			case mag <= 180:
				profiles[col].lonOnly++
			default:
				profiles[col].invalid++
			}
		}
	}
	return profiles
}

// guessLatLon угадывает столбцы без заголовка.
// Столбец со значениями вне ±90, но в пределах ±180, — долгота.
// Если оба кандидата внутри ±90, левый считается широтой, и выбор помечается неоднозначным.
// Возвращает индексы, признак неоднозначности и успех.
func guessLatLon(profiles []profile) (int, int, bool, bool) {
	var usable []int
	for idx, p := range profiles {
		if p.numeric > 0 && p.invalid == 0 {
			usable = append(usable, idx)
		}
	}
	if len(usable) < 2 {
		return 0, 0, false, false
	}
	var outside, inside []int
	for _, idx := range usable {
		if profiles[idx].lonOnly > 0 {
			outside = append(outside, idx)
		} else {
			inside = append(inside, idx)
		}
	}
	if len(outside) == 1 && len(inside) == 1 {
		return inside[0], outside[0], false, true
	}
	if len(inside) >= 2 {
		left, right := inside[0], inside[1]
		if right < left {
			left, right = right, left
		}
		for _, idx := range inside {
			if idx < left {
				right = left
				left = idx
			} else if idx != left && idx < right {
				right = idx
			}
		}
		return left, right, true, true
	}
	if len(inside) == 1 && len(outside) > 0 {
		lon := outside[0]
		for _, idx := range outside[1:] {
			if idx < lon {
				lon = idx
			}
		}
		return inside[0], lon, true, true
	}
	return 0, 0, false, false
}

// PickColumns возвращает столбцы широты, долготы и комментария (−1, если его нет),
// номер первой строки данных и признак, что широта с долготой выбраны наугад.
// Совсем без угадывания остаются запасные столбцы 0, 1 и 2.
func PickColumns(rows [][]any, headerIdx int) (latIdx, lonIdx, commentIdx, dataStart int, ambiguous bool) {
	latIdx, lonIdx, commentIdx = -1, -1, -1
	dataStart = 0

	if headerIdx >= 0 {
		dataStart = headerIdx + 1
		headers := make([]string, len(rows[headerIdx]))
		for i, v := range rows[headerIdx] {
			headers[i] = NormalizeHeader(v)
		}
		for idx, header := range headers {
			if latIdx < 0 && isLatHeader(header, false) {
				latIdx = idx
			}
			if lonIdx < 0 && isLonHeader(header, false) {
				lonIdx = idx
			}
			if commentIdx < 0 && isCommentHeader(header) {
				commentIdx = idx
			}
		}
		if latIdx < 0 || lonIdx < 0 {
			for idx, header := range headers {
				if latIdx < 0 && isLatHeader(header, true) {
					latIdx = idx
				}
				if lonIdx < 0 && isLonHeader(header, true) {
					lonIdx = idx
				}
			}
		}
	}

	if latIdx < 0 || lonIdx < 0 || latIdx == lonIdx {
		if gLat, gLon, gAmb, ok := guessLatLon(columnProfiles(rows, dataStart, 200)); ok {
			if latIdx < 0 || latIdx == lonIdx {
				latIdx = gLat
			}
			if lonIdx < 0 || lonIdx == latIdx {
				lonIdx = gLon
			}
			ambiguous = gAmb && headerIdx < 0
		}
	}

	if latIdx < 0 {
		latIdx = 0
	}
	if lonIdx < 0 || lonIdx == latIdx {
		if latIdx != 1 {
			lonIdx = 1
		} else {
			lonIdx = 0
		}
		if headerIdx < 0 {
			ambiguous = true
		}
	}
	if commentIdx < 0 {
		if 2 != latIdx && 2 != lonIdx {
			commentIdx = 2
		}
	}
	return latIdx, lonIdx, commentIdx, dataStart, ambiguous
}

// HasNonASCII сообщает, есть ли в строке знак старше U+007F. Нужен проверкам.
func HasNonASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return true
		}
	}
	return false
}

// ValidUTF8 проверяет, что строка — правильный UTF-8.
func ValidUTF8(s string) bool { return utf8.ValidString(s) }
