package main

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	profileWndW        = 980
	profileWndH        = 560
	wmPaint            = 0x000F
	wmSize             = 0x0005
	wmClose            = 0x0010
	wmDestroy          = 0x0002
	wmMouseMove        = 0x0200
	wmLButtonDown      = 0x0201
	wmLButtonUp        = 0x0202
	wmLButtonDblClk    = 0x0203
	wmRButtonUp        = 0x0205
	wmKeyDown          = 0x0100
	mkControl          = 0x0008
	wmContextMenu      = 0x007B
	wmMouseLeave       = 0x02A3
	wmEraseBkgnd       = 0x0014
	tmeLeave           = 0x00000002
	csHRedraw          = 0x0002
	csVRedraw          = 0x0001
	csDblClks          = 0x0008
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	swShow             = 5
	transparent        = 1
	mfString           = 0x00000000
	tpmRightButton     = 0x0002
	tpmReturnCmd       = 0x0100
	idDeleteMarker     = 4101
	idSaveProfile      = 4102
	idResetProfile     = 4103
	stockNullPen       = 8
	idcArrow           = 32512
)

var (
	procSetBkMode           = gdi32.NewProc("SetBkMode")
	procSetTextColor        = gdi32.NewProc("SetTextColor")
	procTextOutW            = gdi32.NewProc("TextOutW")
	procCreatePen           = gdi32.NewProc("CreatePen")
	procCreateSolidBrush    = gdi32.NewProc("CreateSolidBrush")
	procMoveToEx            = gdi32.NewProc("MoveToEx")
	procLineTo              = gdi32.NewProc("LineTo")
	procEllipse             = gdi32.NewProc("Ellipse")
	procPolygon             = gdi32.NewProc("Polygon")
	procRectangle           = gdi32.NewProc("Rectangle")
	procCreateFontW         = gdi32.NewProc("CreateFontW")
	procCreateCompatibleBmp = gdi32.NewProc("CreateCompatibleBitmap")
	procGetStockObject      = gdi32.NewProc("GetStockObject")
	procRegisterClassEx     = user32.NewProc("RegisterClassExW")
	procCreateWindowEx      = user32.NewProc("CreateWindowExW")
	procDefWindowProc       = user32.NewProc("DefWindowProcW")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
	procTrackMouseEvent     = user32.NewProc("TrackMouseEvent")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procIsWindow            = user32.NewProc("IsWindow")
	procSetWindowText       = user32.NewProc("SetWindowTextW")
	procLoadCursor          = user32.NewProc("LoadCursorW")
	procScreenToClient      = user32.NewProc("ScreenToClient")
	procSetCapture          = user32.NewProc("SetCapture")
	procReleaseCapture      = user32.NewProc("ReleaseCapture")
	procGetKeyState         = user32.NewProc("GetKeyState")
	procIntersectClipRect   = gdi32.NewProc("IntersectClipRect")
	procSelectClipRgn       = gdi32.NewProc("SelectClipRgn")
	profileWndProcCB        = windows.NewCallback(profileWndProc)
)

type profilePad struct{ l, r, t, b int }

type pinnedX struct{ km float64 }

type profileHost struct {
	hwnd       uintptr
	data       profileDTO
	terrainX   []float64
	terrainY   []float64
	dist       []float64
	lats       []float64
	lons       []float64
	markX      []float64
	markY      []float64
	vertexX    []float64
	vertexZ    []float64
	hasMarks   bool
	app        *app
	zmin       float64
	zmax       float64
	fullZMin   float64
	fullZMax   float64
	length     float64
	viewKm0    float64
	viewKm1    float64
	dragKind   string
	dragX      int
	dragY      int
	zoomX      int
	zoomY      int
	dragKm     float64
	dragZ      float64
	cursor     float64
	haveCursor bool
	inside     bool
	tracked    bool
	pins       []pinnedX
	pad        profilePad
	width      int
	height     int
}

var (
	profileClassAtom uintptr
	profileInstance  uintptr
	profileWindow    *profileHost
	profileWindows   = map[uintptr]*profileHost{}
)

func (a *app) ShowTrackProfile(id int) profileDTO {
	a.mu.Lock()
	track := a.find(id)
	if track == nil || len(track.Points) < 2 {
		a.mu.Unlock()
		return profileDTO{Error: "Выберите трек хотя бы из двух точек"}
	}
	name := track.Name
	src := append([]domainPoint(nil), toDomain(track.Points)...)
	source := a.onlineRelief
	a.mu.Unlock()
	if source == "" && (a.dem == nil || !a.dem.ready()) {
		return profileDTO{Error: "Укажите в настройках автономную карту рельефа или онлайн-рельеф"}
	}
	return a.profileInBackground(name, src, source)
}

