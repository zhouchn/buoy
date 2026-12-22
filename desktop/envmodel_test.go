package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/core/suite"
)

func TestLoadLibraryLegacyTargets(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), "targets: []\n")
	_, _, err := LoadLibrary(dir)
	if !errors.Is(err, config.ErrLegacyTargetsFile) {
		t.Fatalf("err = %v, want ErrLegacyTargetsFile", err)
	}
}

// 拼错的键不进载入警告（那会挂在每一页顶上、改了也不消失），而是在参数集
// 表格里那一行实时标出来；载入警告只留引用了不存在环境这一类。
func TestUnusedKeyIsMarkedOnItsRowNotInLoadWarnings(t *testing.T) {
	lib := testLibrary(t)
	writeFile(t, filepath.Join(lib.Dir, "paramsets.yaml"),
		"param_sets:\n  - id: s\n    params: {SNN: typo}\n    environments: {alpha: {}, nope: {}}\n")
	lib, warnings, err := LoadLibrary(lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(warnings, func(w string) bool { return strings.Contains(w, "SNN") }) {
		t.Errorf("没用到的键不该进载入警告: %v", warnings)
	}
	if !slices.ContainsFunc(warnings, func(w string) bool { return strings.Contains(w, "nope") }) {
		t.Errorf("引用不存在的环境仍应警告: %v", warnings)
	}

	// 让一条用例声明 sn：拼错的 SNN 没人用，sn 有人用。
	lib.Suites[0].Cases[0].Inputs = []suite.Input{{Name: "sn"}}
	a := &app{lib: lib, section: "reports", paramSetSel: "s", matrixMode: modeParams}
	a.setLens("s")
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	if !tt.HasText(msgUnusedParam()) {
		t.Fatalf("SNN 那一行应标出「%s」; texts %q", msgUnusedParam(), tt.Texts())
	}
	// 改名成用例真用到的键，标记当场消失。
	a.paramSets.stopTyping()
	renamed, _ := lib.ParamSets[0].WithKeyRenamed("SNN", "sn")
	a.saveSet(renamed)
	tt.Frame()
	if tt.HasText(msgUnusedParam()) {
		t.Errorf("改成 sn 之后不该再标; texts %q", tt.Texts())
	}
}

// 一条用例都没有时不标：那时每个键都「没用到」，标了只是噪音。
func TestNoUnusedMarkWithoutCases(t *testing.T) {
	lib := testLibrary(t)
	lib.Suites = nil
	lib.ParamSets = []paramset.Set{{ID: "s", Params: map[string]string{"abc": "x"}}}
	a := &app{lib: lib, section: "reports", matrixMode: modeParams}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1200, 700)
	if tt.HasText(msgUnusedParam()) {
		t.Errorf("没有用例时不该标; texts %q", tt.Texts())
	}
}

func TestMatrixNotApplicable(t *testing.T) {
	lib := testLibrary(t)
	writeFile(t, filepath.Join(lib.Dir, "paramsets.yaml"), "param_sets:\n  - id: s\n    environments:\n      alpha: {}\n")
	lib, _, err := LoadLibrary(lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	m := buildMatrix(lib, plan.All(), nil)
	if len(m.Rows) == 0 {
		t.Fatal("no rows")
	}
	row := m.Rows[0]
	if row.Cells["beta"].NotApplicable != true {
		t.Errorf("beta 列应为不适用: %+v", row.Cells["beta"])
	}
	if row.Cells["alpha"].NotApplicable {
		t.Errorf("alpha 列不该是不适用: %+v", row.Cells["alpha"])
	}
}

func TestStartRunPassesUnlockedEnvs(t *testing.T) {
	lib := testLibrary(t)
	for i := range lib.Cfg.Environments {
		protect(lib.Cfg, lib.Cfg.Environments[i])
	}
	var opts engine.RunOptions
	a := &app{
		lib: lib, section: "reports", api: &API{},
		unlocked:       map[string]bool{"alpha": true},
		testLaunchHook: func(_ []suite.Case, o engine.RunOptions) { opts = o },
	}
	a.startRun()
	if !slices.Equal(opts.Unlock, []string{"alpha"}) {
		t.Errorf("Unlock = %v, want [alpha]", opts.Unlock)
	}
}
