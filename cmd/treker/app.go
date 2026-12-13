package main

import (
	"path/filepath"
	"strings"
	"sync"

	"treker-go/internal/domain"
	"treker-go/internal/xlsxio"
)

// app — сеанс треков, который видно в окне.
// Методы ниже вызывает страница. Свою копию точек страница не хранит:
// после каждого действия она получает свежий снимок.
type app struct {
	mu            sync.Mutex
	tracks        []domain.Track
	nextID        int
	status        string
	errText       string
	lastDir       string
	lastShotDir   string
	showComments  bool
	owner         func() uintptr
	ui            func(func())
	tiles         *tileServer
	dem           *demCache
	demDir        string
	onlineRelief  string
	basemap       string
	offlineDir    string
	offlineScheme string
	offlineURL    string
	offlineName   string
	offlineMax    int
}

// newApp создаёт пустой сеанс и восстанавливает прошлые настройки карты и рельефа.
func newApp() *app {
	application := &app{nextID: 1, status: "Откройте файл XLSX", dem: newDemCache()}
	application.restoreRelief()
	return application
}

// pointDTO — точка в том виде, в каком её ждёт страница.
// Смещения подписей уже раскрыты: вместо nil уходят экранные значения по умолчанию.
type pointDTO struct {
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
	Comment    string  `json:"comment"`
	ShowCoords bool    `json:"showCoords"`
	CommentX   float64 `json:"commentX"`
	CommentY   float64 `json:"commentY"`
	CoordX     float64 `json:"coordX"`
	CoordY     float64 `json:"coordY"`
}

// trackDTO — трек для списка и карты: стиль, длина и сами точки.
type trackDTO struct {
	ID           int        `json:"id"`
	Name         string     `json:"name"`
	Visible      bool       `json:"visible"`
	LineColor    string     `json:"lineColor"`
	PointColor   string     `json:"pointColor"`
	LineWidth    float64    `json:"lineWidth"`
	PointRadius  float64    `json:"pointRadius"`
	LineOpacity  float64    `json:"lineOpacity"`
	PointOpacity float64    `json:"pointOpacity"`
	FontSize     int        `json:"fontSize"`
	ShowLine     bool       `json:"showLine"`
	Count        int        `json:"count"`
	Length       string     `json:"length"`
	Points       []pointDTO `json:"points"`
}

// viewDTO — полный снимок сеанса. Fit просит страницу вписать точки в окно,
// Select — выделить в списке только что созданный трек.
type viewDTO struct {
	Tracks        []trackDTO `json:"tracks"`
	Status        string     `json:"status"`
	Error         string     `json:"error"`
	Fit           bool       `json:"fit"`
	ShowComments  bool       `json:"showComments"`
	Select        int        `json:"select,omitempty"`
	DemDir        string     `json:"demDir"`
	OnlineRelief  string     `json:"onlineRelief"`
	Basemap       string     `json:"basemap"`
	OfflineDir    string     `json:"offlineDir"`
	OfflineScheme string     `json:"offlineScheme"`
	OfflineURL    string     `json:"offlineURL"`
	OfflineName   string     `json:"offlineName"`
	OfflineMax    int        `json:"offlineMax"`
}

// hwnd возвращает дескриптор главного окна. Он нужен диалогам, чтобы они открывались поверх программы.
func (a *app) hwnd() uintptr {
	if a.owner == nil {
		return 0
	}
	return a.owner()
}

// dir — последняя папка диалогов открытия и сохранения трека.
func (a *app) dir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastDir
}

// view снимает блокировку и строит снимок. Вызывать, только если a.mu ещё не захвачен.
func (a *app) view() viewDTO {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.snapshotLocked()
}

