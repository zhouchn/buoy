package theme

import "github.com/egoist/mygo/ui"

// ClaudeName is the key of the stock look.
const ClaudeName = "claude"

// init registers the stock look. 它是第一个注册的，因此也是默认的；想换掉
// 整套外观，Register 一个同名 Scheme 覆盖它即可，界面代码一行不用动。
func init() { Register(Claude()) }

// Claude is this app's look: 暖纸底、赤陶橙、几乎看不见的边框、大圆角。
//
// 为什么不是库自带的 LightTheme/DarkTheme：那是一套 zinc 灰加 #2563eb 蓝的
// 通用默认值，谁不换主题都长这样——界面「看起来很原始」说的就是它。
//
// 字体写 system-ui 是有意的，不是偷懒。字体族只决定拉丁字母和数字，汉字一律
// 落到系统回退；而文本引擎按语言区分汉字字形（zh/ja 同字不同形）这件事只在
// 走系统回退时成立。自带一套拉丁字体换来的差异，不值得把多语言的字形选择
// 赌进去——真要换，改这一行，并写成带 system-ui 兜底的回退链。
func Claude() Scheme {
	return Scheme{
		Name:  ClaudeName,
		Label: "Claude",
		Metrics: Metrics{
			Radius:  8,
			Spacing: 5,
			// 0 = 跟随平台的界面字号（macOS 13、其余 14）。写死一个数字会让
			// 另一个平台上的界面要么挤要么散。
			FontSize: 0,
			Font:     "system-ui",
		},
		Light: Palette{
			// 亮色这一套按 L* 排过：页面 97.9、侧栏 93.1、卡片 99.3、控件
			// 98.7，容器两两之间至少差 4，控件靠自己那圈 Border 读出来。
			// 彩度不随明度下降往上涨（最高 8）——上一版是 5→9→14→18，
			// 越深越黄，侧栏整列读成卡其布。
			Background:     ui.Hex("#faf9f5"),
			Chrome:         ui.Hex("#edebe5"),
			Panel:          ui.Hex("#fefdfa"),
			Surface:        ui.Hex("#fdfbf7"),
			SurfaceHover:   ui.Hex("#f4f1ec"),
			SurfacePressed: ui.Hex("#eae7e2"),
			Border:         ui.Hex("#e0ddd8"),
			// 亮色的选区写死，不让它从 Accent 派生：赤陶色透 25% 压在暖底
			// 上出来的是橄榄褐，读成「这一行脏了」，不是「这一行选中了」。
			Selection:     ui.Hex("#f1ddd2"),
			Text:          ui.Hex("#1f1e1d"),
			TextMuted:     ui.Hex("#73706b"),
			Accent:        ui.Hex("#c96442"),
			AccentHover:   ui.Hex("#b45737"),
			AccentPressed: ui.Hex("#9c4a2d"),
			AccentText:    ui.Hex("#ffffff"),
			Danger:        ui.Hex("#bf4332"),
			Warning:       ui.Hex("#b87a2b"),
			Success:       ui.Hex("#4f7a46"),
		},
		Dark: Palette{
			// 暗色的梯级本来就对（11.3 / 15.1 / 19.4 / 23.2，每档约 4），
			// 只补 Chrome：侧栏从 Surface 挪到 15.1 这一档，和控件面差出
			// 4.3，侧栏里的按钮才有得读。其余一个字没改。
			Background:     ui.Hex("#1f1e1d"),
			Chrome:         ui.Hex("#262625"),
			Panel:          ui.Hex("#262625"),
			Surface:        ui.Hex("#302f2d"),
			SurfaceHover:   ui.Hex("#3a3836"),
			SurfacePressed: ui.Hex("#454340"),
			Border:         ui.Hex("#393734"),
			Text:           ui.Hex("#f5f4ef"),
			TextMuted:      ui.Hex("#a39e95"),
			Accent:         ui.Hex("#d97757"),
			AccentHover:    ui.Hex("#e58c6e"),
			AccentPressed:  ui.Hex("#c96442"),
			AccentText:     ui.Hex("#ffffff"),
			Danger:         ui.Hex("#e0695a"),
			Warning:        ui.Hex("#d6a147"),
			Success:        ui.Hex("#7faa6c"),
		},
	}
}
