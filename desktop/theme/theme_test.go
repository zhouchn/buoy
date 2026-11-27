package theme

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 默认配色必须是 Claude 那一套。这条看着像废话，但它守的是「有人 Register
// 了第二套配色、顺手把它写成默认」这件事：默认换掉之后整个应用换皮，而没有
// 任何一个界面测试会失败。
func TestClaudeIsTheDefaultScheme(t *testing.T) {
	if got := Chosen(); got != ClaudeName {
		t.Errorf("默认配色是 %q，应为 %q", got, ClaudeName)
	}
}

// 字阶必须是严格递增的四档。派生公式写错（比如把倍数写反）不会让任何界面
// 代码编译失败，只会让标题比正文小。
func TestTypeScaleIsStrictlyIncreasing(t *testing.T) {
	s := For(false, ui.Preferences{}).Text
	if !(s.Meta < s.Body && s.Body < s.Title && s.Title < s.Display) {
		t.Errorf("字阶没有递增: %+v", s)
	}
	if s.Meta <= 0 {
		t.Errorf("最小一档不是正数: %v", s.Meta)
	}
}

// 「放大文字」要照样生效。换成自定义主题就等于把库自带的跟随行为退订了，
// 而退订它的代价由看不清小字的人承担——这条测试是那份代价的唯一看守。
func TestTextScaleFollowsTheDesktop(t *testing.T) {
	base := For(false, ui.Preferences{}).Text
	big := For(false, ui.Preferences{TextScale: 1.5}).Text
	if big.Body <= base.Body {
		t.Errorf("放大文字没有生效: %v -> %v", base.Body, big.Body)
	}
	// 四档要一起放大，否则放大之后它们会挤成两档。
	if big.Meta <= base.Meta || big.Display <= base.Display {
		t.Errorf("字阶没有整体放大: %+v -> %+v", base, big)
	}
}

// 「提高对比度」同样要跟随。
func TestHighContrastFollowsTheDesktop(t *testing.T) {
	base := For(false, ui.Preferences{}).UI
	hc := For(false, ui.Preferences{HighContrast: true}).UI
	if hc.TextMuted == base.TextMuted {
		t.Error("提高对比度没有让次要文字变深")
	}
	if hc.Focus.A != 255 {
		t.Errorf("提高对比度没有让焦点环变实: A=%d", hc.Focus.A)
	}
}

// 待定格子的颜色不许等于任何一个有结论的颜色，尤其不许等于通过色。
// 这条和 matrix.go 里那条是一对：那边守的是「哪个状态走哪个槽位」，
// 这边守的是「这些槽位本身不能撞色」。
func TestPendingNeverSharesAVerdictColor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		s := For(dark, ui.Preferences{}).Status
		for name, c := range map[string]ui.Color{
			"Pass": s.Pass, "Fail": s.Fail, "Timeout": s.Timeout,
			"Error": s.Error, "Blocked": s.Blocked, "Skipped": s.Skipped,
		} {
			if c == s.Pending {
				t.Errorf("dark=%v: 待定色和 %s 撞色", dark, name)
			}
		}
		if s.Fail == s.Error {
			t.Errorf("dark=%v: 「失败」和「错误」同色，二者不是一回事", dark)
		}
	}
}

// 明暗两套都要给齐。漏掉暗色里的一个颜色，得到的是零值——透明，画出来是
// 一个看不见的控件，而不是一个编译错误。
func TestBothAppearancesAreFullyDefined(t *testing.T) {
	for _, dark := range []bool{false, true} {
		u := For(dark, ui.Preferences{}).UI
		for name, c := range map[string]ui.Color{
			"Background": u.Background, "Surface": u.Surface, "Border": u.Border,
			"Text": u.Text, "TextMuted": u.TextMuted, "Accent": u.Accent,
			"AccentText": u.AccentText, "Danger": u.Danger, "Warning": u.Warning,
			"Success": u.Success, "Selection": u.Selection, "Focus": u.Focus,
		} {
			if c.A == 0 {
				t.Errorf("dark=%v: %s 是透明的（多半是漏填）", dark, name)
			}
		}
		if u.Dark != dark {
			t.Errorf("dark=%v: 主题的 Dark 标记是 %v", dark, u.Dark)
		}
		if u.Background == u.Text {
			t.Errorf("dark=%v: 正文色和背景色相同，什么都看不见", dark)
		}
	}
}