// snapshotLocked строит снимок, который рисует страница. Вызывающий уже держит a.mu.
// Сама блокировку не трогает, поэтому её безопасно возвращать из любого пути с defer Unlock.
func (a *app) snapshotLocked() viewDTO {
	out := viewDTO{
		Tracks:        make([]trackDTO, 0, len(a.tracks)),
		Status:        a.status,
		Error:         a.errText,
		ShowComments:  a.showComments,
		DemDir:        a.demDir,
		OnlineRelief:  a.onlineRelief,
		Basemap:       a.basemap,
		OfflineDir:    a.offlineDir,
		OfflineScheme: a.offlineScheme,
		OfflineURL:    a.offlineURL,
		OfflineName:   a.offlineName,
		OfflineMax:    a.offlineMax,
	}
	for _, t := range a.tracks {
		pts := make([]pointDTO, 0, len(t.Points))
		for _, p := range t.Points {
			pts = append(pts, pointDTO{
				Lat: p.Lat, Lon: p.Lon, Comment: p.Comment, ShowCoords: p.ShowCoords,
				CommentX: num(p.CommentOffsetX, 14), CommentY: num(p.CommentOffsetY, -14),
				CoordX: num(p.CoordOffsetX, 14), CoordY: num(p.CoordOffsetY, 18),
			})
		}
		out.Tracks = append(out.Tracks, trackDTO{
			ID: t.ID, Name: t.Name, Visible: t.Visible,
			LineColor: t.Style.LineColor, PointColor: t.Style.PointColor,
			LineWidth: t.Style.LineWidth, PointRadius: t.Style.PointRadius,
			LineOpacity: t.Style.LineOpacity, PointOpacity: t.Style.PointOpacity,
			FontSize: t.Style.CommentFontSize, ShowLine: t.Style.ShowLine,
			Count:  len(t.Points),
			Length: domain.FormatLength(domain.TrackLengthM(t.Points)),
			Points: pts,
		})
	}
	return out
}

// num раскрывает необязательное смещение. nil означает, что подпись ещё на месте по умолчанию.
func num(p *float64, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	return *p
}

// floatPtr нужен, чтобы отличить «пользователь поставил ноль» от «смещения ещё нет».
func floatPtr(v float64) *float64 { return &v }

// State — первый снимок при открытии страницы.
// Fit включается, если файлы уже передали в командной строке.
func (a *app) State() viewDTO {
	v := a.view()
	v.Fit = len(v.Tracks) > 0
	return v
}

// Open показывает диалог книги. replace убирает треки, которые уже есть на карте.
func (a *app) Open(replace bool) viewDTO {
	path, ok := pickOpen(a.hwnd(), "Открыть XLSX", a.dir())
	if !ok {
		return a.view()
	}
	a.importFile(path, replace)
	v := a.view()
	v.Fit = v.Error == ""
	return v
}

// importFile читает книгу вне блокировки: разбор большого файла не должен держать окно.
// Номера новых треков продолжают палитру, а при замене начинаются с единицы.
func (a *app) importFile(path string, replace bool) {
	a.mu.Lock()
	start := a.nextID
	if start < 1 {
		start = 1
	}
	if replace {
		start = 1
	}
	a.mu.Unlock()

	tracks, stats, err := xlsxio.TracksFromFile(path, start)

	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastDir = filepath.Dir(path)
	if err != nil {
		a.errText = err.Error()
		a.status = filepath.Base(path) + ": " + err.Error()
		return
	}
	if replace {
		a.tracks = tracks
	} else {
		a.tracks = append(a.tracks, tracks...)
	}
	maxID := 0
	for _, t := range a.tracks {
		if t.ID > maxID {
			maxID = t.ID
		}
	}
	a.nextID = maxID + 1
	a.errText = ""
	a.status = stats.StatusLine(filepath.Base(path))
	if len(stats.Warnings) > 0 {
		a.status += " — " + strings.Join(stats.Warnings, " ")
	}
}

// SetVisible показывает или скрывает один трек, не удаляя его точки.
func (a *app) SetVisible(id int, visible bool) viewDTO {
	a.mu.Lock()
	for i := range a.tracks {
		if a.tracks[i].ID == id {
			a.tracks[i].Visible = visible
			if visible {
				a.status = "Трек показан: " + a.tracks[i].Name
			} else {
				a.status = "Трек скрыт: " + a.tracks[i].Name
			}
			a.errText = ""
			break
		}
	}
	a.mu.Unlock()
	return a.view()
}

// Delete убирает один трек из сеанса. Неизвестный номер молча игнорируется.
func (a *app) Delete(id int) viewDTO {
	a.mu.Lock()
	name := ""
	kept := a.tracks[:0]
	for _, t := range a.tracks {
		if t.ID == id {
			name = t.Name
			continue
		}
		kept = append(kept, t)
	}
	a.tracks = kept
	if name != "" {
		a.status = "Удалён трек " + name
		a.errText = ""
	}
	a.mu.Unlock()
	return a.view()
}

