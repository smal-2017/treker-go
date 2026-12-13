package main

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"treker-go/internal/domain"
)

var (
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procGetClipboardData = user32.NewProc("GetClipboardData")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
)

func clipboardText(owner uintptr) string {
	if r, _, _ := procOpenClipboard.Call(owner); r == 0 {
		if r, _, _ = procOpenClipboard.Call(0); r == 0 {
			return ""
		}
	}
	defer procCloseClipboard.Call()
	handle, _, _ := procGetClipboardData.Call(13) // CF_UNICODETEXT
	if handle == 0 {
		return ""
	}
	ptr, _, _ := procGlobalLock.Call(handle)
	if ptr == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(handle)
	// ptr addresses memory owned by the clipboard, not by Go.
	return windows.UTF16PtrToString((*uint16)(unsafe.Pointer(ptr)))
}

// PasteText adds a track from latitude/longitude pairs.
// text comes from the page clipboard; an empty value falls back to Win32.
// Any line that is not a pair rejects the whole paste, as in the original.
func (a *app) PasteText(text string) viewDTO {
	if strings.TrimSpace(text) == "" {
		text = clipboardText(a.hwnd())
	}
	points, err := domain.ParseClipboardCoordinates(text)
	if err != nil || len(points) == 0 {
		detail := "В буфере обмена нет координат."
		if err != nil {
			detail = err.Error()
		}
		messageBox("Вставка координат",
			detail+"\n"+
				"Ожидается пара «широта долгота» на каждой строке, например:\n"+
				"51.8243202 32.7667236\n"+
				"51.8243202, 32.7667236\n"+
				"LAT/LON: 51.8243202, 32.7667236\n\n"+
				domain.ClipboardExamples)
		a.mu.Lock()
		a.status = "В буфере нет координат"
		a.errText = a.status
		a.mu.Unlock()
		return a.view()
	}
	a.mu.Lock()
	names := make([]string, len(a.tracks))
	for i, track := range a.tracks {
		names[i] = track.Name
	}
	id := a.nextID
	if id < 1 {
		id = 1
	}
	name := domain.UniqueClipboardName(names)
	for i := range points {
		points[i].ShowCoords = true
	}
	a.tracks = append(a.tracks, domain.Track{
		ID: id, Name: name, Format: "clipboard", GroupIndex: 0,
		Points: points, Visible: true, Style: domain.DefaultStyle(id),
	})
	a.nextID = id + 1
	a.errText = ""
	if len(points) == 1 {
		a.status = "Добавлен трек «" + name + "»: 1 точка"
	} else {
		a.status = "Добавлен трек «" + name + "»: " + itoa(len(points)) + " точек"
	}
	a.mu.Unlock()
	view := a.view()
	view.Fit = true
	view.Select = id
	return view
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