// 注册一套新配色、切过去、再切回来：这是「对扩展开放」那句话的可执行版本。
// 它顺带守住缓存——换了配色还返回上一套的 token，是最容易写出的那个 bug。
func TestRegisterAndUseAnotherScheme(t *testing.T) {
	t.Cleanup(func() {
		if err := Use(ClaudeName); err != nil {
			t.Fatal(err)
		}
	})
	Register(Scheme{
		Name:    "test-only",
		Label:   "测试用",
		Metrics: Metrics{Radius: 2, Spacing: 3, FontSize: 20},
		Light:   Palette{Background: ui.Hex("#010203"), Text: ui.Hex("#fefefe"), Accent: ui.Hex("#00ff00")},
		Dark:    Palette{Background: ui.Hex("#000000"), Text: ui.Hex("#ffffff"), Accent: ui.Hex("#00ff00")},
	})
	before := For(false, ui.Preferences{}).UI.Background
	if err := Use("test-only"); err != nil {
		t.Fatal(err)
	}
	got := For(false, ui.Preferences{})
	if got.UI.Background == before {
		t.Error("换了配色，拿到的还是上一套的颜色（缓存没按配色分键？）")
	}
	if got.UI.Background != ui.Hex("#010203") {
		t.Errorf("背景色是 %+v，不是注册时给的那个", got.UI.Background)
	}
	if got.Text.Body != 20 {
		t.Errorf("字号是 %v，不是注册时给的 20", got.Text.Body)
	}
	// Panel 没给：它要退到 Surface，而不是留成透明。
	if got.Panel.A == 0 && got.UI.Surface.A != 0 {
		t.Error("没给 Panel 时没有退回 Surface")
	}
}

// 拼错的名字必须报错，不许悄悄退回默认——那是最难发现的一种 bug。
func TestUseRejectsAnUnknownName(t *testing.T) {
	if err := Use("没有这套"); err == nil {
		t.Fatal("切到一个不存在的配色竟然成功了")
	}
	if Chosen() != ClaudeName {
		t.Errorf("失败的切换改动了当前配色: %q", Chosen())
	}
}

// 开窗底色和主题背景必须是同一处算出来的，否则开窗头几十毫秒会闪一块异色。
func TestWindowBackgroundMatchesTheTheme(t *testing.T) {
	got := WindowBackground()
	light := hex(For(false, ui.Preferences{}).UI.Background)
	dark := hex(For(true, ui.Preferences{}).UI.Background)
	if !strings.Contains(got, light) || !strings.Contains(got, dark) {
		t.Errorf("开窗底色 %q 不含主题的 %s / %s", got, light, dark)
	}
}

// lstar is CIE L*, 「人眼看到的明暗」。两块底色差得开不开，差的是 L*，不是
// 十六进制看着差多少：#faf9f5 和 #f2f0e9 的十六进制差了 8，L* 只差 3，谁也
// 看不出那是两层。
func lstar(c ui.Color) float64 {
	lin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	y := 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
	if y > 0.008856 {
		return 116*math.Cbrt(y) - 16
	}
	return 116*(7.787*y+16.0/116) - 16
}

// chroma is how far a color is from grey, 0 为中性。
func chroma(c ui.Color) int {
	hi := max(c.R, max(c.G, c.B))
	lo := min(c.R, min(c.G, c.B))
	return int(hi) - int(lo)
}

