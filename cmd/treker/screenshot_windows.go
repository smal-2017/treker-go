package main

import (
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	gdi32                      = windows.NewLazySystemDLL("gdi32.dll")
	procGetDC                  = user32.NewProc("GetDC")
	procReleaseDC              = user32.NewProc("ReleaseDC")
	procClientToScreen         = user32.NewProc("ClientToScreen")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	procGetWindowRect          = user32.NewProc("GetWindowRect")
	procPrintWindow            = user32.NewProc("PrintWindow")
	procSetProcessDpiAwareness = user32.NewProc("SetProcessDpiAwarenessContext")
)

const srcCopy = 0x00CC0020

type winPoint struct{ X, Y int32 }

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// enableDPI makes window and capture coordinates match the screen.
// Must run before the window is created.
func enableDPI() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
	_, _, _ = procSetProcessDpiAwareness.Call(^uintptr(3))
}

func clientOrigin(hwnd uintptr) (int, int) {
	pt := winPoint{}
	_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	return int(pt.X), int(pt.Y)
}

type winRect struct{ Left, Top, Right, Bottom int32 }

// dib is a 32-bit top-down bitmap whose pixels can be read directly.
type dib struct {
	hdc  uintptr
	mem  uintptr
	bmp  uintptr
	old  uintptr
	bits uintptr
	w, h int
}

func newDIB(w, h int) (*dib, error) {
	if w < 2 || h < 2 || w > 8000 || h > 8000 {
		return nil, errors.New("некорректный размер снимка")
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return nil, errors.New("не удалось получить контекст экрана")
	}
	hdr := bitmapInfoHeader{
		Size: 40, Width: int32(w), Height: -int32(h),
		Planes: 1, BitCount: 32,
	}
	var bits uintptr
	bmp, _, _ := procCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&hdr)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == 0 {
		procReleaseDC.Call(0, hdc)
		return nil, errors.New("не удалось создать растр")
	}
	mem, _, _ := procCreateCompatibleDC.Call(hdc)
	if mem == 0 {
		procDeleteObject.Call(bmp)
		procReleaseDC.Call(0, hdc)
		return nil, errors.New("не удалось создать контекст снимка")
	}
	old, _, _ := procSelectObject.Call(mem, bmp)
	return &dib{hdc: hdc, mem: mem, bmp: bmp, old: old, bits: bits, w: w, h: h}, nil
}

func (d *dib) close() {
	if d.old != 0 {
		procSelectObject.Call(d.mem, d.old)
	}
	procDeleteDC.Call(d.mem)
	procDeleteObject.Call(d.bmp)
	procReleaseDC.Call(0, d.hdc)
}

func (d *dib) image() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, d.w, d.h))
	// d.bits addresses the DIB section GDI allocated, not Go memory. It is
	// copied straight into img, which the garbage collector does own.
	src := unsafe.Slice((*byte)(unsafe.Pointer(d.bits)), d.w*d.h*4)
	for i := 0; i < len(src); i += 4 {
		img.Pix[i] = src[i+2]
		img.Pix[i+1] = src[i+1]
		img.Pix[i+2] = src[i]
		img.Pix[i+3] = 255
	}
	return img
}

func mostlyBlank(img *image.RGBA) bool {
	if img == nil || len(img.Pix) < 16 {
		return true
	}
	var sum int
	step := len(img.Pix) / 4 / 400
	if step < 1 {
		step = 1
	}
	n := 0
	for i := 0; i+2 < len(img.Pix); i += 4 * step {
		sum += int(img.Pix[i]) + int(img.Pix[i+1]) + int(img.Pix[i+2])
		n++
	}
	return n == 0 || sum/n < 12
}

func blitScreen(x, y, w, h int) (*image.RGBA, error) {
	d, err := newDIB(w, h)
	if err != nil {
		return nil, err
	}
	defer d.close()
	if r, _, _ := procBitBlt.Call(d.mem, 0, 0, uintptr(w), uintptr(h), d.hdc, uintptr(x), uintptr(y), srcCopy); r == 0 {
		return nil, errors.New("не удалось скопировать изображение карты")
	}
	return d.image(), nil
}

