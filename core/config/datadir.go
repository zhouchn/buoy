package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

func msgMovedLegacyData(from, to string) string {
	return fmt.Sprintf("数据已从 %s 搬到 %s", from, to)
}

func msgLegacyDataLeft(from string) string {
	return fmt.Sprintf("旧数据目录 %s 里还有数据，现在用的是新目录；确认不需要后可以删掉它", from)
}

func msgMoveLegacyFailed(from, to string, err error) string {
	return fmt.Sprintf("把数据从 %s 搬到 %s 失败: %v", from, to, err)
}

// CredentialsFile is the file in the data directory that keeps passwords
// (spec §7.12), apart from everything that is shown or shared.
const CredentialsFile = "credentials.yaml"

// dataEntries are the files and directories in a data directory that are
// Buoy's data, which move all at once (moveLegacyData). Everything else the
// app keeps there — window state, preferences — is not data but lives in
// the same directory all the same: every file Buoy writes that is not part
// of its installation goes in it.
var dataEntries = []string{
	EnvironmentsFile, legacyTargetsFile, EndpointsFile, ClientsFile, WorkbenchFile,
	"paramsets.yaml", "plans.yaml", "master.key", "connections.yaml",
	CredentialsFile, "suites",
}

// DataDir is where Buoy keeps its data, the same for the desktop app and the
// command line (spec §7.12): $BUOY_DATA_DIR, else $XDG_CONFIG_HOME/buoy, else
// ~/.config/buoy. Windows has no XDG and uses %AppData%\buoy.
func DataDir() string {
	if d := os.Getenv("BUOY_DATA_DIR"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		if base, err := os.UserConfigDir(); err == nil {
			return filepath.Join(base, "buoy")
		}
		return "buoy-data"
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "buoy")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		// 拿不到家目录时退回当前目录，而不是让程序起不来。
		return "buoy-data"
	}
	return filepath.Join(home, ".config", "buoy")
}

// legacyDataDir is where the desktop app kept its data before 2026-11-25:
// os.UserConfigDir()/Buoy (on macOS ~/Library/Application Support/Buoy). ""
// where there is none, or where it is the same directory as the new one
// (Windows: the names differ only in case).
func legacyDataDir() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "Buoy")
}

// OpenDataDir is DataDir, after moving the data left in the old location
// into it if it has none yet. The notes say what was done, or what was left
// alone, for the caller to show; a failed move is a note, not an error, and
// the old directory is then used as it is so nothing seems to have vanished.
//
// $BUOY_DATA_DIR 是有人点名要的位置，不搬。
func OpenDataDir() (string, []string) {
	dir := DataDir()
	if os.Getenv("BUOY_DATA_DIR") != "" {
		return dir, nil
	}
	legacy := legacyDataDir()
	notes := moveLegacyData(dir, legacy)
	if len(notes) > 0 && !hasData(dir) {
		return legacy, notes // 搬失败：先用着旧的
	}
	return dir, notes
}

// moveLegacyData moves what the old location holds into dir. Buoy's data
// moves all at once, and only while dir has none: with data in both it
// moves nothing and says the old one is still there — 合并两份数据猜不对谁
// 该赢，删也轮不到这里. Everything else there (the desktop framework's
// window state and the like) moves file by file, where dir does not have it
// yet. The old directory goes once it is empty.
func moveLegacyData(dir, legacy string) []string {
	if legacy == "" || filepath.Clean(legacy) == filepath.Clean(dir) {
		return nil
	}
	if _, err := os.Stat(legacy); err != nil {
		return nil
	}
	var notes []string
	if hasData(legacy) {
		if hasData(dir) {
			notes = append(notes, msgLegacyDataLeft(legacy))
		} else {
			if err := moveEntries(dir, legacy, dataEntries); err != nil {
				return []string{msgMoveLegacyFailed(legacy, dir, err)}
			}
			notes = append(notes, msgMovedLegacyData(legacy, dir))
		}
	}
	var rest []string
	entries, _ := os.ReadDir(legacy)
	for _, e := range entries {
		if slices.Contains(dataEntries, e.Name()) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, e.Name())); err == nil {
			continue // 新目录已有的不覆盖
		}
		rest = append(rest, e.Name())
	}
	if err := moveEntries(dir, legacy, rest); err != nil {
		notes = append(notes, msgMoveLegacyFailed(legacy, dir, err))
	}
	_ = os.Remove(legacy) // 只删得掉空目录
	return notes
}

// moveEntries moves the named entries of from that exist into dir.
func moveEntries(dir, from string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range names {
		src := filepath.Join(from, name)
		if _, err := os.Lstat(src); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Rename(src, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// hasData reports whether dir holds any of Buoy's data entries.
func hasData(dir string) bool {
	for _, name := range dataEntries {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}
