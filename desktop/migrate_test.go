package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

const oldEnvironments = `environments:
  - id: a1b2c3
    name: US Prod
    connect: { host: b.example.com, port: 1883, protocol: "5", username: alice }
`

func TestMigrateOnStartShowsReport(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, config.EnvironmentsFile), []byte(oldEnvironments), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.reload()
	if a.lib.Cfg == nil || len(a.lib.Cfg.Endpoints) == 0 {
		t.Fatalf("转换后应载入接入点: %+v", a.lib.Cfg)
	}
	if !a.notice.open || a.notice.title != "连接配置已转换" || !strings.Contains(a.notice.body, "1 个接入点") {
		t.Errorf("报告对话框 = %+v", a.notice)
	}
	if a.notice.button != "知道了" {
		t.Errorf("按钮 = %q", a.notice.button)
	}
}

func TestMigrateOnStartFailureKeepsFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", dir)
	body := `environments:
  - id: e1
    name: Lost
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1", credentialRef: nope }
`
	path := filepath.Join(dir, config.EnvironmentsFile)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{}
	a.reload()
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Error("转换失败却动了旧文件")
	}
	if a.lib.Cfg != nil && len(a.lib.Cfg.Environments) > 0 {
		t.Error("转换失败不该载入数据")
	}
	if !a.notice.open || !strings.Contains(a.notice.body, "Lost") {
		t.Errorf("应当显示失败原因: %+v", a.notice)
	}
}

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

// 转换失败（或载入失败）时什么都没载入：不能当成「空的、可写的」——新建
// 参数集、存计划、存工作台都会拿空内容去盖还没转换的旧文件（review Critical）。
func TestFailedLoadLeavesOldFilesWritableNowhere(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", dir)
	env := `environments:
  - id: e1
    name: Lost
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1", credentialRef: nope }
`
	sets := "param_sets:\n  - id: s1\n    connect: { username: bob }\n"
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
