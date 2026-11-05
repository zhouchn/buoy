// Package paramset defines named parameter sets for reusable test-case inputs.
package paramset

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgLoadRead(path string, err error) string {
	return fmt.Sprintf("读取参数集文件 %s 失败: %v", path, err)
}

func msgLoadParse(path string, err error) string {
	return fmt.Sprintf("解析参数集文件 %s 失败: %v", path, err)
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

// Set is a named collection of parameter values. Values holds global defaults;
// Cases holds per-case overrides keyed by case ID.
type Set struct {
	ID     string                       `yaml:"id"`
	Name   string                       `yaml:"name"`
	Values map[string]string            `yaml:"values"`
	Cases  map[string]map[string]string `yaml:"cases"`
}

// For returns a merged parameter map for the given case ID. Per-case values
// in Cases[caseID] override global Values. The returned map is always new;
// s.Values is never modified.
func (s Set) For(caseID string) map[string]string {
	out := make(map[string]string, len(s.Values))
	for k, v := range s.Values {
		out[k] = v
	}
	if overrides, ok := s.Cases[caseID]; ok {
		for k, v := range overrides {
			out[k] = v
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Loading
// ---------------------------------------------------------------------------

// paramSetsFile is the on-disk YAML shape.
type paramSetsFile struct {
	ParamSets []Set `yaml:"param_sets"`
}

// Load reads dir/paramsets.yaml and returns the parameter sets found there.
// If the file does not exist, it returns an empty slice and no error.
// A malformed file is reported as a warning (not a fatal error), following
// the same strategy as desktop/workspace.go:loadSuites.
func Load(dir string) ([]Set, []string, error) {
	path := filepath.Join(dir, "paramsets.yaml")

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, []string{msgLoadRead(path, err)}, nil
	}

	var f paramSetsFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, []string{msgLoadParse(path, err)}, nil
	}

	return f.ParamSets, nil, nil
}
