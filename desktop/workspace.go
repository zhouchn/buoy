package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgSuiteLoadFailed(path string) string {
	return fmt.Sprintf("加载用例文件 %s 失败", path)
}

func msgTargetsLoadFailed(path string) string {
	return fmt.Sprintf("加载目标配置 %s 失败", path)
}

func msgSuitesDirReadFailed() string {
	return "读取 suites 目录失败"
}

// Workspace is a directory containing targets.yaml, suites/*.yaml and
// optionally paramsets.yaml.
type Workspace struct {
	Dir       string
	Cfg       *config.Config
	Suites    []*suite.Suite
	ParamSets []paramset.Set
}

// HasCase returns true if any loaded suite contains a case with the given ID.
func (w *Workspace) HasCase(id string) bool {
	_, ok := w.FindCase(id)
	return ok
}

// FindCase looks up a case by ID across all loaded suites.
func (w *Workspace) FindCase(id string) (suite.Case, bool) {
	for _, s := range w.Suites {
		if c, ok := s.Case(id); ok {
			return c, true
		}
	}
	return suite.Case{}, false
}

// OpenWorkspace loads a workspace directory. The second return value contains
// per-file warnings for suite files that failed to load; those files are
// skipped rather than failing the entire load. An empty directory or a
// directory without targets.yaml is a legal (empty) workspace.
func OpenWorkspace(dir string) (*Workspace, []string, error) {
	cfg, err := loadTargets(dir)
	if err != nil {
		return nil, nil, err
	}

	suites, warnings := loadSuites(dir)

	paramSets, psWarnings, _ := paramset.Load(dir)
	warnings = append(warnings, psWarnings...)

	return &Workspace{Dir: dir, Cfg: cfg, Suites: suites, ParamSets: paramSets}, warnings, nil
}

// loadTargets loads targets.yaml from dir. If the file does not exist, an
// empty config is returned (not an error).
func loadTargets(dir string) (*config.Config, error) {
	path := filepath.Join(dir, "targets.yaml")
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return &config.Config{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", msgTargetsLoadFailed(path), err)
	}
	return config.Load(path)
}

// loadSuites loads all *.yaml files from dir/suites/. Files that fail to
// parse are reported as warnings; successfully loaded suites are returned.
func loadSuites(dir string) ([]*suite.Suite, []string) {
	suitesDir := filepath.Join(dir, "suites")
	entries, err := os.ReadDir(suitesDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", msgSuitesDirReadFailed(), err)}
	}

	// Sort for deterministic order.
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var suites []*suite.Suite
	var warnings []string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		path := filepath.Join(suitesDir, e.Name())
		s, err := suite.Load(path)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", msgSuiteLoadFailed(path), err))
			continue
		}
		suites = append(suites, s)
	}
	return suites, warnings
}
