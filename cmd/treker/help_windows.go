package main

import (
	"os"
	"path/filepath"
)

// OpenHelp writes the bundled help page to disk and opens it in the browser.
func (a *app) OpenHelp() string {
	data, err := webRoot.ReadFile("web/help_ru.html")
	if err != nil {
		messageBox("Справка", "Файл справки help_ru.html не найден.")
		return "Файл справки не найден"
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, "treker")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		messageBox("Справка", "Не удалось подготовить справку: "+err.Error())
		return err.Error()
	}
	path := filepath.Join(dir, "help_ru.html")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		messageBox("Справка", "Не удалось записать справку: "+err.Error())
		return err.Error()
	}
	if err := openFile(path); err != nil {
		messageBox("Справка", "Не удалось открыть справку: "+err.Error())
		return err.Error()
	}
	a.mu.Lock()
	a.status = "Справка открыта в браузере"
	a.errText = ""
	a.mu.Unlock()
	return ""
}