func (a *app) openProfileWindow(dto profileDTO) error {
	if profileWindow != nil {
		alive, _, _ := procIsWindow.Call(profileWindow.hwnd)
		if alive != 0 {
			profileWindow.reset(dto)
			title, _ := windows.UTF16PtrFromString("Разрез рельефа — " + dto.Name)
			procSetWindowText.Call(profileWindow.hwnd, uintptr(unsafe.Pointer(title)))
			procInvalidateRect.Call(profileWindow.hwnd, 0, 1)
			procShowWindow.Call(profileWindow.hwnd, swShow)
			procSetForegroundWindow.Call(profileWindow.hwnd)
			return nil
		}
	}
	if err := ensureProfileClass(); err != nil {
		return err
	}
	host := &profileHost{pad: profilePad{l: 68, r: 24, t: 78, b: 46}, app: a}
	host.reset(dto)
	title, _ := windows.UTF16PtrFromString("Разрез рельефа — " + dto.Name)
	className, _ := windows.UTF16PtrFromString("trekerProfile")
	hwnd, _, callErr := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow|wsVisible,
		120, 80, profileWndW, profileWndH,
		a.hwnd(), 0, profileInstance, 0,
	)
	if hwnd == 0 {
		if callErr != nil {
			return fmt.Errorf("Не удалось открыть окно разреза: %v", callErr)
		}
		return fmt.Errorf("Не удалось открыть окно разреза")
	}
	host.hwnd = hwnd
	profileWindow = host
	profileWindows[hwnd] = host
	procShowWindow.Call(hwnd, swShow)
	procSetForegroundWindow.Call(hwnd)
	return nil
}

func (h *profileHost) reset(dto profileDTO) {
	*h = profileHost{hwnd: h.hwnd, pad: h.pad, data: dto, app: h.app}
	if h.pad.l == 0 {
		h.pad = profilePad{l: 68, r: 24, t: 78, b: 46}
	}
	h.length = dto.LengthKm
	if h.length < 0.001 {
		h.length = 0.001
	}
	for _, point := range dto.Points {
		h.dist = append(h.dist, point.DistanceKm)
		h.lats = append(h.lats, point.Lat)
		h.lons = append(h.lons, point.Lon)
		h.terrainX = append(h.terrainX, point.DistanceKm)
		if point.Ok && !math.IsNaN(point.Elevation) {
			h.terrainY = append(h.terrainY, point.Elevation)
		} else {
			h.terrainY = append(h.terrainY, math.NaN())
		}
	}
	for _, mark := range dto.Vertices {
		if mark.MarkOk && !math.IsNaN(mark.Mark) {
			h.hasMarks = true
		}
		h.markX = append(h.markX, mark.DistanceKm)
		if mark.MarkOk && !math.IsNaN(mark.Mark) {
			h.markY = append(h.markY, mark.Mark)
		} else {
			h.markY = append(h.markY, math.NaN())
		}
		if mark.Ok && !math.IsNaN(mark.Elevation) {
			h.vertexX = append(h.vertexX, mark.DistanceKm)
			h.vertexZ = append(h.vertexZ, mark.Elevation)
		}
	}
	series := make([]float64, 0, len(h.terrainY)+len(h.markY))
	for _, value := range h.terrainY {
		if !math.IsNaN(value) {
			series = append(series, value)
		}
	}
	if h.hasMarks {
		for _, value := range h.markY {
			if !math.IsNaN(value) {
				series = append(series, value)
			}
		}
	}
	if len(series) == 0 {
		h.zmin, h.zmax = 0, 100
		return
	}
	h.zmin, h.zmax = series[0], series[0]
	for _, value := range series[1:] {
		if value < h.zmin {
			h.zmin = value
		}
		if value > h.zmax {
			h.zmax = value
		}
	}
	// Нижняя граница разреза всегда 0 м, даже если весь трек выше.
	if h.zmin > 0 {
		h.zmin = 0
	}
	pad := math.Max(20, (h.zmax-h.zmin)*0.08)
	if h.zmin < 0 {
		h.zmin -= pad
	}
	h.zmax += pad
	if h.zmax-h.zmin < 1 {
		h.zmax = h.zmin + 20
	}
	if h.zmax <= 0 {
		h.zmax = 20
	}
	h.fullZMin, h.fullZMax = h.zmin, h.zmax
	h.viewKm0, h.viewKm1 = 0, h.length
}