// printWindowCrop asks the window to paint itself, including the WebView2
// surface that a plain screen copy sometimes leaves black.
func printWindowCrop(hwnd uintptr, screenX, screenY, w, h int) (*image.RGBA, error) {
	var bounds winRect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); r == 0 {
		return nil, errors.New("окно недоступно")
	}
	ww := int(bounds.Right - bounds.Left)
	wh := int(bounds.Bottom - bounds.Top)
	full, err := newDIB(ww, wh)
	if err != nil {
		return nil, err
	}
	defer full.close()
	if r, _, _ := procPrintWindow.Call(hwnd, full.mem, 2); r == 0 {
		return nil, errors.New("окно не отдало изображение")
	}
	shot := full.image()
	left := screenX - int(bounds.Left)
	top := screenY - int(bounds.Top)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := top + y
		if sy < 0 || sy >= wh {
			continue
		}
		for x := 0; x < w; x++ {
			sx := left + x
			if sx < 0 || sx >= ww {
				continue
			}
			out.SetRGBA(x, y, shot.RGBAAt(sx, sy))
		}
	}
	return out, nil
}

func captureScreen(hwnd uintptr, x, y, w, h int) (*image.RGBA, error) {
	img, err := blitScreen(x, y, w, h)
	if err != nil {
		if hwnd == 0 {
			return nil, err
		}
		return printWindowCrop(hwnd, x, y, w, h)
	}
	if hwnd != 0 && mostlyBlank(img) {
		if alt, err2 := printWindowCrop(hwnd, x, y, w, h); err2 == nil && !mostlyBlank(alt) {
			return alt, nil
		}
	}
	return img, nil
}

func writeImage(path string, img image.Image) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return jpeg.Encode(file, img, &jpeg.Options{Quality: 90})
	case ".bmp":
		return writeBMP(file, img)
	default:
		return png.Encode(file, img)
	}
}

// SaveScreenshot captures the map rectangle (device pixels, relative to the
// window client area) and asks where to store it. The suggested name is the
// next map_NNN in that folder.
func (a *app) SaveScreenshot(left, top, width, height float64) viewDTO {
	w := int(width + 0.5)
	h := int(height + 0.5)
	if w < 2 || h < 2 {
		a.mu.Lock()
		a.errText = "Не удалось определить область карты"
		a.status = a.errText
		a.mu.Unlock()
		return a.view()
	}
	dir := a.shotDir()
	path, filter, ok := pickSaveShot(a.hwnd(), "Сохранить скриншот карты", dir, nextIndexedName(dir))
	if !ok {
		return a.view()
	}
	switch filter {
	case 2:
		path = withExt(path, ".jpg")
	case 3:
		path = withExt(path, ".bmp")
	default:
		path = withExt(path, ".png")
	}
	ox, oy := clientOrigin(a.hwnd())
	// CSS pixels of the map only. Multiplying by devicePixelRatio would capture
	// the toolbar and the track list on a scaled display.
	img, err := captureScreen(a.hwnd(), ox+int(left+0.5), oy+int(top+0.5), w, h)
	if err != nil {
		a.mu.Lock()
		a.errText = err.Error()
		a.status = "Скриншот не сохранён: " + err.Error()
		a.mu.Unlock()
		return a.view()
	}
	if err := writeImage(path, img); err != nil {
		a.mu.Lock()
		a.errText = err.Error()
		a.status = "Не удалось записать скриншот: " + err.Error()
		a.mu.Unlock()
		return a.view()
	}
	a.mu.Lock()
	a.lastShotDir = filepath.Dir(path)
	a.errText = ""
	a.status = "Скриншот сохранён: " + path
	a.mu.Unlock()
	return a.view()
}

func (a *app) shotDir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastShotDir != "" {
		return a.lastShotDir
	}
	if a.lastDir != "" {
		return a.lastDir
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return dir
}
