package main

import (
	"slices"
	"testing"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/suite"
)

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

// 解锁只管一轮：跑过之后清掉，下一轮要再点一次。
func TestUnlockIsConsumedByTheRun(t *testing.T) {
	lib := testLibrary(t)
	protect(lib.Cfg, lib.Cfg.Environments[0])
	var opts engine.RunOptions
	a := &app{lib: lib, section: "reports", api: &API{},
		unlocked:       map[string]bool{"alpha": true},
		testLaunchHook: func(_ []suite.Case, o engine.RunOptions) { opts = o }}
	a.startRun()
	if len(opts.Unlock) != 1 {
		t.Fatalf("第一轮应带上 alpha 的解锁: %v", opts.Unlock)
	}
	if len(a.unlocked) != 0 {
		t.Errorf("跑过之后解锁应当清掉: %v", a.unlocked)
	}
}
