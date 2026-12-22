package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/theme"
)

// 所有「展示的文字原地变输入框」的地方：变之前、变之后、名字出错时，它下面
// 的东西都不许挪，输入框和原来的文字是同一个盒子。
//
// 侧栏连接名、连接页标题都栽过这个跟头（一个矮 7 像素、一个高 2 像素），出错
// 时插一行红字也会把下面挤开。新增一处原地编辑，就在这张表里加一行。
func TestInPlaceEditsKeepTheirBox(t *testing.T) {
	cases := []struct {
		name string
		// shown is the text shown, below an element under it that must not
		// move; start turns it into its input, fail makes its draft one
		// that cannot be taken.
		shown, below string
		start, fail  func(a *app)
		// isBox is set when shown finds the text's whole box, not just its
		// text; inset is then how far in from the box's left its text starts.
		isBox bool
		inset float32
	}{
		{
			name: "侧栏连接名", shown: "预发 欧洲", below: "已下线的 broker",
			start: func(a *app) { a.startSideRename("预发 欧洲") },
			fail: func(a *app) {
				a.conn.sideDraft = "本地 broker"
				a.commitSideRename()
			},
		},
		{
			name: "连接页标题", shown: "重命名连接", below: "客户端", isBox: true, inset: titlePadX,
			start: func(a *app) { a.startRename() },
			fail: func(a *app) {
				a.conn.cur().nameDraft = "本地 broker"
				a.commitRename()
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := connectApp(t, "预发 欧洲")
			shown, _ := tt.Find(tc.shown)
			below, ok := tt.Find(tc.below)
			if !ok {
				t.Fatalf("找不到下面的 %q", tc.below)
			}
			check := func(state string) {
				t.Helper()
				now, _ := tt.Find(tc.below)
				if now.Y != below.Y {
					t.Errorf("%s：「%s」从 y=%.2f 挪到了 %.2f", state, tc.below, below.Y, now.Y)
				}
				in, ok := tt.Find("连接名")
				if !ok {
					t.Fatalf("%s：没有输入框", state)
				}
				// 文字的盒子和输入框的盒子：同高、同一个上缘。
				if tc.isBox && (in.Y != shown.Y || in.H != shown.H) {
					t.Errorf("%s：输入框 %+v 和原来的标题 %+v 不是同一个盒子", state, in, shown)
				}
				// 光标在开头时，就在原来文字的左边缘上。
				tt.Key(0, ui.KeyHome)
				tt.Frame()
				caret, ok := tt.TextCaret()
				if !ok {
					t.Fatalf("%s：输入框没拿到焦点", state)
				}
				if x := shown.X + tc.inset; caret.X < x-1.5 || caret.X > x+1.5 {
					t.Errorf("%s：字往旁边挪了：光标 x=%.1f，原文字 x=%.1f", state, caret.X, x)
				}
			}
			tc.start(a)
			tt.Frame()
			tt.Frame()
			check("改名时")
			tc.fail(a)
			tt.Frame()
			tt.Frame()
			if !tt.HasText("已有同名连接「本地 broker」") {
				t.Fatalf("没出错误提示: %q", tt.Texts())
			}
			check("名字出错时")
		})
	}
}

