package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
)

// review I1：workbench.yaml 坏着时打的草稿，修好文件按 ⌘R 之后还在。
func TestReloadRetryKeepsDrafts(t *testing.T) {
	a, tt := connLibApp(t)
	path := filepath.Join(a.lib.Dir, config.WorkbenchFile)
	tt.Frame()
	if err := os.WriteFile(path, []byte("connections: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	a.reload()
	a.conn.loadedDir = "" // 让下一帧按坏文件读
	tt.Frame()
	if a.conn.loadErr == "" {
		t.Fatal("坏文件应有 loadErr")
	}
	a.newConn()
	draft := a.conn.cur()
	draft.form.Endpoint = "ep-beta"
	id := draft.id
	ok := "connections:\n  - id: w-c1\n    name: 修好了\n    endpoint: ep-alpha\n"
	if err := os.WriteFile(path, []byte(ok), 0o644); err != nil {
		t.Fatal(err)
	}
	a.reload()
	tt.Frame()
	if len(a.conn.saved) != 1 {
		t.Fatalf("应读到修好的连接: %d (%q)", len(a.conn.saved), a.conn.loadErr)
	}
	if s := a.conn.sessions[id]; s == nil || s.form.Endpoint != "ep-beta" {
		t.Errorf("草稿丢了: %+v", s)
	}
}

// review I2：抽屉里另一个环境有没存的改动时存成环境——不能先把那份改动
// 盖掉；答「放弃」之后，抽屉开在新环境上。
func TestSaveAsEnvPasswordFailureWithDirtyDrawer(t *testing.T) {
	a, _, s := tempSession(t)
	a.requestDrawer("alpha")
	a.drawerTarget()
	alpha, _ := a.lib.Cfg.Environment("alpha")
	a.envEditFor(alpha).draft.name = "half-typed"
	connectedTo(a, s)
	a.startSaveAsEnv(s)
	s.saveEnv.name = "实验室"
	_ = a.commitSaveAsEnv(s)
	if !a.delAsk.open {
		t.Fatal("抽屉有改动，应先问放弃修改")
	}
	if a.envEdit.draft.name != "half-typed" {
		t.Fatalf("还没答就盖掉了 alpha 的改动: %q", a.envEdit.draft.name)
	}
	a.delAsk.yes()
	e, ok := a.lib.Cfg.Environment(a.drawerEnv)
	if !ok || e.Name != "实验室" {
		t.Fatalf("放弃后抽屉应开在新环境上: %q", a.drawerEnv)
	}
}

// review I3：没有错误时，没有键的输入框不描红；遗嘱的 v5 文本框按 YAML 路径描红。
func TestOutlineNeedsAField(t *testing.T) {
	if errOn("", "") {
		t.Error("没有错误、没有键的框被描红了")
	}
	if !errOn("will.contentType", "will.contentType") || errOn("host", "port") {
		t.Error("errOn 判断错了")
	}
	src, _ := os.ReadFile("connectform.go")
	for _, k := range []string{`"will.contentType")`, `"will.responseTopic")`, `"will.correlationData")`} {
		if !strings.Contains(string(src), k) {
			t.Errorf("遗嘱 v5 行没按 %s 描红", k)
		}
	}
}
