package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// 菜单里的工作区条目要短到能一眼扫过，且以文件夹名开头——最近打开的几个
// 路径往往前半截完全一样，完整路径读起来要从中间找不同。

func TestMenuLabelShortensThePath(t *testing.T) {
	for _, d := range []string{
		"/Users/morn/Documents/Claude/Scheduled",
		"/Users/morn/SideProjects/buoy",
		"/tmp/ws",
		"/ws",
		"ws",
	} {
		got := menuLabelForDir(d)
		if len(got) > 48 {
			t.Errorf("%s → %q 太长，菜单里扫不动", d, got)
		}
		if !strings.HasPrefix(got, filepath.Base(d)) {
			t.Errorf("%s → %q 应当以文件夹名开头", d, got)
		}
	}
}
