package main

import (
	"golang.org/x/sys/windows"
)

var procSendMessageW = user32.NewProc("SendMessageW")

// setWindowIcon replaces the default window icon with the bundled logo.
func setWindowIcon(hwnd uintptr) {
	var hinstance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &hinstance); err != nil {
		return
	}
	const imageIcon = 1
	const lrDefaultSize = 0x0040
	const lrShared = 0x8000
	icon, _, _ := procLoadImage.Call(uintptr(hinstance), uintptr(1), imageIcon, 0, 0, lrDefaultSize|lrShared)
	if icon == 0 {
		return
	}
	const wmSetIcon = 0x0080
	procSendMessageW.Call(hwnd, wmSetIcon, 0, icon) // small
	procSendMessageW.Call(hwnd, wmSetIcon, 1, icon) // big
}

var procLoadImage = user32.NewProc("LoadImageW")
