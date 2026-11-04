package main

import (
	"path/filepath"
	"sync"
)

// ---------------------------------------------------------------------------
// View types — all fields carry json tags for mygo generate.
// ---------------------------------------------------------------------------

// TargetView is the frontend-facing snapshot of a single target.
type TargetView struct {
	ID     string            `json:"id"`
	Labels map[string]string `json:"labels"`
}

// SuiteView is the frontend-facing snapshot of a single suite.
type SuiteView struct {
	Name      string `json:"name"`
	CaseCount int    `json:"caseCount"`
}

// WorkspaceView is the frontend-facing snapshot returned by API.Open.
type WorkspaceView struct {
	Name     string       `json:"name"`
	Dir      string       `json:"dir"`
	Targets  []TargetView `json:"targets"`
	Suites   []SuiteView  `json:"suites"`
	Warnings []string     `json:"warnings"`
}

// API is the binding surface exposed to the frontend via mygo.Bind.
type API struct {
	mu     sync.Mutex
	ws     *Workspace
	recent []string
}

// Open loads a workspace directory and returns a view for the frontend.
func (a *API) Open(dir string) WorkspaceView {
	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		return WorkspaceView{
			Name:     filepath.Base(dir),
			Dir:      dir,
			Warnings: []string{err.Error()},
		}
	}

	a.mu.Lock()
	a.ws = ws
	a.addRecent(dir)
	a.mu.Unlock()

	return buildView(ws, warnings)
}

// Recent returns the list of recently opened workspace directories.
func (a *API) Recent() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.recent))
	copy(out, a.recent)
	return out
}

// addRecent adds dir to the front of the recent list, deduplicating.
// Caller must hold a.mu.
func (a *API) addRecent(dir string) {
	filtered := make([]string, 0, len(a.recent)+1)
	filtered = append(filtered, dir)
	for _, d := range a.recent {
		if d != dir {
			filtered = append(filtered, d)
		}
	}
	const maxRecent = 10
	if len(filtered) > maxRecent {
		filtered = filtered[:maxRecent]
	}
	a.recent = filtered
}

func buildView(ws *Workspace, warnings []string) WorkspaceView {
	targets := make([]TargetView, len(ws.Cfg.Targets))
	for i, t := range ws.Cfg.Targets {
		targets[i] = TargetView{ID: t.ID, Labels: t.Labels}
	}

	suites := make([]SuiteView, len(ws.Suites))
	for i, s := range ws.Suites {
		suites[i] = SuiteView{Name: s.Name, CaseCount: len(s.Cases)}
	}

	if warnings == nil {
		warnings = []string{}
	}

	return WorkspaceView{
		Name:     filepath.Base(ws.Dir),
		Dir:      ws.Dir,
		Targets:  targets,
		Suites:   suites,
		Warnings: warnings,
	}
}
