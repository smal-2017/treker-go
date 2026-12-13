// Пакет xlsxio читает и записывает книги с треками.
//
// Чтение идёт через encoding/xml поверх zip-архива xlsx — та же модель, что у
// эталона на Python. Так сохраняются общие строки, встроенный текст, пропущенные
// пустые строки и экспоненциальная запись. Запись собирает минимальный пакет OOXML
// с правильным экранированием: это исправляет старый дефект писателя на Python.
package xlsxio

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"treker-go/internal/domain"
)

// Коды ожидаемых ошибок чтения. Тексты сообщений — на русском, как в эталоне.
const (
	CodeNotFile    = "not_a_file"
	CodeNotXLSX    = "not_xlsx"
	CodePermission = "permission"
	CodeOS         = "os_error"
	CodeBadZip     = "bad_zip"
	CodeBadXML     = "bad_xml"
	CodeNoSheet    = "no_sheet"
	CodeEmptySheet = "empty_sheet"
	CodeNoCoords   = "no_coordinates"
)

// LoadError — ожидаемый отказ при чтении книги: код, текст для пользователя и исходная ошибка.
type LoadError struct {
	Code string
	Msg  string
	Err  error
}

func (e *LoadError) Error() string { return e.Msg }
func (e *LoadError) Unwrap() error { return e.Err }

func loadErr(code, msg string, err error) *LoadError {
	return &LoadError{Code: code, Msg: msg, Err: err}
}

// Result — итог одного чтения: группы точек либо код и текст ошибки.
type Result struct {
	Groups [][]domain.Point
	Stats  domain.LoadStats
	Code   string
	Error  string
}

const (
	nsMain   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	nsRel    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsPkgRel = "http://schemas.openxmlformats.org/package/2006/relationships"
)

// colLettersToIndex переводит ссылку ячейки («C12», «AA3») в номер столбца с нуля.
// Буквы кончаются на первой цифре. Пустая ссылка даёт 0.
func colLettersToIndex(cellRef string) int {
	result := 0
	for _, ch := range cellRef {
		switch {
		case ch >= 'A' && ch <= 'Z':
			result = result*26 + int(ch-'A') + 1
		case ch >= 'a' && ch <= 'z':
			result = result*26 + int(ch-'a') + 1
		default:
			return max(result-1, 0)
		}
	}
	return max(result-1, 0)
}

// readSharedStrings читает xl/sharedStrings.xml. Файла может не быть — тогда nil.
// Куски одной строки (несколько тегов t внутри si) склеиваются.
func readSharedStrings(zf *zip.Reader) ([]string, error) {
	f := findZip(zf, "xl/sharedStrings.xml")
	if f == nil {
		return nil, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var values []string
	var buf strings.Builder
	inSI := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "si" {
				inSI = true
				buf.Reset()
			}
			if inSI && t.Name.Local == "t" {
				var text string
				if err := dec.DecodeElement(&text, &t); err != nil {
					return nil, err
				}
				buf.WriteString(text)
			}
		case xml.EndElement:
			if t.Name.Local == "si" && inSI {
				values = append(values, buf.String())
				inSI = false
			}
		}
	}
	return values, nil
}

// findZip ищет часть архива без учёта регистра и вида слэша.
func findZip(zf *zip.Reader, name string) *zip.File {
	name = strings.ReplaceAll(name, "\\", "/")
	for _, f := range zf.File {
		if strings.EqualFold(strings.ReplaceAll(f.Name, "\\", "/"), name) {
			return f
		}
	}
	return nil
}

