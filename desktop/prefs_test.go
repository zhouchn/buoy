package main

import (
	"reflect"

	"github.com/egoist/mygo"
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
	// 「计划」二字 Find 取到的都是侧栏导航那一项，所以找工具栏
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

// 侧栏宽度、客户端的分组方式和 mygo 交来的窗口位置存进同一个 ui.json：哪一边先写都不会把
// 另一边冲掉，下次启动都读得回来。
func TestPrefsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", prefsFile)
	s := openPrefs(path)
	win := map[string]mygo.WindowState{"main": {X: 263, Y: 123, Width: 960, Height: 640}}
	if err := s.SaveWindowStates(win); err != nil {
		t.Fatal(err)
	}
	a := &app{sidebarWidth: 260}
	a.catalog.groupKey, a.catalog.flat = "stage", true
	if err := s.save(a.currentPrefs()); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWindowStates(win); err != nil {
		t.Fatal(err)
	}

	r := openPrefs(path)
	b := &app{}
	b.applyPrefs(r.prefs())
	if b.sidebarWidth != 260 {
		t.Errorf("读回来的宽度 = %.1f，want 260", b.sidebarWidth)
	}
	if b.catalog.groupKey != "stage" || !b.catalog.flat {
		t.Errorf("读回来的分组 = %q、不分组 %v，want stage、true", b.catalog.groupKey, b.catalog.flat)
	}
	got, err := r.LoadWindowStates()
	if err != nil || !reflect.DeepEqual(got, win) {
		t.Errorf("读回来的窗口 = %v, %v，want %v", got, err, win)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("目录里应只有 %s，得到 %v", prefsFile, entries)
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
			a.applyPrefs(openPrefs(path).prefs())
			if a.sidebarWidth != tc.want {
				t.Errorf("宽度 = %.1f，want %.1f", a.sidebarWidth, tc.want)
			}
		})
	}
}