func ensureProfileClass() error {
	if profileClassAtom != 0 {
		return nil
	}
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return fmt.Errorf("Не удалось открыть окно разреза: %v", err)
	}
	profileInstance = uintptr(instance)
	name, _ := windows.UTF16PtrFromString("trekerProfile")
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	wc := wndClassEx{
		size:       uint32(unsafe.Sizeof(wndClassEx{})),
		style:      csHRedraw | csVRedraw | csDblClks,
		wndProc:    profileWndProcCB,
		instance:   profileInstance,
		cursor:     cursor,
		className:  uintptr(unsafe.Pointer(name)),
		background: 6,
	}
	atom, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		if callErr != nil {
			return fmt.Errorf("Не удалось открыть окно разреза: %v", callErr)
		}
		return fmt.Errorf("Не удалось открыть окно разреза")
	}
	profileClassAtom = atom
	return nil
}

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   uintptr
	className  uintptr
	iconSm     uintptr
}

type paintStruct struct {
	hdc       uintptr
	erase     int32
	rcPaint   rect
	restore   int32
	incUpdate int32
	reserved  [32]byte
}

type rect struct{ left, top, right, bottom int32 }
type point struct{ x, y int32 }
type trackMouse struct {
	size      uint32
	flags     uint32
	hwnd      uintptr
	hoverTime uint32
}

func profileWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	host := profileWindows[hwnd]
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmSize:
		if host != nil {
			procInvalidateRect.Call(hwnd, 0, 0)
		}
	case wmPaint:
		if host != nil {
			var ps paintStruct
			hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			host.paint(hdc)
			procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			return 0
		}
	case wmLButtonDown:
		if host != nil {
			x := int(int16(lp & 0xffff))
			y := int(int16((lp >> 16) & 0xffff))
			if host.hitPlot(x, y) {
				host.beginDrag(x, y, wp&mkControl != 0 || keyDown(0x11))
				procSetCapture.Call(hwnd)
			}
			return 0
		}
	case wmLButtonUp:
		if host != nil && host.dragKind != "" {
			x := int(int16(lp & 0xffff))
			y := int(int16((lp >> 16) & 0xffff))
			host.finishDrag(x, y)
			procReleaseCapture.Call()
			procInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
	case wmKeyDown:
		if host != nil && wp == 0x1B && host.zoomed() {
			host.resetView()
			procInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
	case wmMouseMove:
		if host != nil {
			if !host.tracked {
				info := trackMouse{size: uint32(unsafe.Sizeof(trackMouse{})), flags: tmeLeave, hwnd: hwnd}
				procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&info)))
				host.tracked = true
			}
			x := int(int16(lp & 0xffff))
			y := int(int16((lp >> 16) & 0xffff))
			if host.dragKind == "pan" {
				host.panTo(x, y)
				procInvalidateRect.Call(hwnd, 0, 0)
				return 0
			}
			if host.dragKind == "zoom" {
				host.zoomX, host.zoomY = x, y
				procInvalidateRect.Call(hwnd, 0, 0)
				return 0
			}
			km := host.kmAt(x)
			if host.inside && host.haveCursor && math.Abs(km-host.cursor) < host.viewSpan()/500 {
				return 0
			}
			host.inside = true
			host.haveCursor = true
			host.cursor = km
			procInvalidateRect.Call(hwnd, 0, 0)
			return 0
		}
	case wmMouseLeave:
		if host != nil {
			host.inside = false
			host.tracked = false
			host.haveCursor = false
			procInvalidateRect.Call(hwnd, 0, 0)
		}
	case wmLButtonDblClk:
		if host != nil {
			x := int(int16(lp & 0xffff))
			y := int(int16((lp >> 16) & 0xffff))
			if host.hitPlot(x, y) {
				host.pins = append(host.pins, pinnedX{km: host.kmAt(x)})
				procInvalidateRect.Call(hwnd, 0, 0)
			}
			return 0
		}
	case wmRButtonUp:
		if host != nil {
			host.popupMenu(int(int16(lp&0xffff)), int(int16((lp>>16)&0xffff)))
			return 0
		}
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		delete(profileWindows, hwnd)
		if profileWindow != nil && profileWindow.hwnd == hwnd {
			profileWindow = nil
		}
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wp, lp)
	return r
}

