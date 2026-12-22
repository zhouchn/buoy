package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 侧栏三项平铺：矩阵 → 工作台 → 用例（主界面改版 spec §4.1）。
//
// 测的是渲染出来的几何关系而不是 sidebarItems 的内容：写对了但画错了顺序
// 是实际会发生的失败。
func TestSidebarIsFlatInWorkflowOrder(t *testing.T) {
	want := []string{"矩阵", "工作台", "用例"}

	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 960, 700)

	var prev float32 = -1
	for _, label := range want {
		// Find 按元素树的顺序取第一个，侧栏先于工具栏和内容区构建，
		// 所以取到的是侧栏那一项，不是工具栏或内容区里同名的字。
		it, ok := tt.Find(label)
		if !ok {
			t.Fatalf("侧栏缺少 %q，texts %q", label, tt.Texts())
		}
		if it.X > defaultSidebarWidth {
			t.Fatalf("%q 取到的不是侧栏里那一项: X=%.1f", label, it.X)
		}
		if it.Y <= prev {
			t.Errorf("%q 没有排在上一项之下: Y=%.1f <= %.1f", label, it.Y, prev)
		}
		prev = it.Y
	}

	// 不分组：三项加分组标题，是用标题解释一件一眼就能看清的事。
	for _, head := range []string{"配置", "工具", "结果", "定义"} {
		if r, ok := tt.Find(head); ok && r.X < defaultSidebarWidth {
			t.Errorf("侧栏里出现了分组标题 %q", head)
		}
	}
}

// 原生标题栏藏起来之后（main.go 的 TitleBarStyle），macOS 的红绿灯三颗按钮
// 浮在内容上，不再有一条标题栏把它们和界面隔开。侧栏最上面那一行是第一项
// 导航，不让开就被它们压在底下——点不着，也看不全。
func TestSidebarKeepsClearOfTheWindowControls(t *testing.T) {
	const barHeight float32 = 52
	a := &app{section: "reports", lib: testLibrary(t)}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 960, 640)
	tt.SetTitleBar(ui.TitleBar{Height: barHeight, Left: 78})
	tt.Frame()

	first, ok := tt.Find(sidebarItems[0].label)
	if !ok {
		t.Fatalf("侧栏第一项不见了，texts %q", tt.Texts())
	}
	if first.Y < barHeight {
		t.Errorf("侧栏第一项压在窗口按钮下面: Y=%.1f，按钮占到 %.1f", first.Y, barHeight)
	}
}

// 全屏时（c.TitleBar() 全零）窗口按钮没了，侧栏顶上只留出放侧栏按钮的那一行，
// 不多留：多出来的就是窗口顶上一条谁也解释不了的空白。
func TestFullScreenBandOnlyHoldsTheToggle(t *testing.T) {
	a := &app{section: "reports", lib: testLibrary(t)}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 960, 640)

	toggle, ok := tt.Find(msgHideSidebar())
	if !ok {
		t.Fatalf("没有侧栏按钮，texts %q", tt.Texts())
	}
	first, ok := tt.Find(sidebarItems[0].label)
	if !ok {
		t.Fatalf("侧栏第一项不见了，texts %q", tt.Texts())
	}
	if first.Y < toggle.Y+toggle.H {
		t.Errorf("侧栏第一项压在侧栏按钮上: 第一项 Y=%.1f，按钮下缘 %.1f", first.Y, toggle.Y+toggle.H)
	}
	if first.Y > toggle.Y+toggle.H+30 {
		t.Errorf("侧栏按钮下面多留了一截空白: 第一项 Y=%.1f，按钮下缘 %.1f", first.Y, toggle.Y+toggle.H)
	}
}

// 窗口用隐藏标题栏：标题栏上除了「Buoy」四个字什么都没有，而它下面那条
// 分割线把一个本该连成一片的侧栏 + 内容区切成了两截。
//
// 必须是 Hidden，不是 HiddenInset。Inset 的实现是给窗口挂一个空的 NSToolbar，
// 标题栏区域因此从 28 点涨到 50 多点；窗口模式下看不出来（那条带子是我们自己
// 画的），全屏时却会让 macOS 鼠标上划划出来的覆盖层按双倍高度下滑。这条断言
// 是那个回归的唯一看守：改回 Inset 不会让任何界面测试失败，只会让全屏时顶上
// 掉下来一条特别宽的横幅。
func TestWindowHidesItsTitleBar(t *testing.T) {
	if got := windowOptions().TitleBarStyle; got != mygo.TitleBarHidden {
		t.Errorf("TitleBarStyle = %q，期望 %q", got, mygo.TitleBarHidden)
	}
	// 红绿灯挪下来，顶栏那一行（页标题、运行控件）才有地方和它们并排。
	if p := windowOptions().TrafficLightPosition; p == nil || p.Y <= 0 {
		t.Errorf("TrafficLightPosition = %v，红绿灯留在 28 点的标准标题栏里，顶栏的按钮会顶着窗口上沿", p)
	}
	if windowOptions().Title == "" {
		t.Error("窗口仍要有标题：它是程序坞和窗口菜单里的名字，只是不画在窗口上")
	}
}