// DeleteTracks удаляет все перечисленные треки. Неизвестные номера пропускаются.
func (a *app) DeleteTracks(ids []int) viewDTO {
	drop := map[int]bool{}
	for _, id := range ids {
		drop[id] = true
	}
	a.mu.Lock()
	kept := make([]domain.Track, 0, len(a.tracks))
	removed := 0
	for _, track := range a.tracks {
		if drop[track.ID] {
			removed++
			continue
		}
		kept = append(kept, track)
	}
	a.tracks = kept
	if removed == 0 {
		a.status = "Треки не выбраны"
	} else {
		a.status = "Удалено треков: " + itoa(removed)
	}
	a.errText = ""
	a.mu.Unlock()
	return a.view()
}

// MergeTracks склеивает выбранные треки сверху вниз списка в один с именем «Группа».
// Новый трек встаёт на место первого из выбранных.
func (a *app) MergeTracks(ids []int) viewDTO {
	want := map[int]bool{}
	for _, id := range ids {
		want[id] = true
	}
	a.mu.Lock()
	var chosen []domain.Track
	names := make([]string, 0, len(a.tracks))
	for _, track := range a.tracks {
		names = append(names, track.Name)
		if want[track.ID] {
			chosen = append(chosen, track)
		}
	}
	if len(chosen) < 2 {
		a.status = "Для объединения выберите хотя бы два трека"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	points := make([]domain.Point, 0)
	for _, track := range chosen {
		points = append(points, track.Points...)
	}
	id := a.nextID
	if id < 1 {
		id = 1
	}
	created := domain.Track{
		ID: id, Name: uniqueName(names, "Группа"), Format: "group",
		Points: points, Visible: true, Style: domain.DefaultStyle(id),
	}
	next := make([]domain.Track, 0, len(a.tracks)-len(chosen)+1)
	placed := false
	for _, track := range a.tracks {
		if want[track.ID] {
			if !placed {
				next = append(next, created)
				placed = true
			}
			continue
		}
		next = append(next, track)
	}
	a.tracks = next
	a.nextID = id + 1
	a.errText = ""
	a.status = "Объединено треков: " + itoa(len(chosen)) + " в «" + created.Name + "»"
	a.mu.Unlock()
	view := a.view()
	view.Select = id
	return view
}

// ReorderTracks задаёт порядок панели. Номера, которых нет в списке, остаются в конце.
func (a *app) ReorderTracks(ids []int) viewDTO {
	a.mu.Lock()
	byID := map[int]domain.Track{}
	for _, track := range a.tracks {
		byID[track.ID] = track
	}
	next := make([]domain.Track, 0, len(a.tracks))
	seen := map[int]bool{}
	for _, id := range ids {
		track, ok := byID[id]
		if !ok || seen[id] {
			continue
		}
		next = append(next, track)
		seen[id] = true
	}
	for _, track := range a.tracks {
		if !seen[track.ID] {
			next = append(next, track)
		}
	}
	a.tracks = next
	a.errText = ""
	a.status = "Порядок треков изменён"
	a.mu.Unlock()
	return a.view()
}

// Clear убирает все треки. Измерения и свободные таблички живут только на странице и здесь не трогаются.
func (a *app) Clear() viewDTO {
	a.mu.Lock()
	a.tracks = nil
	a.status = "Треки очищены"
	a.errText = ""
	a.mu.Unlock()
	return a.view()
}

// Save спрашивает путь и пишет выбранный трек в xlsx или csv.
// Расширение берётся из фильтра диалога, а не только из набранного имени.
func (a *app) Save(id int) viewDTO {
	track, ok := a.copyTrack(id)
	if !ok {
		a.mu.Lock()
		a.status = "Сначала выберите трек в списке"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	suggested := strings.TrimSuffix(track.Name, filepath.Ext(track.Name))
	path, filter, ok := pickSave(a.hwnd(), "Сохранить трек", a.dir(), suggested)
	if !ok {
		return a.view()
	}
	var err error
	if filter == 2 || strings.EqualFold(filepath.Ext(path), ".csv") {
		path = withExt(path, ".csv")
		err = xlsxio.WriteTrackCSV(path, track.Points)
	} else {
		path = withExt(path, ".xlsx")
		err = xlsxio.WriteTrackXLSX(path, track.Points)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastDir = filepath.Dir(path)
	if err != nil {
		a.errText = err.Error()
		a.status = "Не удалось записать файл: " + err.Error()
		return a.snapshotLocked()
	}
	a.errText = ""
	a.status = "Сохранено: " + path
	return a.snapshotLocked()
}

// copyTrack снимает копию трека вместе с точками, чтобы запись файла шла уже без блокировки.
func (a *app) copyTrack(id int) (domain.Track, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.tracks {
		if t.ID == id {
			cp := t
			cp.Points = append([]domain.Point(nil), t.Points...)
			return cp, true
		}
	}
	return domain.Track{}, false
}

// find ищет трек по номеру. Вызывать только под a.mu: возвращается указатель внутрь среза.
func (a *app) find(id int) *domain.Track {
	for i := range a.tracks {
		if a.tracks[i].ID == id {
			return &a.tracks[i]
		}
	}
	return nil
}

// DeletePoint удаляет одну точку. Последняя точка снимает весь трек.
func (a *app) DeletePoint(trackID, index int) viewDTO {
	a.mu.Lock()
	track := a.find(trackID)
	if track == nil || index < 0 || index >= len(track.Points) {
		a.status = "Точка не найдена"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	track.Points = append(track.Points[:index], track.Points[index+1:]...)
	if len(track.Points) == 0 {
		name := track.Name
		kept := a.tracks[:0]
		for _, t := range a.tracks {
			if t.ID != trackID {
				kept = append(kept, t)
			}
		}
		a.tracks = kept
		a.status = "Удалена последняя точка, трек снят: " + name
	} else {
		a.status = "Точка удалена"
	}
	a.errText = ""
	a.mu.Unlock()
	return a.view()
}

// geoBox — один прямоугольник, нарисованный с Ctrl. Края могут прийти в любом порядке.
type geoBox struct {
	South float64 `json:"south"`
	West  float64 `json:"west"`
	North float64 `json:"north"`
	East  float64 `json:"east"`
}

// contains проверяет точку, предварительно упорядочив юг/север и запад/восток.
func (b geoBox) contains(lat, lon float64) bool {
	south, north := b.South, b.North
	if south > north {
		south, north = north, south
	}
	west, east := b.West, b.East
	if west > east {
		west, east = east, west
	}
	return lat >= south && lat <= north && lon >= west && lon <= east
}

// pointInBoxes сообщает, попала ли точка хотя бы в один прямоугольник.
func pointInBoxes(point domain.Point, boxes []geoBox) bool {
	for _, box := range boxes {
		if box.contains(point.Lat, point.Lon) {
			return true
		}
	}
	return false
}

// splitByBoxes делит точки на попавшие в рамки и оставшиеся. Порядок обеих частей сохраняется.
func splitByBoxes(points []domain.Point, boxes []geoBox) (inside, outside []domain.Point) {
	for _, point := range points {
		if pointInBoxes(point, boxes) {
			inside = append(inside, point)
		} else {
			outside = append(outside, point)
		}
	}
	return inside, outside
}

// dropTrack убирает трек из среза. Вызывать под a.mu.
func (a *app) dropTrack(id int) {
	next := a.tracks[:0]
	for _, item := range a.tracks {
		if item.ID != id {
			next = append(next, item)
		}
	}
	a.tracks = next
}

// DeletePointsInBoxes удаляет точки выбранного трека внутри любой из рамок.
// Трек без оставшихся точек убирается целиком.
func (a *app) DeletePointsInBoxes(trackID int, boxes []geoBox) viewDTO {
	a.mu.Lock()
	track := a.find(trackID)
	if track == nil {
		a.status = "Сначала выберите трек справа"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	_, kept := splitByBoxes(track.Points, boxes)
	removed := len(track.Points) - len(kept)
	if removed == 0 {
		a.status = "В выделенных областях нет точек выбранного трека"
		a.errText = ""
		a.mu.Unlock()
		return a.view()
	}
	name := track.Name
	if len(kept) == 0 {
		a.dropTrack(trackID)
		a.status = "Удалены все точки, трек снят: " + name
	} else {
		track.Points = kept
		a.status = "Удалено точек: " + itoa(removed) + " из «" + name + "»"
	}
	a.errText = ""
	a.mu.Unlock()
	return a.view()
}

// ExtractPointsInBoxes переносит точки внутри рамок в новый трек с именем «(выделение)».
func (a *app) ExtractPointsInBoxes(trackID int, boxes []geoBox) viewDTO {
	a.mu.Lock()
	track := a.find(trackID)
	if track == nil {
		a.status = "Сначала выберите трек справа"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	taken, kept := splitByBoxes(track.Points, boxes)
	if len(taken) == 0 {
		a.status = "В выделенных областях нет точек выбранного трека"
		a.errText = ""
		a.mu.Unlock()
		return a.view()
	}
	names := make([]string, len(a.tracks))
	for i, item := range a.tracks {
		names[i] = item.Name
	}
	id := a.nextID
	if id < 1 {
		id = 1
	}
	name := uniqueName(names, track.Name+" (выделение)")
	created := domain.Track{
		ID: id, Name: name, SourcePath: track.SourcePath, Format: "selection",
		Points: taken, Visible: true, Style: domain.DefaultStyle(id),
	}
	if len(kept) == 0 {
		a.dropTrack(trackID)
	} else {
		track.Points = kept
	}
	a.tracks = append(a.tracks, created)
	a.nextID = id + 1
	a.errText = ""
	a.status = "Вынесено точек: " + itoa(len(taken)) + " в «" + name + "»"
	a.mu.Unlock()
	view := a.view()
	view.Select = id
	return view
}

// uniqueName добавляет к занятому имени « 2», « 3» и так далее.
func uniqueName(existing []string, base string) string {
	taken := map[string]bool{}
	for _, name := range existing {
		taken[name] = true
	}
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

// TogglePointCoords показывает или скрывает табличку координат одной точки.
func (a *app) TogglePointCoords(trackID, index int) viewDTO {
	a.mu.Lock()
	track := a.find(trackID)
	if track == nil || index < 0 || index >= len(track.Points) {
		a.status = "Точка не найдена"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	track.Points[index].ShowCoords = !track.Points[index].ShowCoords
	if track.Points[index].ShowCoords {
		a.status = "Координаты точки показаны"
	} else {
		a.status = "Координаты точки скрыты"
	}
	a.errText = ""
	a.mu.Unlock()
	return a.view()
}

// UpdateOffset запоминает положение перетащенной подписи, в пикселях от её точки.
// Страница уже сдвинула табличку; здесь только сохраняется смещение.
// kind «coord» — табличка координат, всё остальное — комментарий.
func (a *app) UpdateOffset(trackID, index int, kind string, x, y float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	track := a.find(trackID)
	if track == nil || index < 0 || index >= len(track.Points) {
		return
	}
	point := &track.Points[index]
	switch kind {
	case "coord":
		point.CoordOffsetX = floatPtr(x)
		point.CoordOffsetY = floatPtr(y)
	default:
		point.CommentOffsetX = floatPtr(x)
		point.CommentOffsetY = floatPtr(y)
	}
}

// ToggleComments включает или выключает подписи комментариев на всей карте.
func (a *app) ToggleComments() viewDTO {
	a.mu.Lock()
	a.showComments = !a.showComments
	if a.showComments {
		a.status = "Высоты показаны. Табличку можно перетащить."
	} else {
		a.status = "Высоты скрыты"
	}
	a.errText = ""
	a.mu.Unlock()
	return a.view()
}

// SetStyle применяет окно оформления к одному треку.
// Цвет принимается только как #RRGGBB, числа зажимаются в допустимые пределы.
func (a *app) SetStyle(id int, lineColor string, lineWidth float64, pointColor string, pointRadius, lineOpacity, pointOpacity float64, fontSize int, showLine bool) viewDTO {
	a.mu.Lock()
	track := a.find(id)
	if track == nil {
		a.status = "Сначала выберите трек в списке"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	if validColor(lineColor) {
		track.Style.LineColor = lineColor
	}
	if validColor(pointColor) {
		track.Style.PointColor = pointColor
	}
	track.Style.LineWidth = clamp(lineWidth, 1, 20)
	track.Style.PointRadius = clamp(pointRadius, 2, 30)
	track.Style.LineOpacity = clamp(lineOpacity, 0.05, 1)
	track.Style.PointOpacity = clamp(pointOpacity, 0.05, 1)
	if fontSize < 8 {
		fontSize = 8
	}
	if fontSize > 36 {
		fontSize = 36
	}
	track.Style.CommentFontSize = fontSize
	track.Style.ShowLine = showLine
	a.status = "Стиль обновлён: " + track.Name
	a.errText = ""
	a.mu.Unlock()
	return a.view()
}

// clamp ограничивает число отрезком [lo, hi].
func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// validColor принимает только семь знаков вида #RRGGBB. Произвольный CSS отвергается.
func validColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}
