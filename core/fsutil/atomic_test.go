package fsutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteAtomicReplacesWhole(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub") // 目录还不存在
	path := filepath.Join(dir, "a.yaml")
	for _, s := range []string{"first, longer content", "second"} {
		if err := WriteAtomic(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "second" {
		t.Fatalf("读回 %q, %v", got, err)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("留下了临时文件 %s", e.Name())
		}
	}
}

func TestWriteAtomicPerm(t *testing.T) {
	dir := t.TempDir()
	for _, perm := range []os.FileMode{0o600, 0o644} {
		path := filepath.Join(dir, perm.String())
		if err := WriteAtomic(path, []byte("x"), perm); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != perm {
			t.Errorf("权限 %v，要 %v", fi.Mode().Perm(), perm)
		}
	}
}
