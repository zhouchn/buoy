// Package theme holds every visual decision this window makes: colors,
// corner radii, spacing, the type scale, and the colors that carry meaning
// (通过 / 失败 / 超时 …).
//
// 它只依赖 mygo/ui。它不认识 app、workspace，也不认识 core/engine——这是
// 这个包存在的全部理由。换一套配色不该碰界面代码，界面代码加一个分区也不该
// 碰配色；而「engine.Pass 是什么颜色」是业务知识，属于调用方，这里只回答
// 「通过是什么颜色」。
//
// 扩展方式：写一个 Scheme 字面量，在 init 里 Register。不需要改本文件，也
// 不需要改任何界面文件——这是「对扩展开放」在这里的具体含义。
package theme

import (
	"fmt"
	"sort"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Palette is one appearance's colors: 一套配色在亮色下的样子，或在暗色下的
// 样子。两者是同一个 Scheme 的两个字段，不是两个 Scheme——它们必须一起改，
// 分开放就会漂移。
type Palette struct {
	// Background fills the window; Chrome is the face of the window's own
	// furniture (侧栏、工具条), Panel the face of the blocks laid on the
	// background (卡片、横幅), Surface the face of controls (按钮、输入框).
	//
	// 三个槽位各管一件事，不能合并：
	//
	//   - Panel 与 Surface 合并，「输入框套在卡片里」就糊成一片。
	//   - Chrome 与 Surface 合并（本来就是这样），侧栏整列和它里面的按钮
	//     同色，按钮在侧栏里等于没有；而把 Surface 压深到能在侧栏里看出来，
	//     侧栏整列就跟着变成一块深色。这是个死结，调色解不开，只能拆槽位。
	//
	// 层次靠明度给：相邻两层的 L* 至少差 4，否则边界读不出来（见
	// TestLayersStepFarEnoughApart）。Surface 是个例外——控件自带一圈
	// Border，靠线不靠面，所以它比容器亮，在亮底和侧栏上都读成「浮起来的
	// 控件」。
	Background     ui.Color
	Chrome         ui.Color
	Panel          ui.Color
	Surface        ui.Color
	SurfaceHover   ui.Color
	SurfacePressed ui.Color

	Border    ui.Color
	Text      ui.Color
	TextMuted ui.Color

	Accent        ui.Color
	AccentHover   ui.Color
	AccentPressed ui.Color
	AccentText    ui.Color

	Danger  ui.Color
	Warning ui.Color
	Success ui.Color

	Selection ui.Color
	Focus     ui.Color
	Scrollbar ui.Color
}

// Metrics are the measurements shared by both appearances: 亮色和暗色的圆角
// 与间距没有理由不同，所以它们在 Scheme 上只有一份。
type Metrics struct {
	// Radius rounds controls. Spacing is the unit widgets lay out by.
	Radius  float32
	Spacing float32
	// FontSize is the body size the whole type scale is derived from.
	// Font is the family list; "" / "system-ui" 是系统界面字体。
	//
	// 这里写具体字体族要想清楚：字体族只决定拉丁字母和数字，汉字一律落到
	// 系统回退，而文本引擎按语言区分汉字字形（zh/ja 同字不同形）这件事只
	// 在走系统回退时成立。自带字体必须写成带 system-ui 兜底的回退链。
	FontSize float32
	Font     string
}

// TypeScale is the four sizes text comes in. 字号只有这四档：五个文件各写
// 各的 FontSize(10/11/12/13/16) 换来的不是精细，是对不齐。
type TypeScale struct {
	// Meta is secondary text: 标签、计数、时间戳。
	Meta float32
	// Body is ordinary text, the size everything else is measured from.
	Body float32
	// Title titles a block; Display heads a whole section.
	Title   float32
	Display float32
}

// StatusColors are the colors that carry a verdict. 调用方把自己的枚举映射
// 到这里的槽位；这个包不知道那些枚举长什么样。
type StatusColors struct {
	Pass    ui.Color
	Fail    ui.Color
	Timeout ui.Color
	// Error 是「跑不出结论」，和 Fail（结论是否）不是一回事，所以是两个槽位。
	Error   ui.Color
	Blocked ui.Color
	Skipped ui.Color
	// Pending 是还没有结论。它必须是中性色：把未知涂成通过色，等于告诉人
	// 这里没问题。
	Pending ui.Color
}

// Scheme is one named look, in both appearances.
type Scheme struct {
	// Name is the key Use takes; Label is what a person would read.
	Name    string
	Label   string
	Light   Palette
	Dark    Palette
	Metrics Metrics
}

// Tokens are one frame's resolved decisions: the ui.Theme widgets read,
// plus what ui.Theme has no room for.
type Tokens struct {
	// UI is what Context.SetTheme takes. Widgets read it by themselves.
	UI *ui.Theme
	// Panel is the face of blocks laid on the background (卡片、横幅).
	Panel ui.Color
	// Chrome is the face of the window's own furniture: 侧栏、工具条。它不是
	// 内容，所以不跟 Panel 共用一个值。
	Chrome ui.Color
	// Text is the type scale; Status the verdict colors.
	Text   TypeScale
	Status StatusColors
	// Fill, Radius, Control and Menu are how controls look (controls.go).
	Fill    Fills
	Radius  Radii
	Control Controls
	Menu    Menu
}

// Space returns n units of the spacing, as ui.Theme.Space does.
func (t *Tokens) Space(n float32) float32 { return t.UI.Space(n) }

var (
	mu      sync.RWMutex
	schemes = map[string]Scheme{}
	chosen  string
	cache   = map[cacheKey]*Tokens{}
)

type cacheKey struct {
	scheme   string
	dark     bool
	scale    float32
	contrast bool
}

// Register adds a scheme. 第一个注册的成为默认，所以一个 schemes 文件就能
// 决定这个应用长什么样，不必回头改这里。Registering the same name twice
// replaces it, which is how a build can override the stock look.
func Register(s Scheme) {
	mu.Lock()
	defer mu.Unlock()
	if s.Name == "" {
		panic("theme: scheme without a name")
	}
	schemes[s.Name] = s
	if chosen == "" {
		chosen = s.Name
	}
	for k := range cache {
		if k.scheme == s.Name {
			delete(cache, k)
		}
	}
}

// Use makes the named scheme the one Apply installs. It reports an error
// rather than falling back silently: 一个拼错的名字悄悄换回默认皮肤，是最难
// 发现的那种 bug。
func Use(name string) error {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := schemes[name]; !ok {
		return fmt.Errorf("theme: 没有名为 %q 的配色", name)
	}
	chosen = name
	return nil
}

// Chosen is the scheme Apply installs.
func Chosen() string {
	mu.RLock()
	defer mu.RUnlock()
	return chosen
}

// Names lists the registered schemes, sorted, for a theme picker.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(schemes))
	for n := range schemes {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Label is the human-readable name of a scheme, or the key itself when it
// has none.
func Label(name string) string {
	mu.RLock()
	defer mu.RUnlock()
	s, ok := schemes[name]
	if !ok || s.Label == "" {
		return name
	}
	return s.Label
}

// Apply installs the chosen scheme on the frame and returns its tokens.
// Call it as the first thing in the view function: Context.SetTheme only
// reaches the widgets built after it.
//
// 明暗跟随系统：c.Theme() 在 SetTheme 之前是库按系统外观给的那一套，它的
// Dark 就是系统此刻的外观。这是唯一一处读旧主题的地方。
//
// 它也要把桌面的无障碍设置接回来。库的默认主题自己会跟随「放大文字」和
// 「提高对比度」；换成自定义主题就等于把那两项退订了，而退订它们的代价由
// 看不清小字的人承担。
func Apply(c *ui.Context) *Tokens {
	tok := For(c.Theme().Dark, c.Preferences())
	c.SetTheme(tok.UI)
	return tok
}

// For resolves the chosen scheme's tokens for one appearance and the
// desktop's settings. Apply is what a view wants; this is for tests and for
// measuring outside a frame, where ui.Preferences{} means "the usual".
func For(dark bool, prefs ui.Preferences) *Tokens {
	scale := prefs.TextScale
	if scale <= 0 {
		scale = 1
	}
	mu.Lock()
	defer mu.Unlock()
	key := cacheKey{chosen, dark, scale, prefs.HighContrast}
	if t, ok := cache[key]; ok {
		return t
	}
	s, ok := schemes[chosen]
	if !ok {
		// 没有任何 scheme 注册过（例如一个只链接了本包的测试二进制）：退回
		// 库自带主题，总比一片透明好。
		t := ui.LightTheme()
		if dark {
			t = ui.DarkTheme()
		}
		return (&Tokens{UI: t, Panel: t.Surface, Chrome: t.Surface, Text: scaleOf(t.FontSize), Status: statusOf(t, t.Surface)}).furnish()
	}
	t := resolve(s, dark, scale, prefs.HighContrast)
	cache[key] = t
	return t
}

// resolve turns a scheme into the tokens a frame reads.
func resolve(s Scheme, dark bool, scale float32, contrast bool) *Tokens {
	p := s.Light
	if dark {
		p = s.Dark
	}
	m := s.Metrics
	if m.FontSize <= 0 {
		m.FontSize = ui.LightTheme().FontSize
	}
	t := &ui.Theme{
		Dark:           dark,
		Background:     p.Background,
		Surface:        p.Surface,
		SurfaceHover:   p.SurfaceHover,
		SurfacePressed: p.SurfacePressed,
		Border:         p.Border,
		Text:           p.Text,
		TextMuted:      p.TextMuted,
		Accent:         p.Accent,
		AccentHover:    p.AccentHover,
		AccentPressed:  p.AccentPressed,
		AccentText:     p.AccentText,
		Danger:         p.Danger,
		Warning:        p.Warning,
		Success:        p.Success,
		Selection:      p.Selection,
		Focus:          p.Focus,
		Scrollbar:      p.Scrollbar,
		Radius:         m.Radius,
		Spacing:        m.Spacing,
		FontSize:       m.FontSize,
		Font:           m.Font,
	}
	// 没给的派生值：选区和焦点环是强调色的两种透明度，写两遍只会让它们在
	// 下一次改色时走散。
	if t.Selection == (ui.Color{}) {
		t.Selection = p.Accent.Alpha(0.25)
	}
	if t.Focus == (ui.Color{}) {
		t.Focus = p.Accent.Alpha(0.55)
	}
	if t.Scrollbar == (ui.Color{}) {
		t.Scrollbar = p.TextMuted.Alpha(0.45)
	}
	panel := p.Panel
	if panel == (ui.Color{}) {
		panel = p.Surface
	}
	// 没给 Chrome 的配色退回 Surface：那正是拆分之前的样子，老配色不改也
	// 还能用，只是拿不到这次的层次。
	chrome := p.Chrome
	if chrome == (ui.Color{}) {
		chrome = p.Surface
	}
	// 「提高对比度」：边框和次要文字朝正文色靠，焦点环变实。做法和库的
	// Theme.follow 一致——同一个系统设置在同一个应用里不该有两种观感。
	if contrast {
		t.Border = t.Border.Mix(t.Text, 0.45)
		t.TextMuted = t.TextMuted.Mix(t.Text, 0.4)
		t.Focus.A = 255
	}
	if scale > 0 && scale != 1 {
		t.FontSize *= scale
	}
	return (&Tokens{UI: t, Panel: panel, Chrome: chrome, Text: scaleOf(t.FontSize), Status: statusOf(t, panel)}).furnish()
}

// scaleOf derives the four sizes from the body size, so that a scheme sets
// one number and the whole interface moves with it.
func scaleOf(body float32) TypeScale {
	// 成比例而不是加减固定像素：桌面的「放大文字」把 body 调大之后，固定
	// 差值会让四档挤成两档。
	return TypeScale{
		Meta:    body * 0.85,
		Body:    body,
		Title:   body * 1.15,
		Display: body * 1.5,
	}
}

// statusOf derives the verdict colors from the palette's own Success /
// Danger / Warning. 让它们各自定义，就等于让「失败」和危险色在下一次改色时
// 变成两种红。
func statusOf(t *ui.Theme, panel ui.Color) StatusColors {
	return StatusColors{
		Pass:    t.Success,
		Fail:    t.Danger,
		Timeout: t.Warning,
		Error:   t.Danger.Mix(t.Text, 0.4),
		Blocked: t.TextMuted,
		Skipped: t.Border,
		Pending: panel,
	}
}

// WindowBackground is the chosen scheme's background as a CSS color for
// mygo.WindowOptions.BackgroundColor: the color the window wears before the
// first frame is drawn.
//
// 它必须和主题的 Background 是同一个颜色，否则开窗的头几十毫秒会闪一块异色。
// 「同一个颜色」靠的是从同一处算出来，不是靠两边各写一遍十六进制然后记得
// 一起改——后者只会在下一次改配色时留下一道闪白。
func WindowBackground() string {
	return "light-dark(" + hex(For(false, ui.Preferences{}).UI.Background) +
		", " + hex(For(true, ui.Preferences{}).UI.Background) + ")"
}

func hex(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}
