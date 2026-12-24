package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/plan"
)

// 数据文件在别处被改过：界面不盖掉，重新载入读得到。

const extConn = "- id: w-ext\n  name: 外部加的\n  endpoint: ep-alpha\n"

// diskApp is connLibApp with its library loaded from its files, and one
// saved connection.
func diskApp(t *testing.T) (*app, *ui.Tester, *connSession) {
	t.Helper()
	a, tt := connLibApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	s := saveNew(t, a, tt, "原来的", nil)
	return a, tt, s
}

func readData(t *testing.T, a *app, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(a.lib.Dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func editData(t *testing.T, a *app, name string, edit func(string) string) {
	t.Helper()
	writeFile(t, filepath.Join(a.lib.Dir, name), edit(readData(t, a, name)))
}

func TestSaveEnvsKeepsExternalEdit(t *testing.T) {
	a, _, _ := diskApp(t)
	a.reload()
	editData(t, a, config.ConfigFile, func(s string) string { return s + "# 外部\n" })
	cfg := a.lib.Cfg.Clone()
	cfg.MatrixGroupBy = "stage"
	if err := a.saveEnvs(cfg); err == nil || !strings.Contains(err.Error(), "在别处被改过") {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(readData(t, a, config.ConfigFile), "# 外部") {
		t.Error("外部的修改被盖掉了")
	}
	a.reload()
	for _, by := range []string{"stage", "region"} { // 自己连着存两次不算「别处」
		cfg = a.lib.Cfg.Clone()
		cfg.MatrixGroupBy = by
		if err := a.saveEnvs(cfg); err != nil {
			t.Errorf("重新载入后存不上: %v", err)
		}
	}
}

func TestSavePlansKeepsExternalEdit(t *testing.T) {
	a, _, _ := diskApp(t)
	if !a.savePlans([]plan.Plan{{ID: "p", Name: "甲"}}) {
		t.Fatal(a.plans.saveErr)
	}
	editData(t, a, "plans.yaml", func(s string) string { return s + "# 外部\n" })
	if a.savePlans(nil) || !strings.Contains(a.plans.saveErr, "在别处被改过") {
		t.Errorf("saveErr = %q", a.plans.saveErr)
	}
	if !strings.Contains(readData(t, a, "plans.yaml"), "# 外部") {
		t.Error("外部的修改被盖掉了")
	}
}

func TestSaveConnectionKeepsExternalEdit(t *testing.T) {
	a, _, s := diskApp(t)
	editData(t, a, config.WorkbenchFile, func(s string) string { return s + extConn })
	if msg := a.conn.rename(s.id, "新名"); !strings.Contains(msg, "在别处被改过") {
		t.Errorf("rename = %q", msg)
	}
	if !strings.Contains(readData(t, a, config.WorkbenchFile), "w-ext") {
		t.Error("外部加的连接被盖掉了")
	}
}

// 存连接要先写 buoy.yaml 再写 workbench.yaml：后一个写不了，前一个也不写。
func TestSaveConnectionWritesNothingWhenWorkbenchChanged(t *testing.T) {
	a, tt, _ := diskApp(t)
	a.reload()
	tt.Frame()
	editData(t, a, config.WorkbenchFile, func(s string) string { return s + extConn })
	before := readData(t, a, config.ConfigFile)
	a.newConn()
	s := a.conn.cur()
	d := a.epDraft(s.form)
	d.host, d.port = "127.0.0.1", "1999"
	a.setEpDraft(&s.form, d)
	a.saveConn()
	if !strings.Contains(s.formErr, "在别处被改过") {
		t.Errorf("formErr = %q", s.formErr)
	}
	if readData(t, a, config.ConfigFile) != before {
		t.Error("连接没存上，buoy.yaml 里却多了接入点")
	}
}

func TestReloadReadsWorkbench(t *testing.T) {
	a, tt, s := diskApp(t)
	editData(t, a, config.WorkbenchFile, func(s string) string {
		return strings.Replace(s, "原来的", "外部改名", 1) + extConn
	})
	a.reload()
	tt.Frame()
	if !tt.HasText("外部改名") || !tt.HasText("外部加的") {
		t.Errorf("没读到新内容: %q", tt.Texts())
	}
	if a.conn.sel != s.id {
		t.Errorf("选中的连接换成了 %q", a.conn.sel)
	}
	if msg := a.conn.rename(s.id, "再改"); msg != "" {
		t.Errorf("重新载入后存不上: %s", msg)
	}
}

// 文件里别的连接变了，连着的这条不断线；它自己的名字、订阅跟着文件走。
func TestReloadWorkbenchKeepsLiveConnection(t *testing.T) {
	a, tt := connLibApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	s := savedOnBroker(t, a, tt)
	subscribeNow(t, a, tt, "old/#")
	subscribeNow(t, a, tt, "keep/#")
	editData(t, a, config.WorkbenchFile, func(s string) string {
		return strings.NewReplacer("订阅存档", "外部改名", "old/#", "new/#").Replace(s) + extConn
	})
	a.reload()
	tt.Frame()
	if a.conn.session(s.id) != s || s.phase != connConnected || s.live == nil {
		t.Fatalf("重新载入断开了连接: phase %v", s.phase)
	}
	if s.form.Name != "外部改名" || a.conn.formChanged() || a.conn.liveUnsaved(s) {
		t.Errorf("名字没跟上文件: %+v", s.form)
	}
	got := map[string]bool{}
	for _, r := range s.subTable() {
		got[r.Topic] = true
	}
	if len(got) != 2 || !got["new/#"] || !got["keep/#"] {
		t.Errorf("订阅 = %v", got)
	}
	a.conn.cur().pubTopic, a.conn.cur().pubBody = "new/1", "{}"
	publishNow(t, a, tt, "new/1")
	waitUntil(t, tt, func() bool { return recordCount(s) == 2 }) // 发一条、收一条
}

// 表单改到一半：文件变了也不丢手上的修改。
func TestReloadWorkbenchKeepsFormEdits(t *testing.T) {
	a, tt, s := diskApp(t)
	s.form.Endpoint = "ep-beta"
	editData(t, a, config.WorkbenchFile, func(s string) string { return s + extConn })
	a.reload()
	tt.Frame()
	if got := a.conn.session(s.id).form.Endpoint; got != "ep-beta" {
		t.Errorf("没保存的修改丢了: %q", got)
	}
}

func TestReloadWorkbenchClosesRemoved(t *testing.T) {
	a, tt := connLibApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	s := savedOnBroker(t, a, tt)
	editData(t, a, config.WorkbenchFile, func(string) string { return "connections: []\n" })
	a.reload()
	tt.Frame()
	if s.live != nil || a.conn.isSaved(s.id) {
		t.Error("文件里删掉的连接还连着")
	}
}