func (h *profileHost) popupMenu(x, y int) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	saveLabel, _ := windows.UTF16PtrFromString("Сохранить разрез…")
	procAppendMenuW.Call(menu, mfString, idSaveProfile, uintptr(unsafe.Pointer(saveLabel)))
	if h.zoomed() {
		resetLabel, _ := windows.UTF16PtrFromString("Вернуть первоначальный масштаб")
		procAppendMenuW.Call(menu, mfString, idResetProfile, uintptr(unsafe.Pointer(resetLabel)))
	}
	idx := h.hitPin(x)
	if idx >= 0 {
		deleteLabel, _ := windows.UTF16PtrFromString("Удалить маркер")
		procAppendMenuW.Call(menu, mfString, idDeleteMarker, uintptr(unsafe.Pointer(deleteLabel)))
	}
	pt := point{int32(x), int32(y)}
	procClientToScreen.Call(h.hwnd, uintptr(unsafe.Pointer(&pt)))
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd, uintptr(pt.x), uintptr(pt.y), 0, h.hwnd, 0)
	switch cmd {
	case idDeleteMarker:
		if idx >= 0 && idx < len(h.pins) {
			h.pins = append(h.pins[:idx], h.pins[idx+1:]...)
			procInvalidateRect.Call(h.hwnd, 0, 0)
		}
	case idSaveProfile:
		h.saveImage()
	case idResetProfile:
		h.resetView()
		procInvalidateRect.Call(h.hwnd, 0, 0)
	}
}

func (h *profileHost) saveImage() {
	if h.app == nil {
		messageBox("Разрез", "Не удалось сохранить разрез: нет связи с программой")
		return
	}
	procSetForegroundWindow.Call(h.hwnd)
	wasInside := h.inside
	h.inside = false
	img, err := h.renderImage()
	h.inside = wasInside
	if err != nil {
		messageBox("Разрез", err.Error())
		return
	}
	dir := h.app.shotDir()
	path, filter, ok := pickSaveShot(h.hwnd, "Сохранить разрез", dir, nextProfileName(dir))
	if !ok {
		return
	}
	switch filter {
	case 2:
		path = withExt(path, ".jpg")
	case 3:
		path = withExt(path, ".bmp")
	default:
		path = withExt(path, ".png")
	}
	if err := writeImage(path, img); err != nil {
		messageBox("Разрез", "Не удалось записать разрез: "+err.Error())
		return
	}
	h.app.mu.Lock()
	h.app.lastShotDir = filepath.Dir(path)
	h.app.status = "Разрез сохранён: " + path
	h.app.errText = ""
	h.app.mu.Unlock()
}

func (h *profileHost) renderImage() (*image.RGBA, error) {
	w, ht := h.clientSize()
	if w < 2 || ht < 2 {
		return nil, fmt.Errorf("окно разреза слишком маленькое")
	}
	h.width, h.height = w, ht
	shot, err := newDIB(w, ht)
	if err != nil {
		return nil, err
	}
	defer shot.close()
	h.draw(shot.mem, w, ht)
	return shot.image(), nil
}

func (h *profileHost) clientSize() (int, int) {
	var rc rect
	procGetClientRect.Call(h.hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.right - rc.left)
	ht := int(rc.bottom - rc.top)
	if w < 240 {
		w = 240
	}
	if ht < 180 {
		ht = 180
	}
	return w, ht
}

func (h *profileHost) plotBox(w, ht int) (int, int, int, int) {
	return h.pad.l, h.pad.t, w - h.pad.r, ht - h.pad.b
}