// readFirstSheetPath находит путь первого листа через workbook.xml и его связи.
// Если связь потеряна, остаётся обычный xl/worksheets/sheet1.xml.
func readFirstSheetPath(zf *zip.Reader) (string, error) {
	wb := findZip(zf, "xl/workbook.xml")
	if wb == nil {
		return "", nil
	}
	root, err := readXML(wb)
	if err != nil {
		return "", err
	}
	var relID string
	var found bool
	walk(root, func(el xmlItem) {
		if found {
			return
		}
		if el.local == "sheet" {
			found = true
			relID = el.attr(nsRel, "id")
			if relID == "" {
				relID = el.attr("", "id")
			}
		}
	})
	if !found {
		return "", nil
	}
	if relID == "" {
		return "xl/worksheets/sheet1.xml", nil
	}
	rels := findZip(zf, "xl/_rels/workbook.xml.rels")
	if rels == nil {
		return "xl/worksheets/sheet1.xml", nil
	}
	relRoot, err := readXML(rels)
	if err != nil {
		return "", err
	}
	target := ""
	walk(relRoot, func(el xmlItem) {
		if el.local == "Relationship" && el.attr("", "Id") == relID {
			target = el.attr("", "Target")
		}
	})
	target = strings.TrimLeft(strings.ReplaceAll(target, "\\", "/"), "/")
	if target == "" {
		return "xl/worksheets/sheet1.xml", nil
	}
	if strings.HasPrefix(target, "xl/") {
		return target, nil
	}
	return "xl/" + target, nil
}

// xmlItem — упрощённое дерево XML: локальное имя, атрибуты, текст и дети.
// Пространства имён сохраняются, но поиск чаще идёт по локальному имени.
type xmlItem struct {
	local string
	space string
	attrs []xml.Attr
	text  string
	kids  []xmlItem
}

func (e xmlItem) attr(space, local string) string {
	for _, a := range e.attrs {
		if a.Name.Local == local && (space == "" || a.Name.Space == space) {
			return a.Value
		}
	}
	// Запасной путь: только локальное имя. После разбора Excel иногда теряет пространство у r:id.
	if space != "" {
		for _, a := range e.attrs {
			if a.Name.Local == local {
				return a.Value
			}
		}
	}
	return ""
}

// walk обходит элемент и всех потомков в глубину.
func walk(el xmlItem, fn func(xmlItem)) {
	fn(el)
	for _, k := range el.kids {
		walk(k, fn)
	}
}

// readXML целиком читает часть архива и строит дерево.
func readXML(f *zip.File) (xmlItem, error) {
	rc, err := f.Open()
	if err != nil {
		return xmlItem{}, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return xmlItem{}, err
	}
	return decodeXML(data)
}

// decodeXML собирает дерево без сторонней библиотеки: стек открытых элементов
// и текст между парными тегами.
func decodeXML(data []byte) (xmlItem, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*xmlItem
	var root xmlItem
	started := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return xmlItem{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			item := xmlItem{local: t.Name.Local, space: t.Name.Space, attrs: append([]xml.Attr(nil), t.Attr...)}
			if !started {
				root = item
				stack = append(stack, &root)
				started = true
				continue
			}
			parent := stack[len(stack)-1]
			parent.kids = append(parent.kids, item)
			stack = append(stack, &parent.kids[len(parent.kids)-1])
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		}
	}
	if !started {
		return xmlItem{}, fmt.Errorf("empty xml")
	}
	return root, nil
}

// childLocal возвращает первого прямого потомка с таким локальным именем.
func childLocal(el xmlItem, local string) *xmlItem {
	for i := range el.kids {
		if el.kids[i].local == local {
			return &el.kids[i]
		}
	}
	return nil
}

// extractCell достаёт значение ячейки: встроенную строку, общую строку, текст,
// логическое или число. Целые в пределах float64 остаются int, чтобы комментарий
// печатался как у Python. Битая ссылка на общую строку становится пустой ячейкой.
func extractCell(cell xmlItem, shared []string) any {
	cellType := cell.attr("", "t")
	if cellType == "inlineStr" {
		is := childLocal(cell, "is")
		if is == nil {
			return ""
		}
		t := childLocal(*is, "t")
		if t == nil {
			return ""
		}
		return t.text
	}
	v := childLocal(cell, "v")
	raw := ""
	if v != nil {
		raw = strings.TrimSpace(v.text)
	}
	if raw == "" {
		return ""
	}
	if cellType == "s" {
		idx, err := strconv.Atoi(raw)
		if err != nil || idx < 0 || idx >= len(shared) {
			return ""
		}
		return shared[idx]
	}
	if cellType == "str" || cellType == "b" {
		return raw
	}
	if strings.Contains(raw, ".") || strings.ContainsAny(raw, "eE") {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return raw
		}
		return f
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return raw
	}
	// Скромные целые оставляем int: комментарий тогда совпадает со str(int) в Python.
	if n > 1<<53 || n < -(1<<53) {
		f, _ := strconv.ParseFloat(raw, 64)
		return f
	}
	return int(n)
}

