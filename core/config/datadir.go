package config

import (
	"os"
	"path/filepath"
	"runtime"
)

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