// keyDown сообщает, зажата ли клавиша. 0x11 — Control.
func keyDown(vk uintptr) bool {
	state, _, _ := procGetKeyState.Call(vk)
	return state&0x8000 != 0
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// zAt переводит пиксель графика в высоту. За пределами поля значение не зажимается:
// так рамка увеличения может захватить край шкалы.
func (h *profileHost) zAt(py int) float64 {
	_, top, _, bottom := h.plotBox(h.width, h.height)
	span := float64(bottom - top)
	if span < 1 {
		span = 1
	}
	t := float64(bottom-py) / span
	return h.zmin + t*(h.zmax-h.zmin)
}

// beginDrag запоминает точку захвата. С Ctrl это рамка увеличения, без него — сдвиг графика.
func (h *profileHost) beginDrag(x, y int, zoom bool) {
	h.dragX, h.dragY = x, y
	h.zoomX, h.zoomY = x, y
	h.dragKm = h.kmAt(x)
	h.dragZ = h.zAt(y)
	if zoom {
		h.dragKind = "zoom"
		h.inside = false
		return
	}
	h.dragKind = "pan"
	h.inside = false
}

// panTo сдвигает видимые расстояние и высоту так, чтобы точка захвата следовала за мышью.
func (h *profileHost) panTo(x, y int) {
	w, ht := h.clientSize()
	h.width, h.height = w, ht
	left, _, right, bottom := h.plotBox(w, ht)
	if right <= left || bottom <= h.pad.t {
		return
	}
	kmWidth, zHeight := h.viewSpan(), h.zmax-h.zmin
	// Доля поля считается от точки захвата, а не от текущего положения:
	// само окно во время жеста меняется.
	km0 := h.dragKm - float64(h.dragX-left)/float64(right-left)*kmWidth - float64(x-h.dragX)/float64(right-left)*kmWidth
	z0 := h.dragZ - float64(bottom-h.dragY)/float64(bottom-h.pad.t)*zHeight + float64(y-h.dragY)/float64(bottom-h.pad.t)*zHeight
	h.viewKm0, h.viewKm1 = km0, km0+kmWidth
	h.zmin, h.zmax = z0, z0+zHeight
	h.clampFloor()
}

// finishDrag применяет рамку, если она не короче 8 пикселей. Иначе это был простой щелчок.
func (h *profileHost) finishDrag(x, y int) {
	kind := h.dragKind
	h.dragKind = ""
	if kind != "zoom" {
		return
	}
	if absInt(x-h.dragX) < 8 || absInt(y-h.dragY) < 8 {
		return
	}
	km0, km1 := h.kmAt(h.dragX), h.kmAt(x)
	z0, z1 := h.zAt(h.dragY), h.zAt(y)
	if km0 > km1 {
		km0, km1 = km1, km0
	}
	if z0 > z1 {
		z0, z1 = z1, z0
	}
	if km1-km0 < 0.001 {
		km1 = km0 + 0.001
	}
	if z1-z0 < 1 {
		z1 = z0 + 1
	}
	h.viewKm0, h.viewKm1 = km0, km1
	h.zmin, h.zmax = z0, z1
	h.clampFloor()
}

// clampFloor не даёт нижней границе шкалы опуститься ниже -15 м.
// Верхняя граница сдвигается на ту же величину, чтобы масштаб не прыгал.
func (h *profileHost) clampFloor() {
	const floor = -15.0
	if h.zmin < floor {
		h.zmax += floor - h.zmin
		h.zmin = floor
	}
}

// zoomed сообщает, отличается ли видимая область от всего разреза.
func (h *profileHost) zoomed() bool {
	return math.Abs(h.viewKm0) > 0.0001 || math.Abs(h.viewKm1-h.length) > 0.0001 ||
		math.Abs(h.zmin-h.fullZMin) > 0.01 || math.Abs(h.zmax-h.fullZMax) > 0.01
}

// resetView возвращает весь трек и полную шкалу высоты.
func (h *profileHost) resetView() {
	h.viewKm0, h.viewKm1 = 0, h.length
	h.zmin, h.zmax = h.fullZMin, h.fullZMax
	h.dragKind = ""
}

func (h *profileHost) viewSpan() float64 {
	span := h.viewKm1 - h.viewKm0
	if span < 0.001 {
		return 0.001
	}
	return span
}

func (h *profileHost) xOf(km float64, w int) int {
	_, _, right, _ := h.plotBox(w, h.height)
	span := float64(right - h.pad.l)
	if span < 1 {
		span = 1
	}
	return h.pad.l + int(math.Round((km-h.viewKm0)/h.viewSpan()*span))
}

func (h *profileHost) yOf(z float64, ht int) int {
	_, top, _, bottom := h.plotBox(h.width, ht)
	span := float64(bottom - top)
	if span < 1 {
		span = 1
	}
	t := (z - h.zmin) / (h.zmax - h.zmin)
	return bottom - int(math.Round(t*span))
}

func (h *profileHost) kmAt(px int) float64 {
	w, ht := h.clientSize()
	h.width, h.height = w, ht
	left, _, right, _ := h.plotBox(w, ht)
	if right <= left {
		return 0
	}
	t := float64(px-left) / float64(right-left)
	return h.viewKm0 + t*h.viewSpan()
}

func (h *profileHost) hitPlot(x, y int) bool {
	w, ht := h.clientSize()
	left, top, right, bottom := h.plotBox(w, ht)
	return x >= left && x <= right && y >= top && y <= bottom
}

func (h *profileHost) hitPin(px int) int {
	w, _ := h.clientSize()
	h.width = w
	best, bestD := -1, 8
	for i, pin := range h.pins {
		d := absInt(h.xOf(pin.km, w) - px)
		if d < bestD {
			bestD, best = d, i
		}
	}
	return best
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

type readout struct {
	km, terrain, mark, lat, lon float64
}

func (h *profileHost) sample(km float64) readout {
	out := readout{
		km:      km,
		terrain: interpLine(h.terrainX, h.terrainY, km),
		lat:     interpLine(h.dist, h.lats, km),
		lon:     interpLine(h.dist, h.lons, km),
		mark:    math.NaN(),
	}
	if h.hasMarks {
		out.mark = interpLine(h.markX, h.markY, km)
	}
	return out
}

func interpLine(xs, ys []float64, xq float64) float64 {
	if len(xs) == 0 || len(xs) != len(ys) || xq < xs[0] || xq > xs[len(xs)-1] {
		return math.NaN()
	}
	i := 0
	for i < len(xs) && xs[i] < xq {
		i++
	}
	if i <= 0 {
		return finiteOrNaN(ys[0])
	}
	if i >= len(xs) {
		return finiteOrNaN(ys[len(ys)-1])
	}
	ya, yb := ys[i-1], ys[i]
	if math.IsNaN(ya) || math.IsNaN(yb) {
		return math.NaN()
	}
	xa, xb := xs[i-1], xs[i]
	if xb == xa {
		return ya
	}
	return ya + (yb-ya)*((xq-xa)/(xb-xa))
}

func finiteOrNaN(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return math.NaN()
	}
	return v
}

func (h *profileHost) paint(target uintptr) {
	w, ht := h.clientSize()
	h.width, h.height = w, ht
	mem, _, _ := procCreateCompatibleDC.Call(target)
	if mem == 0 {
		h.draw(target, w, ht)
		return
	}
	bmp, _, _ := procCreateCompatibleBmp.Call(target, uintptr(w), uintptr(ht))
	if bmp == 0 {
		procDeleteDC.Call(mem)
		h.draw(target, w, ht)
		return
	}
	old, _, _ := procSelectObject.Call(mem, bmp)
	h.draw(mem, w, ht)
	procBitBlt.Call(target, 0, 0, uintptr(w), uintptr(ht), mem, 0, 0, srcCopy)
	procSelectObject.Call(mem, old)
	procDeleteObject.Call(bmp)
	procDeleteDC.Call(mem)
}

func (h *profileHost) draw(hdc uintptr, w, ht int) {
	font := createFont(-15)
	oldFont, _, _ := procSelectObject.Call(hdc, font)
	procSetBkMode.Call(hdc, transparent)
	fillBox(hdc, 0, 0, w, ht, rgb(247, 244, 238))
	left, top, right, bottom := h.plotBox(w, ht)
	fillBox(hdc, left, top, right-left, bottom-top, rgb(255, 255, 255))

	procSetTextColor.Call(hdc, rgb(90, 90, 90))
	for i := 0; i <= 4; i++ {
		z := h.zmin + (h.zmax-h.zmin)*float64(i)/4
		y := h.yOf(z, ht)
		stroke(hdc, left, y, right, y, rgb(226, 222, 214), 1)
		textOut(hdc, 6, y-8, fmt.Sprintf("%.0f", z))
	}
	for i := 0; i <= 4; i++ {
		km := h.viewKm0 + h.viewSpan()*float64(i)/4
		x := h.xOf(km, w)
		stroke(hdc, x, top, x, bottom, rgb(226, 222, 214), 1)
		textOut(hdc, x-14, bottom+8, fmt.Sprintf("%.1f", km))
	}
	stroke(hdc, left, top, right, top, rgb(180, 174, 164), 1)
	stroke(hdc, left, top, left, bottom, rgb(180, 174, 164), 1)
	stroke(hdc, left, bottom, right, bottom, rgb(180, 174, 164), 1)

	// Линия и заливка не должны выходить за рамку графика при сдвиге и увеличении.
	procIntersectClipRect.Call(hdc, uintptr(left), uintptr(top), uintptr(right+1), uintptr(bottom+1))
	base := h.yOf(h.zmin, ht)
	for i := 0; i+1 < len(h.terrainX); i++ {
		ya, yb := h.terrainY[i], h.terrainY[i+1]
		if math.IsNaN(ya) || math.IsNaN(yb) {
			continue
		}
		quad(hdc,
			h.xOf(h.terrainX[i], w), h.yOf(ya, ht),
			h.xOf(h.terrainX[i+1], w), h.yOf(yb, ht),
			base, rgb(196, 165, 116),
		)
	}
	strokeSeries(hdc, h.terrainX, h.terrainY, w, ht, h, rgb(92, 58, 30), 2)
	if h.hasMarks {
		strokeSeries(hdc, h.markX, h.markY, w, ht, h, rgb(26, 82, 118), 2)
		for i := range h.markX {
			if math.IsNaN(h.markY[i]) {
				continue
			}
			dot(hdc, h.xOf(h.markX[i], w), h.yOf(h.markY[i], ht), 4, rgb(93, 173, 226), rgb(26, 82, 118))
		}
	} else {
		for i := range h.vertexX {
			x := h.xOf(h.vertexX[i], w)
			y := h.yOf(h.vertexZ[i], ht)
			stroke(hdc, x, top, x, bottom, rgb(42, 111, 219), 1)
			dot(hdc, x, y, 4, rgb(192, 57, 43), rgb(192, 57, 43))
		}
	}

	for _, pin := range h.pins {
		h.drawReadout(hdc, w, ht, pin.km, true)
	}
	if h.inside && h.dragKind == "" {
		h.drawReadout(hdc, w, ht, h.cursor, false)
	}
	if h.dragKind == "zoom" {
		x0, x1 := h.dragX, h.zoomX
		y0, y1 := h.dragY, h.zoomY
		stroke(hdc, minInt(x0, x1), minInt(y0, y1), maxInt(x0, x1), minInt(y0, y1), rgb(42, 111, 219), 1)
		stroke(hdc, maxInt(x0, x1), minInt(y0, y1), maxInt(x0, x1), maxInt(y0, y1), rgb(42, 111, 219), 1)
		stroke(hdc, maxInt(x0, x1), maxInt(y0, y1), minInt(x0, x1), maxInt(y0, y1), rgb(42, 111, 219), 1)
		stroke(hdc, minInt(x0, x1), maxInt(y0, y1), minInt(x0, x1), minInt(y0, y1), rgb(42, 111, 219), 1)
	}
	procSelectClipRgn.Call(hdc, 0)

	procSetTextColor.Call(hdc, rgb(40, 40, 40))
	textOut(hdc, left, 8, h.statusText())
	textOut(hdc, w/2-52, ht-18, "Расстояние, км")
	// Подпись оси не должна наезжать на верхнее деление шкалы.
	textOut(hdc, 6, 28, "Высота, м")
	procSelectObject.Call(hdc, oldFont)
	procDeleteObject.Call(font)
}

func (h *profileHost) statusText() string {
	count := 0
	minZ, maxZ := 0.0, 0.0
	for _, z := range h.terrainY {
		if math.IsNaN(z) {
			continue
		}
		if count == 0 || z < minZ {
			minZ = z
		}
		if count == 0 || z > maxZ {
			maxZ = z
		}
		count++
	}
	if count == 0 {
		return fmt.Sprintf("%s · длина %.2f км · нет данных рельефа", h.data.Name, h.length)
	}
	text := fmt.Sprintf("%s · %.2f км · отсчётов %d · рельеф %.0f…%.0f м · без данных %d",
		h.data.Name, h.length, count, minZ, maxZ, h.data.Missing)
	if h.data.Source != "" {
		text += " · " + h.data.Source
	}
	if h.hasMarks {
		minM, maxM, n := 0.0, 0.0, 0
		for _, z := range h.markY {
			if math.IsNaN(z) {
				continue
			}
			if n == 0 || z < minM {
				minM = z
			}
			if n == 0 || z > maxM {
				maxM = z
			}
			n++
		}
		if n > 0 {
			text += fmt.Sprintf(" · линия трека %.0f…%.0f м", minM, maxM)
		}
	}
	return text
}

func (h *profileHost) drawReadout(hdc uintptr, w, ht int, km float64, pinned bool) {
	sample := h.sample(km)
	x := h.xOf(km, w)
	_, top, _, bottom := h.plotBox(w, ht)
	color := rgb(192, 57, 43)
	if pinned {
		stroke(hdc, x, top, x, bottom, color, 1)
	} else {
		for y := top; y < bottom; y += 6 {
			end := y + 3
			if end > bottom {
				end = bottom
			}
			stroke(hdc, x, y, x, end, color, 1)
		}
	}
	alignRight := x > w-150
	dx := 8
	if alignRight {
		dx = -8
	}
	h.placeHeight(hdc, x, sample.terrain, dx, alignRight, ht, rgb(92, 58, 30))
	if h.hasMarks {
		h.placeHeight(hdc, x, sample.mark, dx, alignRight, ht, rgb(26, 82, 118))
	}
	if !math.IsNaN(sample.lat) && !math.IsNaN(sample.lon) {
		procSetTextColor.Call(hdc, rgb(28, 40, 51))
		tx := x + dx
		if alignRight {
			tx = x + dx - 84
		}
		textOut(hdc, tx, bottom-36, fmt.Sprintf("ш: %.5f", sample.lat))
		textOut(hdc, tx, bottom-18, fmt.Sprintf("д: %.5f", sample.lon))
	}
	if h.hasMarks && !math.IsNaN(sample.terrain) && !math.IsNaN(sample.mark) {
		procSetTextColor.Call(hdc, color)
		tx := x + dx
		if alignRight {
			tx = x + dx - 72
		}
		textOut(hdc, tx, top+4, fmt.Sprintf("Δ %+.1f м", sample.mark-sample.terrain))
	}
}

func (h *profileHost) placeHeight(hdc uintptr, x int, value float64, dx int, alignRight bool, ht int, color uintptr) {
	if math.IsNaN(value) {
		return
	}
	y := h.yOf(value, ht)
	dot(hdc, x, y, 4, color, color)
	procSetTextColor.Call(hdc, color)
	tx := x + dx
	if alignRight {
		tx = x + dx - 58
	}
	ty := y - 16
	if ty < h.pad.t {
		ty = y + 6
	}
	textOut(hdc, tx, ty, fmt.Sprintf("%.1f м", value))
}

func strokeSeries(hdc uintptr, xs, ys []float64, w, ht int, h *profileHost, color uintptr, width int) {
	pen, _, _ := procCreatePen.Call(0, uintptr(width), color)
	old, _, _ := procSelectObject.Call(hdc, pen)
	started := false
	for i := range xs {
		if math.IsNaN(ys[i]) {
			started = false
			continue
		}
		x, y := h.xOf(xs[i], w), h.yOf(ys[i], ht)
		if !started {
			procMoveToEx.Call(hdc, uintptr(x), uintptr(y), 0)
			started = true
			continue
		}
		procLineTo.Call(hdc, uintptr(x), uintptr(y))
	}
	procSelectObject.Call(hdc, old)
	procDeleteObject.Call(pen)
}

func stroke(hdc uintptr, x0, y0, x1, y1 int, color uintptr, width int) {
	pen, _, _ := procCreatePen.Call(0, uintptr(width), color)
	old, _, _ := procSelectObject.Call(hdc, pen)
	procMoveToEx.Call(hdc, uintptr(x0), uintptr(y0), 0)
	procLineTo.Call(hdc, uintptr(x1), uintptr(y1))
	procSelectObject.Call(hdc, old)
	procDeleteObject.Call(pen)
}

func quad(hdc uintptr, x0, y0, x1, y1, base int, color uintptr) {
	pts := [4]point{{int32(x0), int32(y0)}, {int32(x1), int32(y1)}, {int32(x1), int32(base)}, {int32(x0), int32(base)}}
	brush, _, _ := procCreateSolidBrush.Call(color)
	pen, _, _ := procGetStockObject.Call(stockNullPen)
	oldB, _, _ := procSelectObject.Call(hdc, brush)
	oldP, _, _ := procSelectObject.Call(hdc, pen)
	procPolygon.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 4)
	procSelectObject.Call(hdc, oldB)
	procSelectObject.Call(hdc, oldP)
	procDeleteObject.Call(brush)
}

