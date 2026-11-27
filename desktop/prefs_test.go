package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 拖动侧栏和内容区之间的分隔线就能改侧栏宽度；拖过头停在范围边上，
// 不会把侧栏拖成一条读不出字的窄缝，也不会让它吃掉内容区。
func TestSidebarWidthIsDraggableAndClamped(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 600)

	drag := func(from, to float32) {
		tt.Press(from, 300)
		tt.Move((from+to)/2, 300)
		tt.Move(to, 300)
		tt.Release(to, 300)
		tt.Frame()
	}

	drag(defaultSidebarWidth, 280)
	if a.sidebarWidth != 280 {
		t.Fatalf("拖到 280 之后宽度 = %.1f", a.sidebarWidth)
	}
	drag(280, 60)
	if a.sidebarWidth != minSidebarWidth {
		t.Errorf("往左拖过头，宽度 = %.1f，want %.1f", a.sidebarWidth, minSidebarWidth)
	}
	drag(minSidebarWidth, 900)
	if a.sidebarWidth != maxSidebarWidth {
		t.Errorf("往右拖过头，宽度 = %.1f，want %.1f", a.sidebarWidth, maxSidebarWidth)
	}
}

// 侧栏藏起来再显示，回到藏之前的宽度；内容区也跟着从那个位置开始。
func TestHidingTheSidebarKeepsItsWidth(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "reports", sidebarWidth: 280}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 600)

	a.toggleSidebar()
	tt.Frame()
	a.toggleSidebar()
	tt.Frame()

	if a.sidebarWidth != 280 {
		t.Errorf("藏了又显示，宽度 = %.1f，want 280", a.sidebarWidth)
	}
	// 「计划」「参数集」二字 Find 取到的都是侧栏导航那一项，所以找工具栏
	// 上只出现一次的「跑一轮」。
	run, ok := tt.Find(msgStartRun())
	if !ok || run.X < 280 {
		t.Errorf("内容区没有从 280 开始: 跑一轮 X=%.1f", run.X)
	}
}

// 重新载入不改侧栏宽度：那是窗口的样子，不是数据。
func TestReloadKeepsSidebarWidth(t *testing.T) {
	t.Setenv("BUOY_DATA_DIR", t.TempDir())
	a := &app{sidebarWidth: 280}
	a.reload()
	if a.sidebarWidth != 280 {
		t.Errorf("重新载入之后宽度 = %.1f，want 280", a.sidebarWidth)
	}
}

// 宽度存下来、下次启动读回来是同一个数。
func TestPrefsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", prefsFile)
	a := &app{sidebarWidth: 260}
	if err := savePrefs(path, a.prefs()); err != nil {
		t.Fatal(err)
	}
	b := &app{}
	b.applyPrefs(loadPrefs(path))
	if b.sidebarWidth != 260 {
		t.Errorf("读回来的宽度 = %.1f，want 260", b.sidebarWidth)
	}
}

// 偏好文件缺了、坏了、存的数超出范围，都落回能用的宽度，而不是打不开应用
// 或者开出一条窄缝。
func TestBadPrefsFallBackToUsableWidth(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, body string
		want       float32
	}{
		{"缺文件", "", defaultSidebarWidth},
		{"坏 JSON", "{not json", defaultSidebarWidth},
		{"太窄", `{"sidebarWidth": 10}`, minSidebarWidth},
		{"太宽", `{"sidebarWidth": 5000}`, maxSidebarWidth},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".json")
			if tc.body != "" {
				if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			a := &app{}
			a.applyPrefs(loadPrefs(path))
			if a.sidebarWidth != tc.want {
				t.Errorf("宽度 = %.1f，want %.1f", a.sidebarWidth, tc.want)
			}
		})
	}
}
