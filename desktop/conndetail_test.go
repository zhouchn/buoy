package main

import (
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
)

func connLabel(id, word, detail string) string { return msgConnCellLabel(id, word, detail) }

func TestConnCellOpensDetail(t *testing.T) {
	a, tt := matrixApp(t)
	a.health = map[string]envHealth{"beta": {At: time.Now(), Result: engine.ConnResult{
		EnvID: "beta", Dialed: true, Status: engine.Error, Error: "拒绝连接", Elapsed: 12 * time.Millisecond}}}
	tt.Frame()
	if err := tt.Click(connLabel("beta", msgConnDown(), "拒绝连接")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectedConn != "beta" || !tt.HasText(msgDialFailed(12, "拒绝连接")) {
		t.Fatalf("selected %q; %q", a.selectedConn, tt.Texts())
	}
	if err := tt.Click(connLabel("beta", msgConnDown(), "拒绝连接")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectedConn != "" {
		t.Error("再点一次应收起")
	}
}

func TestConnDetailNotDialed(t *testing.T) {
	a, tt := matrixApp(t)
	a.health = map[string]envHealth{"alpha": {At: time.Now(), Result: engine.ConnResult{
		EnvID: "alpha", Status: engine.Error, Error: "环境 alpha 的密码未设置"}}}
	a.selectedConn = "alpha"
	tt.Frame()
	if !tt.HasText(msgNotDialed("环境 alpha 的密码未设置")) {
		t.Errorf("没拨号要说没拨号: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "ms 后连接失败") {
			t.Errorf("没拨号不该说「ms 后连接失败」: %q", s)
		}
	}
}

func TestConnDetailAndCellExclusive(t *testing.T) {
	a, tt := matrixApp(t)
	a.selectedCell = &cellKey{CaseID: "c1", ParamSetID: "set-a", EnvID: "alpha"}
	tt.Frame()
	if err := tt.Click(connLabel("alpha", msgNoCheck(), "")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectedCell != nil || a.selectedConn != "alpha" {
		t.Fatalf("点连接层应换掉格子下钻: cell %v conn %q", a.selectedCell, a.selectedConn)
	}
	if err := tt.Click("上报一次 · 常规参数 · alpha · 待定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selectedConn != "" || a.selectedCell == nil {
		t.Errorf("点格子应换掉连接层下钻: cell %v conn %q", a.selectedCell, a.selectedConn)
	}
}

func TestConnDetailEnvDeleted(t *testing.T) {
	a, tt := matrixApp(t)
	a.selectedConn = "alpha"
	tt.Frame()
	cfg := a.lib.Cfg.Clone()
	cfg.Environments = []config.Environment{}
	for _, e := range a.lib.Cfg.Environments {
		if e.ID != "alpha" {
			cfg.Environments = append(cfg.Environments, e)
		}
	}
	a.lib.Cfg = cfg
	tt.Frame()
	if a.selectedConn != "" {
		t.Errorf("环境删了应清掉: %q", a.selectedConn)
	}
}

// 读屏标签就是悬停说的那一整句：原因 / 时延不能只在 Tooltip 里。
func TestConnCellLabelCarriesReason(t *testing.T) {
	a, tt := matrixApp(t)
	a.health = map[string]envHealth{
		"alpha": {At: time.Now(), Result: engine.ConnResult{EnvID: "alpha", Dialed: true, Connected: true, Status: engine.Pass, Elapsed: 23 * time.Millisecond}},
		"beta":  {At: time.Now(), Result: engine.ConnResult{EnvID: "beta", Dialed: true, Status: engine.Error, Error: "拒绝连接\n细节"}},
	}
	tt.Frame()
	if _, ok := tt.Find(msgConnCellLabel("beta", msgConnDown(), "拒绝连接")); !ok {
		t.Error("失败格子的标签应带原因首行")
	}
	if _, ok := tt.Find(msgConnCellLabel("alpha", msgConnUp(), msgLatency(23))); !ok {
		t.Error("可连格子的标签应带时延")
	}
}

// 重新巡检时，下钻里不再摆上一次的 Detail——它说的是上一次。
func TestConnDetailHidesOldDetailWhileChecking(t *testing.T) {
	a, tt := matrixApp(t)
	a.health = map[string]envHealth{"beta": {At: time.Now(), Checking: true, Result: engine.ConnResult{
		EnvID: "beta", Dialed: true, Status: engine.Error, Error: "拒绝连接", Detail: "OLD-DETAIL-LINE"}}}
	a.selectedConn = "beta"
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.Contains(s, "OLD-DETAIL-LINE") {
			t.Errorf("巡检中还显示上次的 Detail: %q", s)
		}
	}
}

// Detail 是一大段机器话：默认折着，点开才看。
func TestConnDetailCollapsed(t *testing.T) {
	a, tt := matrixApp(t)
	a.health = map[string]envHealth{"beta": {At: time.Now(), Result: engine.ConnResult{
		EnvID: "beta", Dialed: true, Status: engine.Error, Error: "拒绝连接", Detail: "DETAIL-LINE"}}}
	a.selectedConn = "beta"
	tt.Frame()
	if tt.HasText("DETAIL-LINE") {
		t.Fatal("Detail 应默认折着")
	}
	if err := tt.Click(msgShowDetail()); err != nil {
		t.Fatalf("找不到展开按钮: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("DETAIL-LINE") {
		t.Errorf("点开后应看到 Detail: %q", tt.Texts())
	}
}
