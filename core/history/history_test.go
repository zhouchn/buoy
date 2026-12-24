package history

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/morn/buoy/core/engine"
)

var t0 = time.Date(2026, 12, 24, 14, 33, 0, 0, time.Local)

func run(at time.Time) engine.RunReport {
	cs := []engine.CaseRun{{EnvID: "e", CaseID: "c", Connection: engine.ConnResult{EnvID: "e"}, Status: engine.Fail}}
	return engine.RunReport{StartedAt: at, Cases: cs, Summary: engine.Summarize(cs)}
}

func save(t *testing.T, dir string, at time.Time) Header {
	t.Helper()
	h, err := Save(dir, Header{PlanID: "p", PlanName: "冒烟", Cases: []Case{{"c", "用例"}},
		Envs: []Env{{ID: "e", Name: "甲", Group: "cn", Stage: "prod", Host: "h", Clients: []string{"x"}}}}, run(at))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSaveListLoadDelete(t *testing.T) {
	dir := t.TempDir()
	if hs, w := List(dir); len(hs)+len(w) != 0 {
		t.Fatalf("空目录列出 %v %v", hs, w)
	}
	old := save(t, dir, t0)
	same := save(t, dir, t0) // 同一毫秒的两轮也各是各的
	hs, w := List(dir)
	if len(w) != 0 || len(hs) != 2 || !reflect.DeepEqual(hs[1], old) || hs[0].ID != same.ID {
		t.Fatalf("列出 %+v %v\nwant %+v", hs, w, old)
	}
	rep, err := Load(dir, old.ID)
	if err != nil || !reflect.DeepEqual(rep, run(t0)) {
		t.Errorf("读回 %+v %v", rep, err)
	}
	if fi, _ := os.Stat(path(dir, old.ID)); fi.Mode().Perm() != 0o600 {
		t.Errorf("权限 %v", fi.Mode())
	}
	if err := Delete(dir, old.ID); err != nil {
		t.Fatal(err)
	}
	if hs, _ := List(dir); len(hs) != 1 {
		t.Errorf("删完还剩 %d", len(hs))
	}
}

func TestSaveKeepsTheNewestAndForeignFiles(t *testing.T) {
	dir := t.TempDir()
	save(t, dir, t0)
	foreign := filepath.Join(runsDir(dir), "0000.json")
	if err := os.WriteFile(foreign, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= Keep; i++ {
		save(t, dir, t0.Add(time.Duration(i)*time.Minute))
	}
	hs, w := List(dir)
	if len(hs) != Keep || len(w) != 0 || !hs[Keep-1].StartedAt.Equal(t0.Add(time.Minute)) {
		t.Errorf("留下 %d 份，警告 %v", len(hs), w)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Error("删了不是自己写的文件")
	}
}

// 坏掉的一份说出来，别的照常列。
func TestListReportsBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	h := save(t, dir, t0)
	save(t, dir, t0.Add(time.Hour))
	for _, bad := range []string{"", "[]", `{"other":1}`} {
		if err := os.WriteFile(path(dir, h.ID), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if hs, w := List(dir); len(hs) != 1 || len(w) != 1 {
			t.Errorf("%q: 列出 %d 份，警告 %v", bad, len(hs), w)
		}
	}
}
