package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// 整条路走一遍：在客户端表单里标角色 → 真 broker 上跑一轮 → 点格子看对比 →
// 点步骤 → 切到另一环境 → 复制 Markdown。两个环境各用各的客户端，这正是没有
// 角色时一条差异都得不出来的那种配置。
func TestRoleCompareWalkthrough(t *testing.T) {
	// 一个环境一个 broker：共用一个，两边会收到彼此的回声。
	cnHost, cnPort := testbroker.Start(t)
	echoResponder(t, cnHost, cnPort)
	euHost, euPort := testbroker.Start(t)
	echoResponder(t, euHost, euPort)
	dir := t.TempDir()
	cfg := &config.Config{DefaultTimeoutMS: 1500, ConnectTimeoutMS: 1000,
		Endpoints: []config.Endpoint{
			{ID: "ep-cn", Name: "中国", Host: cnHost, Port: cnPort, Tags: config.Tags{"region": "中国"}},
			{ID: "ep-eu", Name: "欧洲", Host: euHost, Port: euPort, Tags: config.Tags{"region": "欧洲"}},
		},
		Clients: []config.Client{
			{ID: "dev-cn", Name: "设备 CN-01", Protocol: "5", Endpoints: []string{"ep-cn"}, Params: map[string]string{"hz": "440"}},
			{ID: "dev-eu", Name: "设备 EU-01", Protocol: "5", Endpoints: []string{"ep-eu"}, Params: map[string]string{"hz": "600"}},
		},
		Environments: []config.Environment{
			{ID: "cn", Name: "中国线上", Endpoint: "ep-cn", Clients: []string{"dev-cn"}},
			{ID: "eu", Name: "欧洲线上", Endpoint: "ep-eu", Clients: []string{"dev-eu"}},
		}}
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "suites"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "suites", "beacon.yaml"), `
name: beacon
cases:
  - id: ok
    name: 拉取配置
    inputs:
      - {name: hz, label: 频率, required: true}
    steps:
      - name: 读取
        publish: {topic: beacon/req, payload: '{"hz":"{{params.hz}}"}'}
        wait: {mode: subscribe, topic: beacon/res, timeoutMs: 1000}
        assertions:
          - {path: body.hz, kind: equals, expected: "440"}
`)
	lib, _, err := LoadLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	api := &API{}
	api.setLibrary(lib)
	a := &app{lib: lib, section: "reports", selectedReport: currentReportID, api: api, mock: newMockState(), conn: testConnState(t)}
	tt := ui.NewTester(a.view, 1200, 900)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatalf("%v; %q", err, tt.Texts())
		}
		tt.Frame()
	}

	shoot(t, tt, "role-1-hint")
	click(msgRolelessClients(2))
	for _, id := range []string{"dev-cn", "dev-eu"} {
		a.showClient(id)
		tt.Frame()
		click(msgClientRole())
		clickInput(t, tt, msgClientRole())
		tt.Type("设备")
		click(msgSaveClient())
		if cl, _ := a.lib.Cfg.Client(id); cl.Role != "设备" {
			t.Fatalf("%s 的角色 = %q (%s)", id, cl.Role, a.catalog.cl.err)
		}
	}
	click(msgPickRole())
	shoot(t, tt, "role-2-form")
	tt.Key(0, ui.KeyEscape)

	a.section = "reports"
	tt.Frame()
	click(msgStartRun())
	for deadline := time.Now().Add(20 * time.Second); a.running; tt.Frame() {
		if time.Now().After(deadline) {
			t.Fatal("一轮没跑完")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	cell := ""
	for _, r := range a.runs {
		if r.EnvID == "cn" {
			cell = msgCellLabel("拉取配置", "中国线上 · 设备 CN-01", cellState{Status: r.Status})
		}
	}
	click(cell)
	wantTexts(t, tt, "同角色对比：拉取配置 · 设备", "欧洲线上 没通过，同一轮 中国线上 通过")
	shoot(t, tt, "role-3-case")

	k := *a.selectedCell
	a.selectedSeg = &selectedSegment{Cell: k, StepIndex: 0}
	tt.Frame()
	click("欧洲线上 · 失败 · 设备 EU-01")
	if a.selectedCell.EnvID != "eu" || a.selectedSeg == nil || a.selectedSeg.StepIndex != 0 {
		t.Fatalf("cell = %+v, seg = %+v", a.selectedCell, a.selectedSeg)
	}
	wantTexts(t, tt, "同角色对比：拉取配置 / 读取 · 设备")
	click(msgCopyMarkdown())
	if md := tt.Clipboard(); !strings.Contains(md, "**各环境的客户端**:欧洲线上 设备 EU-01 · 中国线上 设备 CN-01") {
		t.Errorf("Markdown 没写各环境用的客户端:\n%s", md)
	}
	shoot(t, tt, "role-4-step")
	tt.SetDark(true)
	tt.SetSize(900, 900)
	tt.Frame()
	shoot(t, tt, "role-5-narrow-dark")
}