func dot(hdc uintptr, x, y, r int, fill, edge uintptr) {
	brush, _, _ := procCreateSolidBrush.Call(fill)
	pen, _, _ := procCreatePen.Call(0, 1, edge)
	oldB, _, _ := procSelectObject.Call(hdc, brush)
	oldP, _, _ := procSelectObject.Call(hdc, pen)
	procEllipse.Call(hdc, uintptr(x-r), uintptr(y-r), uintptr(x+r+1), uintptr(y+r+1))
	procSelectObject.Call(hdc, oldB)
	procSelectObject.Call(hdc, oldP)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)
}

func fillBox(hdc uintptr, x, y, w, h int, color uintptr) {
	if w <= 0 || h <= 0 {
		return
	}
	brush, _, _ := procCreateSolidBrush.Call(color)
	pen, _, _ := procGetStockObject.Call(stockNullPen)
	oldB, _, _ := procSelectObject.Call(hdc, brush)
	oldP, _, _ := procSelectObject.Call(hdc, pen)
	procRectangle.Call(hdc, uintptr(x), uintptr(y), uintptr(x+w+1), uintptr(y+h+1))
	procSelectObject.Call(hdc, oldB)
	procSelectObject.Call(hdc, oldP)
	procDeleteObject.Call(brush)
}

func rgb(r, g, b int) uintptr { return uintptr(r | g<<8 | b<<16) }

func createFont(height int) uintptr {
	name, _ := windows.UTF16PtrFromString("Segoe UI")
	font, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(name)),
	)
	return font
}

func textOut(hdc uintptr, x, y int, text string) {
	buf, err := windows.UTF16FromString(text)
	if err != nil || len(buf) < 2 {
		return
	}
	procTextOutW.Call(hdc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)-1))
}
