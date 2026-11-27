package main

import (
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/desktop/theme"
)

func main() {
	ks := creds.NewKeychainStore(creds.KeychainService)
	api := &API{creds: creds.Chain{ks}, keychain: ks}

	a := &app{section: "reports", api: api, mock: newMockState(), conn: newConnState()}
	a.reload()
	// reload 已经把旧位置的东西搬好了；从这里起 mygo 写的文件也落进数据目录。
	useDataDir(a.lib.Dir)
	// 侧栏宽度这类窗口摆法在退出时存、启动时读，和 mygo 自己记窗口位置
	// 尺寸是同一个时机：拖动途中每一帧都写盘没有必要。
	prefsAt := prefsPath()
	a.applyPrefs(loadPrefs(prefsAt))
	mygo.App.OnQuit(func() {
		// 工作台的连接正常下线（发 DISCONNECT，不触发遗嘱），最多等 2 秒，
		// 不让退出卡住。关掉最后一个窗口也走这里：没注册 OnWindowAllClosed，
		// mygo 就直接退出。
		a.conn.shutdown(2 * time.Second)
		if err := savePrefs(prefsAt, a.prefs()); err != nil {
			log.Printf("保存界面偏好失败: %v", err)
		}
	})

	mygo.App.SetMenu(a.buildMenu())

	mygo.App.WhenReady(func() {
		opts := windowOptions()
		opts.Content = ui.View(a.view)
		mygo.NewWindow(opts)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// windowOptions is how this app's window is created, Content aside. It is a
// function so that the choices in it can be asserted on without opening a
// window.
//
// TitleBarHidden：原生标题栏上除了「Buoy」四个字什么都没有，而它下面那条
// 分割线把本该连成一片的「侧栏 + 内容区」横切成两截。藏掉之后窗口按钮浮在
// 侧栏顶上，和「邮件」「访达」一样——这正是 §7.1 指明要参照的形态。
//
// Hidden 而不是 HiddenInset。这里原先是 Inset，理由是「按钮往里收一点，才
// 落在侧栏那条空带的中间」——那个理由只看了窗口模式。Inset 的实现是给窗口
// 挂一个空的 NSToolbar（mygo internal/darwin/window.go 里那几行），而挂了
// 工具栏的窗口，标题栏区域从 28 点变成 50 多点。窗口模式下这条带子是我们
// 自己画的，看不出区别；全屏之后 c.TitleBar() 归零、我们那条带子收起来，
// 可 macOS 鼠标上划划出来的那层覆盖仍然按「标题栏 + 工具栏」的高度下滑，
// 于是全屏时顶上掉下来一条特别宽的条。为了按钮在窗口模式下居中好看一点，
// 换来全屏时一条两倍宽的横幅，不值。
//
// 代价是按钮回到标准位置（更靠左上角），空带也从 50 多点变成 28 点。
// windowControlsBand 的高度本来就取自 c.TitleBar()，自己会跟着变。
//
// TrafficLightPosition：把红绿灯往右下挪，让这一行有 Claude 顶栏那么高
// （mygo 按「按钮上方留多少、下方也留多少」算 c.TitleBar().Height，这里约
// 40 点）。页标题和运行控件都在这一行里（toolbar），28 点的标准高度装不下
// 一排按钮——它们会顶着窗口上沿。这和 HiddenInset 不是一回事：它只挪按钮，
// 不挂 NSToolbar，全屏时划出来的覆盖层还是标准高度。
//
// Title 仍然要有：它是程序坞、窗口菜单和任务切换器里的名字，只是不画在窗口
// 上。隐藏标题栏不等于没有标题。
func windowOptions() mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:           "Buoy",
		Width:           960,
		Height:          640,
		MinWidth:        480,
		MinHeight:       360,
		BackgroundColor: theme.WindowBackground(),
		StateKey:        "main",
		TitleBarStyle:   mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{
			X: trafficLightInset,
			Y: trafficLightInset - 3,
		},
	}
}

// trafficLightInset is how far the close button sits from the window's left
// edge. Its distance from the top is 3 less: the buttons are a little taller
// than wide, so this centers them in a row about 40 points high.
const trafficLightInset = 16