// readRows собирает строки первого листа. Номер строки r восстанавливает пустые
// строки, которые Excel выбрасывает из sheetData: иначе группы трека слипнутся.
func readRows(zf *zip.Reader) ([][]any, error) {
	shared, err := readSharedStrings(zf)
	if err != nil {
		return nil, loadErr(CodeBadXML, "В книге повреждена структура XML.", err)
	}
	sheetPath, err := readFirstSheetPath(zf)
	if err != nil {
		return nil, loadErr(CodeBadXML, "В книге повреждена структура XML.", err)
	}
	if sheetPath == "" {
		return nil, loadErr(CodeNoSheet, "В книге нет листа с данными.", nil)
	}
	sheet := findZip(zf, sheetPath)
	if sheet == nil {
		return nil, loadErr(CodeNoSheet, "В книге нет листа с данными.", nil)
	}
	root, err := readXML(sheet)
	if err != nil {
		return nil, loadErr(CodeBadXML, "Лист книги повреждён (ошибка XML).", err)
	}
	data := childLocal(root, "sheetData")
	if data == nil {
		return [][]any{}, nil
	}
	var rows [][]any
	for _, rowNode := range data.kids {
		if rowNode.local != "row" {
			continue
		}
		var rowValues []any
		for _, cell := range rowNode.kids {
			if cell.local != "c" {
				continue
			}
			col := colLettersToIndex(cell.attr("", "r"))
			for len(rowValues) <= col {
				rowValues = append(rowValues, "")
			}
			rowValues[col] = extractCell(cell, shared)
		}
		if ref := rowNode.attr("", "r"); ref != "" {
			if n, err := strconv.Atoi(ref); err == nil && n > 0 {
				for len(rows) < n-1 {
					rows = append(rows, []any{})
				}
			}
		}
		rows = append(rows, rowValues)
	}
	return rows, nil
}

// openZip открывает книгу как zip. Возвращённую функцию нужно вызвать, чтобы закрыть файл.
func openZip(path string) (*zip.Reader, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsPermission(err) {
			return nil, nil, loadErr(CodePermission, "Нет прав на чтение файла.", err)
		}
		return nil, nil, loadErr(CodeOS, "Не удалось открыть файл: "+err.Error(), err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, loadErr(CodeOS, "Не удалось открыть файл: "+err.Error(), err)
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		f.Close()
		return nil, nil, loadErr(CodeBadZip, "Файл повреждён или это не книга XLSX.", err)
	}
	return zr, func() { f.Close() }, nil
}

// LoadGroups читает xlsx и делит координаты на группы по пустым строкам.
func LoadGroups(path string) Result {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return fail(CodeNotFile, "Файл не найден.")
	}
	if !strings.EqualFold(filepath.Ext(path), ".xlsx") {
		return fail(CodeNotXLSX, "Нужен файл с расширением .xlsx.")
	}
	zr, closeFn, err := openZip(path)
	if err != nil {
		var le *LoadError
		if errors.As(err, &le) {
			return fail(le.Code, le.Msg)
		}
		return fail(CodeOS, "Не удалось открыть файл: "+err.Error())
	}
	defer closeFn()

	rows, err := readRows(zr)
	if err != nil {
		var le *LoadError
		if errors.As(err, &le) {
			return fail(le.Code, le.Msg)
		}
		return fail(CodeBadXML, "В книге повреждена структура XML.")
	}
	return groupsFromRows(rows, "xlsx")
}

// fail собирает неуспешный Result с пустыми причинами пропуска.
func fail(code, msg string) Result {
	return Result{Code: code, Error: msg, Stats: domain.LoadStats{FileFormat: "xlsx", CommentColumn: -1, SkipReasons: map[string]int{}}}
}

// GroupsFromRows экспортирован для проверок, которые собирают строки без настоящей книги.
func GroupsFromRows(rows [][]any) Result {
	return groupsFromRows(rows, "xlsx")
}

