package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"

	"github.com/morn/buoy/core/fsutil"
)

// uiPrefs is how the user arranged the app: the sidebar width, how the
// endpoint list is grouped (EndpointGroupBy is a tag, "" the workspace's;
// EndpointsFlat is 不分组) and, kept for mygo by StateKey, each window's
// position and size.
type uiPrefs struct {
	SidebarWidth    float32                     `json:"sidebarWidth,omitempty"`
	EndpointGroupBy string                      `json:"endpointGroupBy,omitempty"`
	EndpointsFlat   bool                        `json:"endpointsFlat,omitempty"`
	Windows         map[string]mygo.WindowState `json:"windows,omitempty"`
}

// prefsFile is where uiPrefs is kept, in the data directory.
const prefsFile = "ui.json"

// prefsStore keeps uiPrefs in one file. It is also mygo's WindowStateStore
// (App.SetWindowStateStore), so window states land in the same file instead
// of a window-state.json of mygo's own; every write is the whole of what it
// holds, so neither side drops the other's part.
type prefsStore struct {
	path string
	mu   sync.Mutex
	p    uiPrefs
}

// openPrefs reads path. A missing or unreadable file is the defaults: a
// preference is never a reason to keep the app from opening.
func openPrefs(path string) *prefsStore {
	s := &prefsStore{path: path}
	if data, err := os.ReadFile(path); err == nil {
		var p uiPrefs
		if json.Unmarshal(data, &p) == nil {
			s.p = p
		}
	}
	return s
}

// prefs is what was remembered.
func (s *prefsStore) prefs() uiPrefs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p
}

// save remembers p, all but its windows, and writes the file: 窗口位置由
// mygo 经 SaveWindowStates 交来，这里不碰。
func (s *prefsStore) save(p uiPrefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.Windows = s.p.Windows
	s.p = p
	return s.write()
}

// LoadWindowStates is for mygo: the window states read at launch.
func (s *prefsStore) LoadWindowStates() (map[string]mygo.WindowState, error) {
	return s.prefs().Windows, nil
}

// SaveWindowStates is for mygo: it remembers states and writes the file.
func (s *prefsStore) SaveWindowStates(states map[string]mygo.WindowState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.p.Windows = states
	return s.write()
}

// write writes s.p to s.path, creating its directory; s.mu is held.
func (s *prefsStore) write() error {
	if s.path == "" {
		return errors.New("no data directory")
	}
	data, err := json.MarshalIndent(s.p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteAtomic(s.path, data, 0o644)
}

// applyPrefs takes what was remembered.
func (a *app) applyPrefs(p uiPrefs) {
	a.sidebarWidth = clampSidebar(p.SidebarWidth)
	a.catalog.groupKey, a.catalog.flat = p.EndpointGroupBy, p.EndpointsFlat
}

// currentPrefs is what to remember: applyPrefs the other way round.
func (a *app) currentPrefs() uiPrefs {
	return uiPrefs{SidebarWidth: a.sidebarW(), EndpointGroupBy: a.catalog.groupKey, EndpointsFlat: a.catalog.flat}
}
