package theme

import "github.com/egoist/mygo/ui"

// 控件的样子：状态底色、圆角档位、控件和菜单的尺寸。
//
// 这些原来散在各个界面文件里，同一个意思写成好几个数——悬停底色有 0.05、
// 0.06、0.08 三种，圆角有 t.Radius-2、6、t.Radius+2、t.Space(2.5)。每处单看
// 都说得过去，放在一起就是一个界面里有三种「被指着」。收到这里，是让同一个
// 意思只有一个值、一个名字。

// Fills are the thin layers of the text or accent color that say a
// control's or a row's state. 用正文色压一层薄的，不用 Selection：Selection
// 带着强调色，铺在只是被指着的东西上读成「已选中」；正文色的薄层在侧栏和
// 内容区两种底色、两种主题下都看得出来。
type Fills struct {
	// Hover is under a quiet control (无边框的按钮、一行) the pointer is on,
	// and the item highlighted in a menu.
	Hover ui.Color
	// Chosen is under the row chosen in a list (左边那一列选中的订阅、消息).
	Chosen ui.Color
	// Well is the groove a group of controls sits in: 分段按钮的轨道。
	Well ui.Color
	// Accent is under what is marked with the accent color: ⌘ 多选的行列、
	// 打开着的标签片。
	Accent ui.Color
}

// The strengths of Fills, on the text or accent color.
const (
	hoverAlpha  float32 = 0.07
	chosenAlpha float32 = 0.10
	wellAlpha   float32 = 0.06
	accentAlpha float32 = 0.12
)

// Radii are the corner sizes besides ui.Theme.Radius, which rounds controls
// (按钮、输入框) and is what widgets read by themselves.
type Radii struct {
	// Inner rounds what sits inside a control or a card: 分段按钮里的一段、
	// 矩阵的格子和列头卡片。比外面小一档，弧线才是同心的。
	Inner float32
	// Field rounds a text input. 比按钮小一档：输入框比按钮宽得多、字从左边
	// 起，圆角一大，光标和第一个字就落在弯里，看着像贴着边。
	Field float32
	// Panel rounds what floats or holds controls: 菜单、编辑器的框。
	Panel float32
	// Dialog rounds a dialog over the window.
	Dialog float32
}

// Pad is a padding: X at the sides, Y above and below.
type Pad struct{ X, Y float32 }

// Controls are the sizes of the project's own controls. 不跟 Spacing 走：
// 窗口按 Spacing 排是为了块与块之间透气，贴着字的小控件照着放大就松成一片。
type Controls struct {
	// Button pads the sides of a button with a face (普通、主要、下拉)；上下
	// 用库的，和输入框一样高，同一行才对得齐。库的左右是 3.5 个 Spacing，
	// 在 5 下是 17.5：一个按钮里只有两三个字，两边各空出一个字宽，比字还
	// 显眼。ButtonGap is between a button's text and its icon (下拉的「⌄」).
	Button    Pad
	ButtonGap float32
	// Quiet pads a borderless button that shows only a tint while pointed
	// at: 「+ 添加参数」、表头。
	Quiet Pad
	// Chip pads a control on the composer's bottom edge (QoS、retain).
	Chip Pad
	// Segment pads a segment of a segmented control.
	Segment Pad
	// Icon is the side of a square icon button (×、+、⋯), IconGlyph the
	// side of its icon.
	Icon, IconGlyph float32
}

// Menu is the measurements of a menu, the same for every one (下拉框和行菜单).
type Menu struct {
	// Pad is inside the panel, around the items; Item pads each item.
	Pad  float32
	Item Pad
	// SepY is above and below a separator.
	SepY float32
	// Mark is the column of the ✓, MarkGap between it and the text.
	Mark, MarkGap float32
}

// furnish fills in what derives from t.UI: the fills, radii and sizes.
func (t *Tokens) furnish() *Tokens {
	u := t.UI
	t.Fill = Fills{
		Hover:  u.Text.Alpha(hoverAlpha),
		Chosen: u.Text.Alpha(chosenAlpha),
		Well:   u.Text.Alpha(wellAlpha),
		Accent: u.Accent.Alpha(accentAlpha),
	}
	t.Radius = Radii{
		Inner:  max(u.Radius-2, 0),
		Field:  max(u.Radius-2, 0),
		Panel:  u.Radius + 2,
		Dialog: u.Space(2.5),
	}
	t.Control = Controls{
		Button:    Pad{X: 12},
		ButtonGap: 6,
		Quiet:     Pad{X: 6, Y: 4},
		Chip:      Pad{X: 8, Y: 4},
		Segment:   Pad{X: 12, Y: 4},
		Icon:      20,
		IconGlyph: 14,
	}
	t.Menu = Menu{Pad: 4, Item: Pad{X: 8, Y: 5}, SepY: 4, Mark: 12, MarkGap: 6}
	return t
}