// groupsFromRows выбирает столбцы, отбрасывает мусор и режет точки по пустым строкам.
func groupsFromRows(rows [][]any, format string) Result {
	stats := domain.LoadStats{
		FileFormat:    format,
		RowsTotal:     len(rows),
		SkipReasons:   map[string]int{},
		CommentColumn: -1,
	}
	if len(rows) == 0 {
		return Result{Code: CodeEmptySheet, Error: "Лист пуст: в файле нет строк.", Stats: stats}
	}
	header := FindHeaderRow(rows)
	latIdx, lonIdx, commentIdx, start, ambiguous := PickColumns(rows, header)
	if header >= 0 {
		ambiguous = false
	}
	stats.LatColumn = latIdx
	stats.LonColumn = lonIdx
	stats.CommentColumn = commentIdx

	var groups [][]domain.Point
	var current []domain.Point
	skippedNum, skippedRange := 0, 0

	for _, row := range rows[start:] {
		if IsBlankRow(row) {
			if len(current) > 0 {
				groups = append(groups, current)
				current = nil
			}
			continue
		}
		var lat, lon float64
		var latOK, lonOK bool
		if latIdx < len(row) {
			lat, latOK = ToFloat(row[latIdx])
		}
		if lonIdx < len(row) {
			lon, lonOK = ToFloat(row[lonIdx])
		}
		if !latOK || !lonOK {
			skippedNum++
			continue
		}
		if !domain.ValidLatLon(lat, lon) {
			skippedRange++
			continue
		}
		comment := ""
		if commentIdx >= 0 && commentIdx < len(row) {
			comment = CommentText(row[commentIdx])
		}
		current = append(current, domain.Point{Lat: lat, Lon: lon, Comment: comment})
	}
	if len(current) > 0 {
		groups = append(groups, current)
	}

	points := 0
	for _, g := range groups {
		points += len(g)
	}
	stats.PointsLoaded = points
	stats.PointsSkipped = skippedNum + skippedRange
	stats.Groups = len(groups)
	if skippedNum > 0 {
		stats.SkipReasons["not_a_number"] = skippedNum
	}
	if skippedRange > 0 {
		stats.SkipReasons["out_of_range"] = skippedRange
	}
	stats.Ambiguous = ambiguous && len(groups) > 0
	if stats.Ambiguous {
		stats.Warnings = append(stats.Warnings,
			"Столбцы широты и долготы определены эвристикой: оба столбца укладываются в ±90, левый принят за широту.")
	}
	if len(groups) == 0 {
		if skippedNum > 0 || skippedRange > 0 {
			return Result{
				Stats: stats,
				Code:  CodeNoCoords,
				Error: fmt.Sprintf("Координаты не найдены. Пропущено строк: %d не число, %d вне диапазона широты/долготы.", skippedNum, skippedRange),
			}
		}
		return Result{
			Stats: stats,
			Code:  CodeNoCoords,
			Error: "В файле нет столбцов с широтой и долготой.",
		}
	}
	return Result{Groups: groups, Stats: stats}
}

// TracksFromFile загружает книгу и превращает каждую группу в именованный трек.
// firstID — номер первого нового трека (с единицы), чтобы палитра сеанса не сбивалась.
func TracksFromFile(path string, firstID int) ([]domain.Track, domain.LoadStats, error) {
	res := LoadGroups(path)
	if res.Code != "" {
		return nil, res.Stats, &LoadError{Code: res.Code, Msg: res.Error}
	}
	tracks := make([]domain.Track, 0, len(res.Groups))
	for i, pts := range res.Groups {
		id := firstID + i
		groupIndex := 0
		if len(res.Groups) > 1 {
			groupIndex = i + 1
		}
		tracks = append(tracks, domain.Track{
			ID:         id,
			Name:       domain.GroupTrackName(path, groupIndex, len(res.Groups)),
			SourcePath: path,
			GroupIndex: groupIndex,
			Format:     "xlsx",
			Points:     pts,
			Visible:    true,
			Style:      domain.DefaultStyle(id),
		})
	}
	return tracks, res.Stats, nil
}
