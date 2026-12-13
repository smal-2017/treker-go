package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type reliefSettings struct {
	DemDir        string `json:"demDir"`
	OnlineRelief  string `json:"onlineRelief"`
	Basemap       string `json:"basemap"`
	OfflineDir    string `json:"offlineDir"`
	OfflineScheme string `json:"offlineScheme"`
}

func reliefSettingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "treker", "relief.json")
}

func loadReliefSettings() reliefSettings {
	path := reliefSettingsPath()
	if path == "" {
		return reliefSettings{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return reliefSettings{}
	}
	var cfg reliefSettings
	if json.Unmarshal(data, &cfg) != nil {
		return reliefSettings{}
	}
	return cfg
}

func saveReliefSettings(cfg reliefSettings) {
	path := reliefSettingsPath()
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}

func (a *app) persistLocked() {
	saveReliefSettings(reliefSettings{
		DemDir: a.demDir, OnlineRelief: a.onlineRelief,
		Basemap: a.basemap, OfflineDir: a.offlineDir, OfflineScheme: a.offlineScheme,
	})
}

func (a *app) restoreRelief() {
	cfg := loadReliefSettings()
	a.onlineRelief = cfg.OnlineRelief
	a.basemap = cfg.Basemap
	a.offlineDir = cfg.OfflineDir
	a.offlineScheme = cfg.OfflineScheme
	if a.offlineScheme == "" {
		a.offlineScheme = "zxy"
	}
	if cfg.OfflineDir != "" {
		spec := a.ApplyOffline(cfg.OfflineDir, a.offlineScheme)
		if spec.OK {
			a.mu.Lock()
			a.offlineURL = spec.URL
			a.offlineName = spec.Name
			a.offlineMax = spec.MaxZoom
			a.mu.Unlock()
		}
	}
	dir := cfg.DemDir
	if dir == "" {
		if info, err := os.Stat(`D:\PROEKT\TERRAINCopernicus`); err == nil && info.IsDir() {
			dir = `D:\PROEKT\TERRAINCopernicus`
		}
	}
	if dir == "" {
		return
	}
	count, err := a.dem.setDir(dir)
	if err != nil || count == 0 {
		return
	}
	a.demDir = dir
}

type settingsDTO struct {
	Basemap       string `json:"basemap"`
	OfflinePath   string `json:"offlinePath"`
	OfflineScheme string `json:"offlineScheme"`
	OnlineRelief  string `json:"onlineRelief"`
	DemPath       string `json:"demPath"`
}

// ApplySettings stores the four map choices. Elevation folders are used only
// when a profile is built; they never replace the map shown in the window.
func (a *app) ApplySettings(raw string) viewDTO {
	var in settingsDTO
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.errText = "Не удалось прочитать настройки"
		a.status = a.errText
		return a.snapshotLocked()
	}
	if in.OfflineScheme == "" {
		in.OfflineScheme = "zxy"
	}
	if in.OnlineRelief != "" && in.OnlineRelief != "opentopo" && in.OnlineRelief != "esri" {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.errText = "Неизвестный онлайн-рельеф"
		a.status = a.errText
		return a.snapshotLocked()
	}

	if in.OfflinePath != "" {
		spec := a.ApplyOffline(in.OfflinePath, in.OfflineScheme)
		if !spec.OK {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.errText = spec.Error
			a.status = spec.Error
			return a.snapshotLocked()
		}
		a.mu.Lock()
		a.offlineURL = spec.URL
		a.offlineName = spec.Name
		a.offlineMax = spec.MaxZoom
		a.mu.Unlock()
	} else {
		a.DisableOffline()
		a.mu.Lock()
		a.offlineURL = ""
		a.offlineName = ""
		a.offlineMax = 0
		a.mu.Unlock()
	}

	if in.DemPath != "" {
		count, err := a.dem.setDir(in.DemPath)
		if err != nil || count == 0 {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.errText = "В папке нет тайлов рельефа (.DAT или Copernicus .tif)"
			a.status = a.errText
			return a.snapshotLocked()
		}
		a.mu.Lock()
		a.demDir = in.DemPath
		a.mu.Unlock()
	} else if a.dem != nil {
		a.dem.clear()
		a.mu.Lock()
		a.demDir = ""
		a.mu.Unlock()
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.basemap = in.Basemap
	a.offlineDir = in.OfflinePath
	a.offlineScheme = in.OfflineScheme
	a.onlineRelief = in.OnlineRelief
	a.errText = ""
	a.status = a.settingsStatusLocked()
	a.persistLocked()
	return a.snapshotLocked()
}

func (a *app) settingsStatusLocked() string {
	relief := "онлайн-рельеф не выбран"
	switch {
	case a.demDir != "":
		relief = "автономный рельеф"
	case a.onlineRelief == "opentopo":
		relief = "онлайн-рельеф OpenTopoMap"
	case a.onlineRelief == "esri":
		relief = "онлайн-рельеф Esri"
	}
	return "Настройки применены · " + relief
}

func (a *app) OpenSavedRelief(path string) savedReliefDTO {
	count, err := a.dem.setDir(path)
	if err != nil || count == 0 {
		msg := "В папке нет тайлов высот (.DAT или Copernicus .tif)"
		return savedReliefDTO{Error: msg, Status: msg}
	}
	a.mu.Lock()
	a.demDir = path
	a.errText = ""
	a.status = "Рельеф: " + path + " (" + itoa(count) + " тайлов)"
	status := a.status
	a.persistLocked()
	a.mu.Unlock()
	return savedReliefDTO{OK: true, Kind: "dem", Status: status, DemDir: path}
}

type savedReliefDTO struct {
	OK      bool   `json:"ok"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	MinZoom int    `json:"minZoom"`
	MaxZoom int    `json:"maxZoom"`
	Status  string `json:"status"`
	Error   string `json:"error"`
	DemDir  string `json:"demDir"`
}

// reliefClient bounds every elevation request. The public OpenTopoData
// service answers slowly and rate-limits; a hung request must not freeze the
// window, so one batch is allowed only a few seconds.
var reliefClient = &http.Client{Timeout: 8 * time.Second}

// onlineReliefURL is the service root. Tests point it at a local server.
var onlineReliefURL = "https://api.opentopodata.org"

// onlineProfileBudget is the longest a whole profile may wait on the network.
const onlineProfileBudget = 25 * time.Second

func buildOnlineProfile(name string, points []domainPoint, source string) (profileDTO, error) {
	deadline := time.Now().Add(onlineProfileBudget)
	dto := buildProfile(name, points, func(lats, lons []float64) ([]float64, []bool) {
		return sampleOnline(source, lats, lons, deadline)
	})
	if !dto.OK && dto.Error == "На линии трека нет тайлов рельефа" {
		dto.Error = "Онлайн-рельеф не ответил. Проверьте интернет или укажите папку высот."
	}
	if source == "esri" {
		dto.Source = "Esri World Elevation"
	} else {
		dto.Source = "OpenTopoData / SRTM"
	}
	return dto, nil
}

func sampleOnline(source string, lats, lons []float64, deadline time.Time) ([]float64, []bool) {
	out := make([]float64, len(lats))
	ok := make([]bool, len(lats))
	// OpenTopoData accepts at most 100 locations and asks for one request a
	// second. Smaller batches fail faster when the service is slow.
	const batch = 40
	for start := 0; start < len(lats); start += batch {
		if time.Now().After(deadline) {
			break
		}
		end := start + batch
		if end > len(lats) {
			end = len(lats)
		}
		values, hits := sampleOnlineBatch(source, lats[start:end], lons[start:end])
		copy(out[start:], values)
		copy(ok[start:], hits)
		if !anyTrue(hits) {
			// The service is down or rejecting us; more batches will not help.
			break
		}
		if end < len(lats) {
			wait := time.Until(deadline)
			if wait <= 0 {
				break
			}
			if wait > time.Second {
				wait = time.Second
			}
			time.Sleep(wait)
		}
	}
	return out, ok
}

func anyTrue(flags []bool) bool {
	for _, flag := range flags {
		if flag {
			return true
		}
	}
	return false
}

func sampleOnlineBatch(source string, lats, lons []float64) ([]float64, []bool) {
	out := make([]float64, len(lats))
	ok := make([]bool, len(lats))
	if len(lats) == 0 {
		return out, ok
	}
	var points strings.Builder
	for i := range lats {
		if i >= len(lons) {
			break
		}
		if i > 0 {
			points.WriteByte('|')
		}
		fmt.Fprintf(&points, "%.6f,%.6f", lats[i], lons[i])
	}
	dataset := "srtm30m"
	if source == "esri" {
		dataset = "mapzen"
	}
	req, err := http.NewRequest(http.MethodGet, onlineReliefURL+"/v1/"+dataset, nil)
	if err != nil {
		return out, ok
	}
	query := req.URL.Query()
	query.Set("locations", points.String())
	req.URL.RawQuery = query.Encode()
	req.Header.Set("User-Agent", "treker/1.0")
	resp, err := reliefClient.Do(req)
	if err != nil {
		return out, ok
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != 200 {
		return out, ok
	}
	var parsed struct {
		Results []struct {
			Elevation *float64 `json:"elevation"`
		} `json:"results"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return out, ok
	}
	for i, item := range parsed.Results {
		if i >= len(out) || item.Elevation == nil || math.IsNaN(*item.Elevation) {
			continue
		}
		out[i] = *item.Elevation
		ok[i] = true
	}
	return out, ok
}
