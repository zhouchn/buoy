package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

func TestPasswordStateUnreadable(t *testing.T) {
	sealed, err := creds.Seal(creds.MasterKey{9}, "pw")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{lib: &Library{Passwords: creds.ClientPasswords{Key: testMasterKey}}}
	if got := a.passwordState(config.Client{ID: "x", Password: sealed}); got != pwUnreadable {
		t.Errorf("别的主密钥加密的密码 = %v，想要 pwUnreadable", got)
	}
	if got := a.passwordState(config.Client{ID: "x"}); got != pwNone {
		t.Errorf("没有密码 = %v", got)
	}
	mine, _ := creds.Seal(testMasterKey, "pw")
	if got := a.passwordState(config.Client{ID: "x", Password: mine}); got != pwSet {
		t.Errorf("本机加密的密码 = %v", got)
	}
	if pwUnreadable.String() != "需重新输入" {
		t.Errorf("文案 = %q", pwUnreadable.String())
	}
}

// 载入失败时什么都没载入：不能当成「空的、可写的」——存计划、存工作台、改
// 环境都会拿空内容去盖磁盘上读不出来、还没修好的那份文件。
func TestFailedLoadLeavesFilesWritableNowhere(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", dir)
	files := map[string]string{
		config.EnvironmentsFile: "environments:\n  - id: e1\n    endpoint: gone\n",
		"plans.yaml":            "plans:\n  - id: p1\n    name: 冒烟\n",
		config.WorkbenchFile:    "connections:\n  - id: w1\n    endpoint: gone\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{}
	a.reload()
	if a.plansWritable() || a.envsWritable() || a.lib.WorkbenchErr == nil {
		t.Error("载入失败后不该可写")
	}
	if a.savePlans(nil) {
		t.Error("计划不该存得上")
	}
	a.conn.ensure()
	a.attachConnStore()
	a.newConn()
	a.conn.cur().form.Endpoint = "gone"
	a.saveConn()
	for name, body := range files {
		if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != body {
			t.Errorf("%s 被改了: %s", name, got)
		}
	}
}
