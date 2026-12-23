package config

import (
	"os"
	"path/filepath"
	"runtime"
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
