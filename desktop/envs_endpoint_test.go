package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
)

func groupedCfg() *config.Config {
	return &config.Config{
		Endpoints: []config.Endpoint{
			{ID: "us-p", Host: "a", Port: 1, Protected: true, Tags: config.Tags{"region": "us", "stage": "prod", "biz": "fw"}},
			{ID: "us-d", Host: "b", Port: 1, Tags: config.Tags{"region": "us", "stage": "dev", "biz": "app"}},
			{ID: "eu-d", Host: "c", Port: 1, Tags: config.Tags{"region": "eu", "env": "dev", "biz": "fw"}},
			{ID: "bare", Host: "d", Port: 1},
		},
		Clients: []config.Client{
			{ID: "us-only", Endpoints: []string{"us-p", "us-d"}},
			{ID: "all", Endpoints: []string{"us-p", "us-d", "eu-d", "bare"}},
		},
		Environments: []config.Environment{
			{ID: "bare-1", Endpoint: "bare"},
			{ID: "us-prod", Endpoint: "us-p"},
			{ID: "eu-dev", Endpoint: "eu-d"},
			{ID: "us-dev", Endpoint: "us-d"},
		},
	}
}

func groupsText(cfg *config.Config, gs []envGroup) string {
	var parts []string
	for _, g := range gs {
		var ids []string
		for _, e := range g.Envs {
			ids = append(ids, e.ID+"/"+matrixColumnLabel(cfg, e))
		}
		parts = append(parts, g.Value+"["+strings.Join(ids, " ")+"]")
	}
	return strings.Join(parts, " ")
}

func TestGroupEnvsByEndpointTag(t *testing.T) {
	cfg := groupedCfg()
	got := groupsText(cfg, groupEnvs(cfg, cfg.Environments))
	// 按接入点的 region 分组，未打 tag 的最后；组内按 stage（读不到读旧 env）排。
	want := "us[us-dev/dev us-prod/prod] eu[eu-dev/dev] [bare-1/bare-1]"
	if got != want {
		t.Errorf("groupEnvs = %s\nwant %s", got, want)
	}
}

func TestGroupByCustomKey(t *testing.T) {
	cfg := groupedCfg()
	cfg.MatrixGroupBy = "biz"
	got := groupsText(cfg, groupEnvs(cfg, cfg.Environments))
	want := "fw[eu-dev/dev us-prod/prod] app[us-dev/dev] [bare-1/bare-1]"
	if got != want {
		t.Errorf("groupEnvs = %s\nwant %s", got, want)
	}
}

func TestParamViewClientCellFiltersAllowed(t *testing.T) {
	cfg := groupedCfg()
	eu, _ := cfg.Environment("eu-dev")
	us, _ := cfg.Environment("us-dev")
	ids := func(cs []config.Client) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids(clientsFor(cfg, []config.Environment{eu})); got != "all" {
		t.Errorf("eu-dev 的格子 = %s，只该列允许 eu-d 的", got)
	}
	if got := ids(clientsFor(cfg, []config.Environment{us})); got != "us-only,all" {
		t.Errorf("us-dev 的格子 = %s", got)
	}
	// 横跨的一格只列每个环境都允许的。
	if got := ids(clientsFor(cfg, []config.Environment{eu, us})); got != "all" {
		t.Errorf("横跨格 = %s", got)
	}
}

func TestDrawerUnlockFollowsEndpoint(t *testing.T) {
	cfg := groupedCfg()
	a := &app{lib: &Library{Dir: t.TempDir(), Cfg: cfg}}
	show := func(id string) *ui.Tester {
		e, _ := cfg.Environment(id)
		a.envEdit = envEditing{}
		tt := ui.NewTester(func(c *ui.Context) {
			a.tok = nil
			a.envForm(c, e)
		}, 600, 900)
		tt.Frame()
		return tt
	}
	if tt := show("us-prod"); !tt.HasText(msgUnlockThisRun()) {
		t.Errorf("受保护接入点上的环境应有「本轮解锁」: %q", tt.Texts())
	}
	if tt := show("us-dev"); tt.HasText(msgUnlockThisRun()) {
		t.Error("不受保护的接入点上不该有「本轮解锁」")
	}
}