// 改到一半不想改了，名字都不变：删光了回车、删光了点别处、只剩空格回车、
// 输了别的按 Esc。删光时框里以淡字显示原来的名字。两处原地改名都一样。
func TestInPlaceEditLeftEmptyKeepsTheName(t *testing.T) {
	sites := []struct {
		name  string
		start func(a *app)
		open  func(a *app) bool
	}{
		{"侧栏连接名", func(a *app) { a.startSideRename("预发 欧洲") },
			func(a *app) bool { return a.conn.sideRename != "" }},
		{"连接页标题", func(a *app) { a.startRename() },
			func(a *app) bool { return a.conn.cur().renaming }},
	}
	ways := []struct {
		name string
		do   func(tt *ui.Tester)
	}{
		{"删光回车", func(tt *ui.Tester) {
			tt.TypeKey(ui.Cmd, ui.KeyA, "")
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
		}},
		{"删光点别处", func(tt *ui.Tester) {
			tt.TypeKey(ui.Cmd, ui.KeyA, "")
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()
			tt.Click("自动重连")
		}},
		{"只剩空格回车", func(tt *ui.Tester) {
			tt.TypeKey(ui.Cmd, ui.KeyA, "")
			tt.Type("   ")
			tt.Key(0, ui.KeyEnter)
		}},
		{"输了别的按 Esc", func(tt *ui.Tester) {
			tt.Type("不要这个")
			tt.Key(0, ui.KeyEscape)
		}},
	}
	for _, site := range sites {
		for _, way := range ways {
			t.Run(site.name+"/"+way.name, func(t *testing.T) {
				a, tt := connectApp(t, "预发 欧洲")
				site.start(a)
				tt.Frame()
				tt.Frame()
				way.do(tt)
				tt.Frame()
				tt.Frame()
				if site.open(a) {
					t.Error("还在改名")
				}
				if got := a.conn.title("预发 欧洲"); got != "预发 欧洲" {
					t.Errorf("名字变成了 %q", got)
				}
				if i := a.conn.savedIndex("预发 欧洲"); a.conn.saved[i].Name != "预发 欧洲" {
					t.Errorf("保存的名字变成了 %q", a.conn.saved[i].Name)
				}
			})
		}
	}
}

// 删光时框里的淡字就是原来的名字（不是地址，也不是「新连接」）。
func TestInPlaceEditShowsTheOriginalWhenEmptied(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.startRename()
	tt.Frame()
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	in, _ := tt.Find("连接名")
	// 框里画出来的淡字：取框内一行像素，和没删时（深色的同一个名字）比，
	// 有字、且颜色更淡。
	ink := func() (n int, darkest uint8) {
		darkest = 255
		im := tt.Image()
		for x := int(in.X) + 4; x < int(in.X+in.W)-4; x++ {
			for y := int(in.Y) + 4; y < int(in.Y+in.H)-4; y++ {
				p := im.RGBAAt(x, y)
				if p.R < 200 {
					n++
					darkest = min(darkest, p.R)
				}
			}
		}
		return
	}
	n, faint := ink()
	if n == 0 {
		t.Fatal("删光后框里什么都没有，看不到原来的名字")
	}
	tt.Type("预发 欧洲")
	tt.Frame()
	if _, full := ink(); faint <= full {
		t.Errorf("删光后的字不比正常的淡：%d vs %d", faint, full)
	}
	if a.conn.cur().nameDraft != "预发 欧洲" {
		t.Fatal("没打进去")
	}
}

// 原地改名的框里，字离左边要比圆角远：不然光标和第一个字落在弯里，看着贴
// 着边（标题原来是 6 - 1 = 5，比圆角 6 还小）。
func TestInPlaceBoxesClearTheFieldCorner(t *testing.T) {
	tok := theme.For(false, ui.Preferences{})
	boxes := map[string]editBox{
		"标题":   {padX: titlePadX, padY: titlePadY},
		"侧栏一行": sideRowBox(tok.UI),
		"参数格":  cellBox,
	}
	for name, b := range boxes {
		if in := b.padX - inputBorder; in <= tok.Radius.Field {
			t.Errorf("%s：框里左右只留 %v，不比圆角 %v 大", name, in, tok.Radius.Field)
		}
	}
}

// 标题的改名框和标题一样宽，打字跟着变长，到 titleInputMax 为止：原来定死
// 360，三个字的名字也拖着一条长框。
func TestTitleInputFitsItsText(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	shown, ok := tt.Find("重命名连接")
	if !ok {
		t.Fatal("找不到标题")
	}
	a.startRename()
	tt.Frame()
	tt.Frame()
	in, _ := tt.Find("连接名")
	if d := in.W - shown.W; d < -1 || d > 1 {
		t.Errorf("一进改名，框宽 %.1f，标题宽 %.1f：该一样宽，不跳", in.W, shown.W)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Type("加长一些的名字")
	tt.Frame()
	longer, _ := tt.Find("连接名")
	if longer.W <= in.W {
		t.Errorf("打了字框没变长：%.1f → %.1f", in.W, longer.W)
	}
	tt.Type(strings.Repeat("很长", 40))
	tt.Frame()
	capped, _ := tt.Find("连接名")
	if capped.W != titleInputMax {
		t.Errorf("名字很长时框宽 %.1f，want 封顶 %v", capped.W, titleInputMax)
	}
}
