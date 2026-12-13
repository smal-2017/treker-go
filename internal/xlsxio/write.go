package xlsxio

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"treker-go/internal/domain"
)

// illegalXML — знаки, которые XML 1.0 запрещает даже как ссылки на символы.
// Табуляция, перевод строки и возврат каретки остаются.
var illegalXML = regexp.MustCompile(`[\x00-\x08\x0B\x0C\x0E-\x1F]`)

// XMLText экранирует текст элемента и выбрасывает знаки, которые XML не хранит.
func XMLText(value string) string {
	value = illegalXML.ReplaceAllString(value, "")
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// inlineCell — ячейка со встроенным текстом. xml:space="preserve" не съедает крайние пробелы.
func inlineCell(ref, value string) string {
	return `<c r="` + ref + `" t="inlineStr"><is><t xml:space="preserve">` + XMLText(value) + `</t></is></c>`
}

// numCell — числовая ячейка. Текст числа совпадает с FormatCoord, чтобы круг чтения сошёлся.
func numCell(ref string, value float64) string {
	return `<c r="` + ref + `"><v>` + domain.FormatCoord(value) + `</v></c>`
}

// WriteTrackXLSX записывает широту, долготу и комментарий одного трека.
// Готовый файл подменяет прежний только после полного архива: сначала .tmp, потом переименование.
// На Windows переименование поверх существующего файла не проходит, поэтому старый удаляется отдельно.
func WriteTrackXLSX(outPath string, points []domain.Point) error {
	rows := []string{
		`<row r="1">` + inlineCell("A1", "lat") + inlineCell("B1", "lon") + inlineCell("C1", "comment") + `</row>`,
	}
	for i, p := range points {
		n := i + 2
		ref := fmt.Sprintf("%d", n)
		rows = append(rows, `<row r="`+ref+`">`+
			numCell("A"+ref, p.Lat)+
			numCell("B"+ref, p.Lon)+
			inlineCell("C"+ref, p.Comment)+
			`</row>`)
	}
	sheet := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<sheetData>` + strings.Join(rows, "") + `</sheetData></worksheet>`
	workbook := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<sheets><sheet name="Track" sheetId="1" r:id="rId1"/></sheets></workbook>`
	workbookRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
		`</Relationships>`
	rootRels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
		`</Relationships>`
	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
		`</Types>`
	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts>` +
		`<fills count="1"><fill><patternFill patternType="none"/></fill></fills>` +
		`<borders count="1"><border/></borders>` +
		`<cellStyleXfs count="1"><xf/></cellStyleXfs>` +
		`<cellXfs count="1"><xf xfId="0"/></cellXfs>` +
		`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>` +
		`</styleSheet>`

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil && filepath.Dir(outPath) != "." {
		return fmt.Errorf("создать каталог: %w", err)
	}
	tmp := outPath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("создать временный файл: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	zw := zip.NewWriter(f)
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", contentTypes},
		{"_rels/.rels", rootRels},
		{"xl/workbook.xml", workbook},
		{"xl/_rels/workbook.xml.rels", workbookRels},
		{"xl/worksheets/sheet1.xml", sheet},
		{"xl/styles.xml", styles},
	}
	for _, p := range parts {
		w, err := zw.Create(p.name)
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(p.body)); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, outPath); err != nil {
		// Windows не умеет переименовать файл поверх уже существующего.
		_ = os.Remove(outPath)
		if err2 := os.Rename(tmp, outPath); err2 != nil {
			return fmt.Errorf("заменить файл: %w", err2)
		}
	}
	ok = true
	return nil
}

// WriteTrackCSV пишет lat,lon,comment в UTF-8 с меткой BOM, через запятую, по RFC 4180.
func WriteTrackCSV(outPath string, points []domain.Point) error {
	var b strings.Builder
	b.WriteString("\uFEFFlat,lon,comment\n")
	for _, p := range points {
		b.WriteString(domain.FormatCoord(p.Lat))
		b.WriteByte(',')
		b.WriteString(domain.FormatCoord(p.Lon))
		b.WriteByte(',')
		b.WriteString(csvEscape(p.Comment))
		b.WriteByte('\n')
	}
	tmp := outPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("записать csv: %w", err)
	}
	if err := os.Rename(tmp, outPath); err != nil {
		_ = os.Remove(outPath)
		if err2 := os.Rename(tmp, outPath); err2 != nil {
			return fmt.Errorf("заменить csv: %w", err2)
		}
	}
	return nil
}

// csvEscape берёт поле в кавычки, если в нём есть запятая, кавычка или перевод строки.
func csvEscape(s string) string {
	if strings.ContainsAny(s, ",\"\n\r") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}