// 侧栏下半部分跟着页面走：每一页显示自己的列表，而不是固定某一类对象。
// 能新建的页面，新建是组标题右边的一个 +，不是列表末尾的一项；报告是跑出来
// 的，没有 +。
func TestSectionListFollowsTheSection(t *testing.T) {
	cases := []struct {
		section, title, newLabel, firstItem string
	}{
		{"connect", "所有连接", "新建连接", "新连接"},
		{"cases", "battery.yaml", "新建用例", mockCases[0].Name},
		{"reports", msgReportListTitle(), "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.section, func(t *testing.T) {
			a := &app{lib: testLibrary(t), section: tc.section}
			a.mock = newMockState()
			a.conn = testConnState(t)
			tt := ui.NewTester(a.view, 1100, 700)

			// 下半部分的标题在侧栏里、且在导航之下。「参数集」「计划」「报告」
			// 和导航项同名，Find 取到的是导航那一个，所以按文字顺序数：
			// 同名的要出现两次。
			n := 0
			for _, txt := range tt.Texts() {
				if txt == tc.title {
					n++
				}
			}
			want := 1
			for _, it := range sidebarItems {
				if it.label == tc.title {
					want = 2
				}
			}
			if n < want {
				t.Fatalf("没有列表标题 %q，texts %q", tc.title, tt.Texts())
			}

			// 列表末尾那一行「新建…」不该再有。
			for _, txt := range tt.Texts() {
				if strings.HasPrefix(txt, "新建") && strings.HasSuffix(txt, "…") {
					t.Errorf("还有列表末尾的新建行 %q", txt)
				}
			}

			plus, ok := tt.Find(tc.newLabel)
			if tc.newLabel == "" {
				for _, txt := range tt.Texts() {
					if strings.HasPrefix(txt, "新建") {
						t.Errorf("报告页不该有新建，却有 %q", txt)
					}
				}
				return
			}
			if !ok {
				t.Fatalf("缺少 + %q; texts %q", tc.newLabel, tt.Texts())
			}
			// + 在导航之下（导航最后一行是「用例」），在侧栏的右半边，
			// 在列表第一项之上——就是标题那一行。
			nav, _ := tt.Find(sidebarItems[len(sidebarItems)-1].label)
			if plus.Y < nav.Y+nav.H {
				t.Errorf("+ 不在导航之下: + %v, 导航末项 %v", plus, nav)
			}
			if plus.X < a.sidebarW()/2 {
				t.Errorf("+ 不在侧栏右端: %v, 侧栏宽 %.0f", plus, a.sidebarW())
			}
			if tc.firstItem != "" {
				first, ok := tt.Find(tc.firstItem)
				if !ok {
					t.Fatalf("没有列表项 %q", tc.firstItem)
				}
				if plus.Y+plus.H > first.Y {
					t.Errorf("+ 不在第一项之上: + %v, %q %v", plus, tc.firstItem, first)
				}
			}
		})
	}
}