// 一块底色铺在另一块上，边界要么靠明暗差读出来（L* 至少差 4），要么靠一条
// 边线读出来（那条线和两边都差出 4）。两样都没有，就是上一版连接页的样子：
// 横幅、卡片、输入框各有各的底色，加起来只差 3 个 L*，糊成一块米色，只能靠
// 圆角认边。
//
// 控件（Surface）走的是「靠线」那一路：它比容器亮，自己带一圈 Border，所以
// 同一个值在近白的卡片上和在侧栏上都读成「浮起来的控件」。这也是为什么侧栏
// 不能再和控件共用 Surface——见 Palette.Chrome。
func TestLayersStepFarEnoughApart(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tok := For(dark, ui.Preferences{})
		p := tok.UI
		name := map[bool]string{false: "亮色", true: "暗色"}[dark]
		pairs := []struct {
			what string
			a, b ui.Color
		}{
			{"页面 / 卡片", p.Background, tok.Panel},
			{"页面 / 侧栏", p.Background, tok.Chrome},
			{"侧栏 / 控件", tok.Chrome, p.Surface},
			{"卡片 / 控件", tok.Panel, p.Surface},
		}
		for _, pr := range pairs {
			byFill := math.Abs(lstar(pr.a) - lstar(pr.b))
			byLine := math.Min(
				math.Abs(lstar(p.Border)-lstar(pr.a)),
				math.Abs(lstar(p.Border)-lstar(pr.b)),
			)
			if byFill < 4 && byLine < 4 {
				t.Errorf("%s %s 分不开: 明暗差 %.1f，边线也只差 %.1f（要有一样到 4）",
					name, pr.what, byFill, byLine)
			}
		}
		// 侧栏和页面之间还隔着 ui.Split 的那道缝，所以上面那一对即便只是
		// 擦着线过也还读得出来；但它不能倒过来——侧栏比页面亮，窗口就成了
		// 「亮边框套暗内容」。
		if dark == (lstar(tok.Chrome) < lstar(p.Background)) {
			t.Errorf("%s 侧栏和页面的明暗反了: 侧栏 L*=%.1f，页面 L*=%.1f",
				name, lstar(tok.Chrome), lstar(p.Background))
		}
	}
}

// 暖色底越压越黄，是上一版亮色最显眼的毛病：彩度 5 → 9 → 14 → 18，到侧栏那
// 一档已经是卡其布，而不是暖纸。深的那一档彩度不该比页面高出多少，更不该
// 一路涨上去。
func TestDarkerLayersDoNotGetMoreSaturated(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tok := For(dark, ui.Preferences{})
		p := tok.UI
		name := map[bool]string{false: "亮色", true: "暗色"}[dark]
		base := chroma(p.Background)
		for _, l := range []struct {
			what string
			c    ui.Color
		}{
			{"侧栏", tok.Chrome},
			{"卡片", tok.Panel},
			{"控件", p.Surface},
			{"控件·悬停", p.SurfaceHover},
			{"控件·按下", p.SurfacePressed},
			{"边线", p.Border},
		} {
			if got := chroma(l.c); got > base+3 || got > 10 {
				t.Errorf("%s %s 太黄了: 彩度 %d（页面 %d，上限 %d）",
					name, l.what, got, base, min(base+3, 10))
			}
		}
	}
}

// 控件的样子跟着配色走：暗色下的悬停底色是暗色正文色压的薄层，不是亮色那
// 一份；圆角档位从 Radius 派生，换一套圆角的配色时一起变。
func TestControlTokensFollowTheScheme(t *testing.T) {
	light, dark := For(false, ui.Preferences{}), For(true, ui.Preferences{})
	if light.Fill.Hover == dark.Fill.Hover {
		t.Error("亮色和暗色的悬停底色一样：没按各自的正文色算")
	}
	if light.Fill.Hover != light.UI.Text.Alpha(hoverAlpha) || light.Fill.Accent != light.UI.Accent.Alpha(accentAlpha) {
		t.Error("Fill 没按 UI 的正文色 / 强调色算")
	}
	r := light.UI.Radius
	if light.Radius.Inner >= r || light.Radius.Panel <= r {
		t.Errorf("圆角档位乱了：Inner %v、控件 %v、Panel %v，要由小到大", light.Radius.Inner, r, light.Radius.Panel)
	}
	round := resolve(Scheme{Name: "r", Metrics: Metrics{Radius: 2, Spacing: 4}}, false, 1, false)
	if round.Radius.Inner != 0 || round.Radius.Panel != 4 {
		t.Errorf("Radius 2 时 Inner=%v Panel=%v，要 0 和 4（Inner 不能是负的）", round.Radius.Inner, round.Radius.Panel)
	}
}

// 没注册任何配色时退回库的主题，控件的尺寸也得在：零值的内边距会让按钮
// 贴着字、菜单挤成一团。
func TestFallbackTokensAreFurnished(t *testing.T) {
	var tok Tokens
	tok.UI = ui.LightTheme()
	tok.furnish()
	if tok.Menu.Item.X == 0 || tok.Control.Chip.X == 0 || tok.Fill.Hover.A == 0 || tok.Radius.Panel == 0 {
		t.Errorf("furnish 留下了零值: %+v", tok)
	}
}
