package domain

import (
	"strconv"
	"strings"
)

// strconvFormat печатает v ровно с digits знаками после запятой, без экспоненты.
func strconvFormat(v float64, digits int) string {
	return strconv.FormatFloat(v, 'f', digits, 64)
}

// FormatCoord печатает координату так же, как экспорт и подписи:
// до 12 значащих цифр, без лишних нулей и без экспоненты у обычных значений.
func FormatCoord(v float64) string {
	return strconv.FormatFloat(v, 'g', 12, 64)
}

// FormatCommentNumber повторяет формат числового комментария эталона на Python
// (format(value, ".12g")), чтобы повторное чтение не меняло текст.
func FormatCommentNumber(v float64) string {
	return strconv.FormatFloat(v, 'g', 12, 64)
}

// JoinSkipReasons собирает скобку строки состояния: «не число N, вне диапазона M».
// Неизвестные ключи не печатаются, порядок причин фиксирован.
func JoinSkipReasons(reasons map[string]int) string {
	if len(reasons) == 0 {
		return ""
	}
	order := []string{"not_a_number", "out_of_range", "missing_pair"}
	labels := map[string]string{
		"not_a_number": "не число",
		"out_of_range": "вне диапазона",
		"missing_pair": "нет пары",
	}
	var parts []string
	for _, key := range order {
		if n := reasons[key]; n > 0 {
			parts = append(parts, labels[key]+" "+strconv.Itoa(n))
		}
	}
	return strings.Join(parts, ", ")
}
