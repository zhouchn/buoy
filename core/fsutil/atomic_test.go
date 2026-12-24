package fsutil

import (
	"errors"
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

func TestReplaceRefusesChangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.yaml")
	disk := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(loaded []byte, what string) {
		t.Helper()
		var changed *ChangedError
		if err := Replace(path, loaded, []byte("new"), 0o644); !errors.As(err, &changed) {
			t.Errorf("%s: err = %v", what, err)
		}
	}
	refused([]byte("old"), "载入后被删掉")
	if err := Replace(path, nil, []byte("old"), 0o644); err != nil {
		t.Fatalf("本来就没有的文件: %v", err)
	}
	refused(nil, "载入时没有，后来有了")
	disk("")
	refused(nil, "后来有了一个空文件")
	disk("edited")
	refused([]byte("old"), "被改过")
	if got, _ := os.ReadFile(path); string(got) != "edited" {
		t.Errorf("被改过的文件变成 %q", got)
	}
	if err := Replace(path, []byte("edited"), []byte("new"), 0o644); err != nil {
		t.Errorf("没变过: %v", err)
	}
}
