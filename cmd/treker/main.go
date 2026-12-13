// Команда treker — окно Windows для треков из XLSX.
// Книги в командной строке открываются сразу:
//
//	treker.exe "2.coordinates.xlsx" "3.coordinates.xlsx"
//
// Страница карты встроена в программу и отдаётся с локального порта.
// Методы окна связаны с JavaScript: страница не хранит свою копию точек.
package main

import (
	"embed"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jchv/go-webview2"
)

//go:embed web
var webRoot embed.FS

// main поднимает локальный сервер страницы и тайлов, создаёт окно WebView2
// и связывает кнопки страницы с методами сеанса.
func main() {
	enableDPI()
	application := newApp()
	first := true
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if strings.EqualFold(filepath.Ext(arg), ".xlsx") {
			application.importFile(arg, first)
			first = false
		}
	}

	sub, err := fs.Sub(webRoot, "web")
	if err != nil {
		messageBox("treker", "Не удалось открыть интерфейс: "+err.Error())
		return
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		messageBox("treker", "Не удалось занять локальный порт: "+err.Error())
		return
	}
	tiles := newTileServer()
	application.tiles = tiles
	mux := http.NewServeMux()
	mux.Handle("/tiles/", tiles)
	mux.Handle("/", http.FileServer(http.FS(sub)))
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	cache, _ := os.UserCacheDir()
	cache = filepath.Join(cache, "treker", "webview")
	_ = os.MkdirAll(cache, 0o755)

	window := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  cache,
		WindowOptions: webview2.WindowOptions{
			Title:  "treker",
			Width:  1280,
			Height: 860,
			Center: true,
		},
	})
	if window == nil {
		messageBox("treker", "Не удалось создать окно WebView2. Установите среду выполнения Microsoft Edge WebView2.")
		return
	}
	defer window.Destroy()

	application.owner = func() uintptr { return uintptr(window.Window()) }
	application.ui = window.Dispatch
	setWindowIcon(uintptr(window.Window()))
	messageOwner = application.owner
	window.SetSize(960, 640, webview2.HintMin)
	bindings := []struct {
		name string
		fn   any
	}{
		{"state", application.State},
		{"openXLSX", application.Open},
		{"setVisible", application.SetVisible},
		{"deleteTrack", application.Delete},
		{"deleteTracks", application.DeleteTracks},
		{"mergeTracks", application.MergeTracks},
		{"reorderTracks", application.ReorderTracks},
		{"clearTracks", application.Clear},
		{"saveTrack", application.Save},
		{"deletePoint", application.DeletePoint},
		{"deletePointsInBoxes", application.DeletePointsInBoxes},
		{"extractPointsInBoxes", application.ExtractPointsInBoxes},
		{"togglePointCoords", application.TogglePointCoords},
		{"updateOffset", application.UpdateOffset},
		{"toggleComments", application.ToggleComments},
		{"setStyle", application.SetStyle},
		{"saveScreenshot", application.SaveScreenshot},
		{"pasteText", application.PasteText},
		{"pickTileFolder", application.PickTileFolder},
		{"scanTileFolder", application.ScanTileFolder},
		{"applyOffline", application.ApplyOffline},
		{"disableOffline", application.DisableOffline},
		{"openHelp", application.OpenHelp},
		{"pickDemFolder", application.PickDemFolder},
		{"setDemFolder", application.SetDemFolder},
		{"trackProfile", application.TrackProfile},
		{"showTrackProfile", application.ShowTrackProfile},
		{"openSavedRelief", application.OpenSavedRelief},
		{"applySettings", application.ApplySettings},
	}
	for _, binding := range bindings {
		if err := window.Bind(binding.name, binding.fn); err != nil {
			messageBox("treker", "Не удалось связать "+binding.name+": "+err.Error())
			return
		}
	}
	window.Navigate("http://" + listener.Addr().String() + "/")
	window.Run()
}
