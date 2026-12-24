// Package fsutil holds the one way the stores write their files.
package fsutil

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ChangedError says the file at Path no longer holds what it was loaded from.
type ChangedError struct{ Path string }

func (e *ChangedError) Error() string {
	return fmt.Sprintf("%s 在别处被改过，先重新载入再存，免得盖掉那边的修改", filepath.Base(e.Path))
}

// Unchanged is nil while the file at path still holds loaded, the bytes it
// was loaded from — or is not there, when loaded is nil. A *ChangedError
// says it does not.
func Unchanged(path string, loaded []byte) error {
	disk, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if there := err == nil; there != (loaded != nil) || !bytes.Equal(disk, loaded) {
		return &ChangedError{Path: path}
	}
	return nil
}

// Replace is WriteAtomic over a file that is Unchanged since it was loaded:
// 数据文件在应用外面也改得到（编辑器、git），整份写回不能盖掉那边的修改。
func Replace(path string, loaded, data []byte, perm os.FileMode) error {
	if err := Unchanged(path, loaded); err != nil {
		return err
	}
	return WriteAtomic(path, data, perm)
}

// WriteAtomic writes data to path through a temporary file in the same
// directory and a rename: a crash halfway leaves the old file whole. The
// temporary file is synced before the rename — without it a power loss
// right after can leave the new name pointing at an empty file. perm is set
// before the rename, so the file is never readable wider than perm (a
// password file at 0600 is never briefly 0644). The directory is made when
// missing.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // 改名成功后它已不在，删不到也无妨
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
