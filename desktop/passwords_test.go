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

// 载入失败时什么都没载入：不能当成「空的、可写的」——新建参数集、存计划、
// 存工作台都会拿空内容去盖磁盘上读不出来、还没修好的那份文件。
func TestFailedLoadLeavesFilesWritableNowhere(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", dir)
	env := "environments:\n  - id: e1\n    endpoint: gone\n"
	sets := "param_sets:\n  - id: s1\n    params: { sn: a }\n"
	if err := os.WriteFile(filepath.Join(dir, config.EnvironmentsFile), []byte(env), 0o644); err != nil {
		t.Fatal(err)
	}
	setsPath := filepath.Join(dir, "paramsets.yaml")
	if err := os.WriteFile(setsPath, []byte(sets), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.reload()
	if a.paramSetsWritable() || a.plansWritable() || a.envsWritable() {
		t.Error("载入失败后不该可写")
	}
	a.newParamSet()
	if got, _ := os.ReadFile(setsPath); string(got) != sets {
		t.Errorf("新建参数集盖掉了旧文件: %s", got)
	}
}
