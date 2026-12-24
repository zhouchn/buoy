package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
)

// setRole gives client id of a's library role.
func setRole(t *testing.T, a *app, id, role string) {
	t.Helper()
	i := slices.IndexFunc(a.lib.Cfg.Clients, func(c config.Client) bool { return c.ID == id })
	if i < 0 {
		t.Fatalf("没有客户端 %s", id)
	}
	a.lib.Cfg.Clients[i].Role = role
}

// ownClients makes alpha run as cl-a only and beta as cl-b only.
func ownClients(a *app) {
	a.lib.Cfg.Environments[0].Clients = []string{"cl-a"}
	a.lib.Cfg.Environments[1].Clients = []string{"cl-b"}
}

func TestClientsRowShowsRole(t *testing.T) {
	a, tt := matrixApp(t)
	ownClients(a)
	tt.Frame()
	if hasClientsRow(tt) {
		t.Errorf("全是单列、都没角色时不画这一行: %q", tt.Texts())
	}
	setRole(t, a, "cl-a", "设备")
	tt.Frame()
	if !hasClientsRow(tt) {
		t.Errorf("有角色时应画这一行: %q", tt.Texts())
	}
	for _, want := range []string{"设备", "边界设备"} {
		if !slices.Contains(tt.Texts(), want) {
			t.Errorf("缺 %q: %q", want, tt.Texts())
		}
	}
	if slices.Contains(tt.Texts(), "常规设备") {
		t.Errorf("有角色的列只写角色: %q", tt.Texts())
	}
}

func peersOf(a *app, k cellKey) []matrixCol {
	rep := a.currentReport()
	got := a.peerCols(rep, matrixFromCells(a.lib, rep.Plan, rep.Cells), k)
	return slices.Collect(maps.Keys(got))
}

func TestPeerCols(t *testing.T) {
	a, _ := matrixApp(t)
	setRole(t, a, "cl-a", "设备")
	setRole(t, a, "cl-b", "运维")
	k := cellKey{CaseID: "c1", EnvID: "alpha", Client: "cl-a"}
	if got := peersOf(a, k); !slices.Equal(got, []matrixCol{{"beta", "cl-a"}}) {
		t.Errorf("peers = %v, want beta 的 cl-a", got)
	}
}

func TestPeerColsUseRunRole(t *testing.T) {
	a, _ := matrixApp(t)
	ownClients(a)
	setRole(t, a, "cl-a", "设备")
	setRole(t, a, "cl-b", "设备")
	a.runs = []engine.CaseRun{
		{CaseID: "c1", EnvID: "alpha", Client: "cl-a", ClientRole: "设备", Status: engine.Pass},
		{CaseID: "c1", EnvID: "beta", Client: "cl-b", ClientRole: "设备", Status: engine.Fail},
	}
	k := cellKey{CaseID: "c1", EnvID: "alpha", Client: "cl-a"}
	want := []matrixCol{{"beta", "cl-b"}}
	if got := peersOf(a, k); !slices.Equal(got, want) {
		t.Fatalf("peers = %v, want %v", got, want)
	}
	setRole(t, a, "cl-a", "其他")
	if got := peersOf(a, k); !slices.Equal(got, want) {
		t.Errorf("跑完后改角色，这一轮的同组格子不该变: %v, want %v", got, want)
	}
}

func TestRolelessClients(t *testing.T) {
	a, _ := matrixApp(t)
	all := plan.All()
	if got := a.rolelessClients(all); len(got) != 0 {
		t.Errorf("各环境共用的客户端和自己比，不该提示: %v", got)
	}
	ownClients(a)
	if got := a.rolelessClients(all); !slices.Equal(got, []string{"cl-a", "cl-b"}) {
		t.Errorf("roleless = %v, want cl-a cl-b", got)
	}
	if got := a.rolelessClients(plan.Plan{ID: "p", Envs: []string{"alpha"}}); len(got) != 0 {
		t.Errorf("只有一个环境没有对比可言: %v", got)
	}
	setRole(t, a, "cl-a", "设备")
	if got := a.rolelessClients(all); !slices.Equal(got, []string{"cl-b"}) {
		t.Errorf("roleless = %v, want cl-b", got)
	}
}

func TestRolelessHintOpensClient(t *testing.T) {
	a, tt := matrixApp(t)
	ownClients(a)
	tt.Frame()
	if err := tt.Click("2 个客户端没设测试角色，不会参与跨环境对比"); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	if a.section != "catalog" || a.catalog.selClient != "cl-a" {
		t.Errorf("section = %q, selClient = %q", a.section, a.catalog.selClient)
	}
}

// 表头和下面的对比说的是同一轮：跑完再改角色，表头仍写当时的，悬停说明改过。
func TestClientsRowKeepsRunRole(t *testing.T) {
	a, tt := compareApp(t, devicePair()...)
	ownClients(a)
	setRole(t, a, "cl-a", "运维")
	setRole(t, a, "cl-b", "设备")
	tt.Frame()
	if slices.Contains(tt.Texts(), "运维") {
		t.Errorf("表头写了跑完后才改的角色: %q", tt.Texts())
	}
	rep := a.currentReport()
	text, tip := a.colHead(rep, matrixCol{"alpha", "cl-a"})
	if text != "设备" || tip != "设备 · 常规设备（现在的角色是「运维」）" {
		t.Errorf("colHead = %q, %q", text, tip)
	}
	a.runs = nil
	if text, _ := a.colHead(a.currentReport(), matrixCol{"alpha", "cl-a"}); text != "运维" {
		t.Errorf("没有结果时应写现在的角色: %q", text)
	}
}

// 跑完后才加进来的列没有结果，对比里没有它，也就不描边；正在跑的一轮里没轮到
// 的格子照描。
func TestPeerColsSkipColumnsAddedAfterRun(t *testing.T) {
	a, _ := matrixApp(t)
	setRole(t, a, "cl-a", "设备")
	a.runs = devicePair()[:1]
	a.runDone = true
	k := runCell(a.runs[0])
	if got := peersOf(a, k); len(got) != 0 {
		t.Errorf("没跑过的列不该描边: %v", got)
	}
	a.running, a.runDone = true, false
	if got := peersOf(a, k); !slices.Equal(got, []matrixCol{{"beta", "cl-a"}}) {
		t.Errorf("跑着时没轮到的同角色格子应描边: %v", got)
	}
}
