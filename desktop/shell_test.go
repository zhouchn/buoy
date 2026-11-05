package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSidebarSwitchesSection(t *testing.T) {
	a := &app{ws: testWorkspace(t), section: "results"}
	tt := ui.NewTester(a.view, 960, 640)
	if err := tt.Click("参数集"); err != nil {
		t.Fatal(err)
	}
	if a.section != "paramsets" {
		t.Errorf("section %q, want paramsets", a.section)
	}
}

func TestConnectSectionIsNotImplemented(t *testing.T) {
	a := &app{ws: testWorkspace(t), section: "connect"}
	tt := ui.NewTester(a.view, 960, 640)
	if !tt.HasText("尚未实现") {
		t.Errorf("texts %q", tt.Texts())
	}
}
