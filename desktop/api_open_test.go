package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 坏掉的 targets.yaml 是「工作区有问题」最常见的形状，而目录选择器一落地，
// 它就从「只有凭证刷新路径能碰到」变成一键可达。此时视图里的每个切片都必须
// 非 nil：序列化成 JSON null 的切片会让前端在 for...of 上卸载整棵树。
func TestOpenBrokenWorkspaceStillReturnsUsableView(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), "targets: [: this is not yaml\n")

	api := &API{}
	view := api.Open(dir)

	if len(view.Warnings) == 0 {
		t.Fatal("坏掉的 targets.yaml 没有产生任何告警")
	}
	if view.Targets == nil {
		t.Error("Targets 为 nil，会序列化成 JSON null")
	}
	if view.Suites == nil {
		t.Error("Suites 为 nil，会序列化成 JSON null")
	}
	if view.Cases == nil {
		t.Error("Cases 为 nil，会序列化成 JSON null")
	}
	if view.Dir != dir {
		t.Errorf("Dir = %q, want %q", view.Dir, dir)
	}
}

// 一次失败的打开不能留下一个仍然上膛的旧工作区：界面显示新名字，Run 却打到
// 上一个工作区的目标上。
func TestFailedOpenClearsPreviousWorkspace(t *testing.T) {
	good := t.TempDir()
	writeFile(t, filepath.Join(good, "targets.yaml"), `
targets:
  - id: dock-1
    broker:
      host: b.local
      port: 1883
      protocol: "5"
`)
	api := &API{}
	if view := api.Open(good); len(view.Targets) != 1 {
		t.Fatalf("前置条件不成立：target 数 = %d", len(view.Targets))
	}

	bad := t.TempDir()
	writeFile(t, filepath.Join(bad, "targets.yaml"), "targets: [: nope\n")
	api.Open(bad)

	err := api.Run([]string{"any"}, []string{"dock-1"}, nil, false)
	if err == nil {
		t.Fatal("打开失败之后 Run 仍然被接受——旧工作区还在")
	}
	if !strings.Contains(err.Error(), msgNoWorkspace()) {
		t.Errorf("err = %v, want %q", err, msgNoWorkspace())
	}
}

// 目录选择器是应用的入口：没有它，workspace 永远是 null，第一屏之后不可达。
func TestPickWorkspaceReturnsChosenDirectory(t *testing.T) {
	dir := t.TempDir()
	api := &API{pickDir: func() ([]string, error) { return []string{dir}, nil }}

	got, err := api.PickWorkspace()
	if err != nil {
		t.Fatalf("PickWorkspace: %v", err)
	}
	if got != dir {
		t.Errorf("PickWorkspace = %q, want %q", got, dir)
	}
}

func TestPickWorkspaceCancelledReturnsEmpty(t *testing.T) {
	api := &API{pickDir: func() ([]string, error) { return nil, nil }}

	got, err := api.PickWorkspace()
	if err != nil {
		t.Fatalf("取消不是错误，却返回了 %v", err)
	}
	if got != "" {
		t.Errorf("PickWorkspace = %q, want \"\"", got)
	}
}

func TestPickWorkspaceReportsDialogFailure(t *testing.T) {
	api := &API{pickDir: func() ([]string, error) { return nil, errors.New("no display") }}

	_, err := api.PickWorkspace()
	if err == nil {
		t.Fatal("选择器失败没有报错")
	}
	if !strings.Contains(err.Error(), msgPickWorkspaceFailed()) {
		t.Errorf("err = %v, want 包含 %q", err, msgPickWorkspaceFailed())
	}
}

// 选中的目录能被 Open 直接接受，并进入最近打开列表——这是 C0 的完整路径。
func TestPickThenOpenLandsInRecent(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "suites"), 0o755); err != nil {
		t.Fatal(err)
	}
	api := &API{pickDir: func() ([]string, error) { return []string{dir}, nil }}

	picked, err := api.PickWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	api.Open(picked)

	recent := api.Recent()
	if len(recent) == 0 || recent[0] != dir {
		t.Errorf("recent = %v, want 首位是 %q", recent, dir)
	}
}
