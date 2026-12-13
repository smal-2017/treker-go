package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// tileServer serves a local {z}/{x}/{y} tree at /tiles/ on the app's own port.
type tileServer struct {
	mu   sync.RWMutex
	root string
}

func newTileServer() *tileServer { return &tileServer{} }

func (s *tileServer) SetRoot(path string) {
	s.mu.Lock()
	s.root = path
	s.mu.Unlock()
}

func (s *tileServer) Root() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.root
}

var tileSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validTilePath(rel string) bool {
	if rel == "" || strings.ContainsAny(rel, `\:`) {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || !tileSegment.MatchString(part) {
			return false
		}
	}
	return true
}

func (s *tileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(strings.ReplaceAll(r.URL.Path, "\\", "/"), "/tiles/")
	rel = strings.TrimPrefix(rel, "/")
	root := s.Root()
	if root == "" || !validTilePath(rel) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	abs, err := filepath.Abs(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil || !strings.HasPrefix(strings.ToLower(abs), strings.ToLower(rootAbs)+string(os.PathSeparator)) {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > 5<<20 {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, abs)
}

type tileScan struct {
	OK      bool   `json:"ok"`
	Path    string `json:"path"`
	Ext     string `json:"ext"`
	MinZoom int    `json:"minZoom"`
	MaxZoom int    `json:"maxZoom"`
	Count   int    `json:"count"`
	Exact   bool   `json:"exact"`
	Message string `json:"message"`
}

var tileExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true}

func zoomLevels(root string) []int {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var levels []int
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		n, err := strconv.Atoi(entry.Name())
		if err != nil || n < 0 || n > 22 {
			continue
		}
		levels = append(levels, n)
	}
	for i := 1; i < len(levels); i++ {
		for j := i; j > 0 && levels[j] < levels[j-1]; j-- {
			levels[j], levels[j-1] = levels[j-1], levels[j]
		}
	}
	return levels
}

// ScanTiles inspects a tile folder. The walk of one zoom stops after 200 ms
// so a huge cache cannot freeze the window.
func ScanTiles(folder string) tileScan {
	root := folder
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return tileScan{Message: "Папка не найдена."}
	}
	zooms := zoomLevels(root)
	if len(zooms) == 0 {
		for _, name := range []string{"tiles", "tile", "Tiles"} {
			nested := filepath.Join(root, name)
			if levels := zoomLevels(nested); len(levels) > 0 {
				root = nested
				zooms = levels
				break
			}
		}
	}
	if len(zooms) == 0 {
		return tileScan{Message: "Тайлы не найдены: в папке нет подкаталогов с номерами масштабов."}
	}
	ext, count, exact := sampleZoom(filepath.Join(root, strconv.Itoa(zooms[len(zooms)-1])))
	if ext == "" && len(zooms) > 1 {
		ext, count, exact = sampleZoom(filepath.Join(root, strconv.Itoa(zooms[0])))
	}
	if ext == "" {
		return tileScan{Message: "В папках масштабов нет файлов png/jpg."}
	}
	countText := strconv.Itoa(count)
	if !exact {
		countText = "более " + countText
	}
	return tileScan{
		OK: true, Path: root, Ext: ext,
		MinZoom: zooms[0], MaxZoom: zooms[len(zooms)-1],
		Count: count, Exact: exact,
		Message: fmt.Sprintf("масштабы %d–%d, формат %s, тайлов на масштабе %d: %s",
			zooms[0], zooms[len(zooms)-1], ext, zooms[len(zooms)-1], countText),
	}
}

func sampleZoom(dir string) (string, int, bool) {
	columns, err := os.ReadDir(dir)
	if err != nil {
		return "", 0, false
	}
	deadline := time.Now().Add(200 * time.Millisecond)
	ext := ""
	total := 0
	exact := true
	for _, column := range columns {
		if !column.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(dir, column.Name()))
		if err != nil {
			continue
		}
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			suffix := strings.ToLower(filepath.Ext(file.Name()))
			if !tileExts[suffix] {
				continue
			}
			if ext == "" {
				ext = suffix
			}
			total++
			if total >= 4000 || time.Now().After(deadline) {
				return ext, total, false
			}
		}
	}
	if ext == "" {
		return "", 0, false
	}
	return ext, total, exact
}

type offlineDTO struct {
	OK      bool   `json:"ok"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	MinZoom int    `json:"minZoom"`
	MaxZoom int    `json:"maxZoom"`
	Status  string `json:"status"`
	Error   string `json:"error"`
}

// PickTileFolder opens a folder dialog. An empty string means the user cancelled.
func (a *app) PickTileFolder() string {
	return pickFolder(a.hwnd(), "Папка с тайлами")
}

// ScanTileFolder reports zooms and the image extension of a tile tree.
func (a *app) ScanTileFolder(path string) tileScan {
	return ScanTiles(path)
}

// ApplyOffline starts serving the folder and returns the Leaflet URL template.
// scheme is "zxy" (disk {z}/{x}/{y}) or "zyx" (disk {z}/{y}/{x}).
func (a *app) ApplyOffline(path, scheme string) offlineDTO {
	scan := ScanTiles(path)
	if !scan.OK {
		return offlineDTO{Error: scan.Message, Status: scan.Message}
	}
	if a.tiles == nil {
		return offlineDTO{Error: "Сервер тайлов не запущен", Status: "Сервер тайлов не запущен"}
	}
	a.tiles.SetRoot(scan.Path)
	pattern := "{z}/{x}/{y}"
	if scheme == "zyx" {
		pattern = "{z}/{y}/{x}"
	}
	name := fmt.Sprintf("Автономная (%d–%d)", scan.MinZoom, scan.MaxZoom)
	a.mu.Lock()
	a.status = "Автономная карта: " + scan.Message
	a.errText = ""
	a.mu.Unlock()
	return offlineDTO{
		OK: true, Name: name,
		URL:     "/tiles/" + pattern + scan.Ext,
		MinZoom: scan.MinZoom, MaxZoom: scan.MaxZoom,
		Status: a.view().Status,
	}
}

// DisableOffline stops the local tile layer.
func (a *app) DisableOffline() offlineDTO {
	if a.tiles != nil {
		a.tiles.SetRoot("")
	}
	a.mu.Lock()
	a.status = "Автономная карта отключена"
	a.errText = ""
	a.mu.Unlock()
	return offlineDTO{Status: "Автономная карта отключена"}
}
