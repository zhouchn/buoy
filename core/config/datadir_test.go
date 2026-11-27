package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDataDirOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BUOY_DATA_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不走 XDG")
	}
	if got, want := DataDir(), filepath.Join(home, ".config", "buoy"); got != want {
		t.Errorf("默认 = %q, want %q", got, want)
	}
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got := DataDir(); got != filepath.Join("/xdg", "buoy") {
		t.Errorf("XDG = %q", got)
	}
	t.Setenv("BUOY_DATA_DIR", "/explicit")
	if got := DataDir(); got != "/explicit" {
		t.Errorf("BUOY_DATA_DIR = %q", got)
	}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 新目录还没有数据、旧目录有：数据和界面状态都搬过去，搬空的旧目录删掉。
func TestMoveLegacyDataMovesEverything(t *testing.T) {
	root := t.TempDir()
	legacy, dir := filepath.Join(root, "old"), filepath.Join(root, "new")
	write(t, filepath.Join(legacy, EnvironmentsFile), "environments: []\n")
	write(t, filepath.Join(legacy, "suites", "a.yaml"), "name: a\n")
	write(t, filepath.Join(legacy, "window-state.json"), "{}")

	notes := moveLegacyData(dir, legacy)
	if len(notes) != 1 || !strings.Contains(notes[0], legacy) {
		t.Fatalf("应有一条说明搬家的提示, got %v", notes)
	}
	for _, p := range []string{EnvironmentsFile, filepath.Join("suites", "a.yaml"), "window-state.json"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("%s 应搬到新目录: %v", p, err)
		}
	}
	if _, err := os.Stat(legacy); err == nil {
		t.Error("搬空的旧目录应删掉")
	}

	// 再启动一次：什么都不做，也不再提示。
	if notes := moveLegacyData(dir, legacy); len(notes) != 0 {
		t.Errorf("搬过之后不该再提示, got %v", notes)
	}
}

// 数据已经搬过、旧目录只剩界面状态（上一版只搬数据）：界面状态也搬过去，
// 新目录里已有的同名文件不覆盖。
func TestMoveLegacyStateAfterData(t *testing.T) {
	root := t.TempDir()
	legacy, dir := filepath.Join(root, "old"), filepath.Join(root, "new")
	write(t, filepath.Join(dir, EnvironmentsFile), "new")
	write(t, filepath.Join(legacy, "window-state.json"), "old-state")
	write(t, filepath.Join(legacy, "ui-prefs.json"), "old-prefs")
	write(t, filepath.Join(dir, "ui-prefs.json"), "new-prefs")

	moveLegacyData(dir, legacy)
	if b, _ := os.ReadFile(filepath.Join(dir, "window-state.json")); string(b) != "old-state" {
		t.Error("窗口状态应搬到新目录")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "ui-prefs.json")); string(b) != "new-prefs" {
		t.Error("新目录已有的不该被覆盖")
	}
	if _, err := os.Stat(filepath.Join(legacy, "ui-prefs.json")); err != nil {
		t.Error("没搬的留在旧目录，旧目录不删")
	}
}

// 两边都有数据：用新的，提示旧的还在，不合并、不删。
func TestMoveLegacyDataLeavesBothWhenNewHasData(t *testing.T) {
	root := t.TempDir()
	legacy, dir := filepath.Join(root, "old"), filepath.Join(root, "new")
	write(t, filepath.Join(legacy, EnvironmentsFile), "old")
	write(t, filepath.Join(dir, "paramsets.yaml"), "new")

	notes := moveLegacyData(dir, legacy)
	if len(notes) != 1 || !strings.Contains(notes[0], legacy) {
		t.Fatalf("应提示旧目录还有数据, got %v", notes)
	}
	if b, _ := os.ReadFile(filepath.Join(legacy, EnvironmentsFile)); string(b) != "old" {
		t.Error("旧目录不该被动")
	}
	if _, err := os.Stat(filepath.Join(dir, EnvironmentsFile)); err == nil {
		t.Error("不该合并进新目录")
	}
}

func TestMoveLegacyDataNothingToDo(t *testing.T) {
	root := t.TempDir()
	if notes := moveLegacyData(filepath.Join(root, "new"), filepath.Join(root, "old")); len(notes) != 0 {
		t.Errorf("没有旧目录时不提示, got %v", notes)
	}
	if notes := moveLegacyData(filepath.Join(root, "new"), ""); len(notes) != 0 {
		t.Errorf("没有旧位置时不提示, got %v", notes)
	}
}