// + 是动作不是条目：点了之后原来选中的那一项仍然选中。
func TestNewButtonDoesNotChangeSelection(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "cases"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	before := a.mock.caseSel
	tt := ui.NewTester(a.view, 1100, 700)
	if err := tt.Click("新建用例"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mock.caseSel != before {
		t.Errorf("点了 + 之后选中变成了 %q，want %q", a.mock.caseSel, before)
	}
}

// 侧栏可以藏起来，藏起来以后工具栏左端的按钮能把它找回来。
func TestSidebarCanBeHiddenAndShown(t *testing.T) {
	a := &app{lib: testLibrary(t), section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	tt := ui.NewTester(a.view, 1100, 700)

	if err := tt.Click(msgHideSidebar()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.sidebarHidden {
		t.Fatal("点了隐藏，侧栏仍在")
	}
	if _, ok := tt.Find("参数集"); ok {
		t.Errorf("侧栏藏了，导航项还在; texts %q", tt.Texts())
	}

	if err := tt.Click(msgShowSidebar()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sidebarHidden {
		t.Error("点了显示，侧栏没有回来")
	}
}

// 侧栏按钮的位置照 Claude：非全屏时紧挨在窗口按钮右边、和它们在同一行，
// 全屏时在窗口左上角；侧栏开着关着都是同一个位置。侧栏藏起来以后，工具栏
// 的第一个控件要让开它。
func TestSidebarToggleSitsBesideTheWindowControls(t *testing.T) {
	const left, height float32 = 78, 28
	for _, tc := range []struct {
		name   string
		bar    ui.TitleBar
		hidden bool
	}{
		{"窗口·侧栏开", ui.TitleBar{Height: height, Left: left}, false},
		{"窗口·侧栏关", ui.TitleBar{Height: height, Left: left}, true},
		{"全屏·侧栏开", ui.TitleBar{}, false},
		{"全屏·侧栏关", ui.TitleBar{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{lib: testLibrary(t), section: "reports", sidebarHidden: tc.hidden}
			a.mock = newMockState()
			a.conn = testConnState(t)
			tt := ui.NewTester(a.view, 1100, 700)
			tt.SetTitleBar(tc.bar)
			tt.Frame()

			label := msgHideSidebar()
			if tc.hidden {
				label = msgShowSidebar()
			}
			b, ok := tt.Find(label)
			if !ok {
				t.Fatalf("没有侧栏按钮; texts %q", tt.Texts())
			}
			if tc.bar.Height > 0 {
				if b.X < left || b.X > left+16 {
					t.Errorf("没有紧挨在窗口按钮右边: X=%.1f（窗口按钮到 %.1f）", b.X, left)
				}
				if b.Y < 0 || b.Y+b.H > height {
					t.Errorf("不在窗口按钮那一行里: Y=%.1f..%.1f（标题栏高 %.1f）", b.Y, b.Y+b.H, height)
				}
			} else if b.X > 16 || b.Y > 16 {
				t.Errorf("全屏时不在左上角: (%.1f, %.1f)", b.X, b.Y)
			}

			if tc.hidden {
				first, ok := tt.Find(msgPlanLabel())
				if !ok {
					t.Fatalf("工具栏没有计划; texts %q", tt.Texts())
				}
				if first.X < b.X+b.W {
					t.Errorf("工具栏第一个控件压在侧栏按钮上: X=%.1f < %.1f", first.X, b.X+b.W)
				}
			}
		})
	}
}

// 重新载入不改变侧栏藏没藏：那是窗口的样子，不是数据。
func TestReloadKeepsSidebarHidden(t *testing.T) {
	t.Setenv("BUOY_DATA_DIR", t.TempDir())
	a := &app{sidebarHidden: true}
	a.reload()
	if !a.sidebarHidden {
		t.Error("重新载入把藏起来的侧栏又显示出来了")
	}
}

// 在侧栏里选一条保存的连接，表单就换成那条连接。
func TestChoosingASavedConnectionFillsTheForm(t *testing.T) {
	a := &app{section: "connect"}
	a.mock = newMockState()
	a.conn, a.lib = testConnFixture(t)
	tt := ui.NewTester(a.view, 1100, 700)
	if err := tt.Click("预发 欧洲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if f := a.conn.cur().form; f.Client != "cl-scratch" || f.Endpoint != a.conn.saved[1].Endpoint {
		t.Errorf("表单没换: client=%q endpoint=%q", f.Client, f.Endpoint)
	}
	if !tt.HasText("预发客户端") {
		t.Errorf("表单上不是这条连接的客户端; texts %q", tt.Texts())
	}
}

func TestSidebarHasThreeMainItems(t *testing.T) {
	var got []string
	for _, it := range sidebarItems {
		got = append(got, it.id+":"+it.label)
	}
	if strings.Join(got, ",") != "reports:矩阵,connect:工作台,cases:用例,catalog:连接信息" {
		t.Fatalf("sidebarItems = %v", got)
	}
}

// 「旧页面」组已经没有了（第 4 期删掉最后一页「计划」）：任何一页的侧栏都只有三项导航。
func TestSidebarHasNoLegacyGroup(t *testing.T) {
	for _, sec := range []string{"reports", "connect", "cases"} {
		a := &app{lib: testLibrary(t), section: sec}
		a.mock = newMockState()
		a.conn = testConnState(t)
		tt := ui.NewTester(a.view, 1100, 700)
		if tt.HasText("旧页面") {
			t.Errorf("[%s] 还有「旧页面」组: %q", sec, tt.Texts())
		}
	}
}

// 「环境」「参数集」两页已并进矩阵：任何入口都落到矩阵 + 抽屉 / 参数视图（第 2 期）。
func TestNoPathLeadsToRemovedPages(t *testing.T) {
	for _, it := range sidebarItems {
		if it.id == "envs" || it.id == "paramsets" || it.id == "plans" {
			t.Errorf("侧栏还有已删的页 %q", it.id)
		}
	}
}
