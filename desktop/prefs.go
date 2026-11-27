package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// uiPrefs is what the app remembers of how the user arranged the window,
// beyond what mygo's StateKey keeps (position and size). It lives next to
// mygo's window-state.json, in the data directory (useDataDir).
type uiPrefs struct {
	SidebarWidth float32 `json:"sidebarWidth"`
}

const prefsFile = "ui-prefs.json"

// prefsPath is where uiPrefs is kept, or "" when the platform has no user
// data directory — the app then simply forgets between launches.
func prefsPath() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, prefsFile)
}

// loadPrefs reads path. A missing or unreadable file is the defaults: a
// preference is never a reason to keep the app from opening.
func loadPrefs(path string) uiPrefs {
	if path == "" {
		return uiPrefs{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return uiPrefs{}
	}
	var p uiPrefs
	if json.Unmarshal(data, &p) != nil {
		return uiPrefs{}
	}
	return p
}

// savePrefs writes p to path, creating its directory.
func savePrefs(path string, p uiPrefs) error {
	if path == "" {
		return errors.New("no user data directory")
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// prefs is what the app's current state says to remember.
func (a *app) prefs() uiPrefs {
	return uiPrefs{SidebarWidth: a.sidebarW()}
}

// applyPrefs takes what was remembered.
func (a *app) applyPrefs(p uiPrefs) {
	a.sidebarWidth = clampSidebar(p.SidebarWidth)
}

// useDataDir makes the desktop framework keep what it writes — window
// state, recent documents, the chosen language, web view sessions, logs —
// in dir, the data directory (spec §7.12): every file Buoy writes that is
// not part of its installation goes there, nothing in
// ~/Library/Application Support, Caches or Logs. Call it before the first
// window opens.
func useDataDir(dir string) {
	if dir == "" {
		return
	}
	// 换过的路径 mygo 不替人建：头一次启动时数据目录可能还不存在，窗口状态
	// 就写不进去。
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("建数据目录 %s 失败: %v", dir, err)
	}
	mygo.App.SetPath(mygo.PathUserData, dir)
	mygo.App.SetPath(mygo.PathCache, filepath.Join(dir, "cache"))
	mygo.App.SetPath(mygo.PathLogs, filepath.Join(dir, "logs"))
}
