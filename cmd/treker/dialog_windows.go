package main

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	comdlg32            = windows.NewLazySystemDLL("comdlg32.dll")
	procGetOpenFileName = comdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileName = comdlg32.NewProc("GetSaveFileNameW")
	user32              = windows.NewLazySystemDLL("user32.dll")
	procMessageBoxW     = user32.NewProc("MessageBoxW")
)

// OPENFILENAMEW. Field order matches the Win32 struct, including alignment on amd64.
type openFileName struct {
	structSize      uint32
	hwndOwner       uintptr
	instance        uintptr
	filter          *uint16
	customFilter    *uint16
	maxCustomFilter uint32
	filterIndex     uint32
	file            *uint16
	maxFile         uint32
	fileTitle       *uint16
	maxFileTitle    uint32
	initialDir      *uint16
	title           *uint16
	flags           uint32
	fileOffset      uint16
	fileExtension   uint16
	defExt          *uint16
	custData        uintptr
	hook            uintptr
	templateName    *uint16
	reserved        uintptr
	reservedFlags   uint32
	flagsEx         uint32
}

const (
	ofnOverwritePrompt = 0x00000002
	ofnHideReadOnly    = 0x00000004
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnExplorer        = 0x00080000
)

// utf16Multi builds a double-NUL-terminated UTF-16 filter list.
func utf16Multi(parts ...string) []uint16 {
	var out []uint16
	for _, part := range parts {
		encoded, err := windows.UTF16FromString(part)
		if err != nil {
			continue
		}
		out = append(out, encoded...)
	}
	out = append(out, 0)
	return out
}

func pickOpen(owner uintptr, title, initialDir string) (string, bool) {
	buf := make([]uint16, 32768)
	filter := utf16Multi("Книги Excel (*.xlsx)", "*.xlsx", "Все файлы (*.*)", "*.*")
	titlePtr, _ := windows.UTF16PtrFromString(title)
	ofn := openFileName{
		hwndOwner: owner,
		filter:    &filter[0],
		file:      &buf[0],
		maxFile:   uint32(len(buf)),
		title:     titlePtr,
		flags:     ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly,
	}
	if initialDir != "" {
		ofn.initialDir, _ = windows.UTF16PtrFromString(initialDir)
	}
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := procGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}

// pickSave returns the chosen path and the 1-based filter index (1 = xlsx, 2 = csv).
func pickSave(owner uintptr, title, initialDir, suggested string) (string, uint32, bool) {
	buf := make([]uint16, 32768)
	if suggested != "" {
		encoded, err := windows.UTF16FromString(suggested)
		if err == nil {
			copy(buf, encoded)
		}
	}
	filter := utf16Multi("Книга Excel (*.xlsx)", "*.xlsx", "CSV (*.csv)", "*.csv")
	titlePtr, _ := windows.UTF16PtrFromString(title)
	defExt, _ := windows.UTF16PtrFromString("xlsx")
	ofn := openFileName{
		hwndOwner:   owner,
		filter:      &filter[0],
		filterIndex: 1,
		file:        &buf[0],
		maxFile:     uint32(len(buf)),
		title:       titlePtr,
		flags:       ofnExplorer | ofnOverwritePrompt | ofnNoChangeDir | ofnPathMustExist,
		defExt:      defExt,
	}
	if initialDir != "" {
		ofn.initialDir, _ = windows.UTF16PtrFromString(initialDir)
	}
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := procGetSaveFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return "", 0, false
	}
	return windows.UTF16ToString(buf), ofn.filterIndex, true
}

// pickSaveShot asks where to write a map image. Filter index: 1 png, 2 jpeg, 3 bmp.
func pickSaveShot(owner uintptr, title, initialDir, suggested string) (string, uint32, bool) {
	buf := make([]uint16, 32768)
	if suggested != "" {
		encoded, err := windows.UTF16FromString(suggested)
		if err == nil {
			copy(buf, encoded)
		}
	}
	filter := utf16Multi(
		"PNG (*.png)", "*.png",
		"JPEG (*.jpg)", "*.jpg",
		"BMP (*.bmp)", "*.bmp",
	)
	titlePtr, _ := windows.UTF16PtrFromString(title)
	defExt, _ := windows.UTF16PtrFromString("png")
	ofn := openFileName{
		hwndOwner:   owner,
		filter:      &filter[0],
		filterIndex: 1,
		file:        &buf[0],
		maxFile:     uint32(len(buf)),
		title:       titlePtr,
		flags:       ofnExplorer | ofnOverwritePrompt | ofnNoChangeDir | ofnPathMustExist,
		defExt:      defExt,
	}
	if initialDir != "" {
		ofn.initialDir, _ = windows.UTF16PtrFromString(initialDir)
	}
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := procGetSaveFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return "", 0, false
	}
	return windows.UTF16ToString(buf), ofn.filterIndex, true
}

func withExt(path, ext string) string {
	if strings.EqualFold(filepath.Ext(path), ext) {
		return path
	}
	return strings.TrimSuffix(path, filepath.Ext(path)) + ext
}

// messageOwner is the application window, so warnings appear in front of it.
var messageOwner func() uintptr

func messageBox(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	b, _ := windows.UTF16PtrFromString(text)
	var owner uintptr
	if messageOwner != nil {
		owner = messageOwner()
	}
	const mbOK = 0x00000000
	const mbIconWarning = 0x00000030
	const mbSetForeground = 0x00010000
	procMessageBoxW.Call(owner, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), mbOK|mbIconWarning|mbSetForeground)
}
