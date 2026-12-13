package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32               = windows.NewLazySystemDLL("shell32.dll")
	procBrowseForFolder   = shell32.NewProc("SHBrowseForFolderW")
	procGetPathFromIDList = shell32.NewProc("SHGetPathFromIDListW")
	ole32                 = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx    = ole32.NewProc("CoInitializeEx")
	procCoTaskMemFree     = ole32.NewProc("CoTaskMemFree")
	procShellExecute      = shell32.NewProc("ShellExecuteW")
)

type browseInfo struct {
	owner       uintptr
	root        uintptr
	displayName *uint16
	title       *uint16
	flags       uint32
	callback    uintptr
	lParam      uintptr
	image       int32
}

func pickFolder(owner uintptr, title string) string {
	// SHBrowseForFolder needs COM. Ignore "already initialized".
	_, _, _ = procCoInitializeEx.Call(0, 2)
	name := make([]uint16, windows.MAX_PATH)
	titlePtr, _ := windows.UTF16PtrFromString(title)
	info := browseInfo{
		owner:       owner,
		displayName: &name[0],
		title:       titlePtr,
		flags:       0x0001 | 0x0040 | 0x0010, // folders only, new dialog, edit box
	}
	pidl, _, _ := procBrowseForFolder.Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(pidl)
	path := make([]uint16, windows.MAX_PATH)
	if r, _, _ := procGetPathFromIDList.Call(pidl, uintptr(unsafe.Pointer(&path[0]))); r == 0 {
		return ""
	}
	return windows.UTF16ToString(path)
}

func openFile(path string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	r, _, callErr := procShellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, 1)
	if r <= 32 {
		if callErr != nil && callErr.Error() != "The operation completed successfully." {
			return callErr
		}
		return windows.Errno(r)
	}
	return nil
}
