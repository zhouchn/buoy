package main

import (
	"strings"
	"testing"
)

// 来源下拉的宽度按名字走，但有下限和上限；铅笔紧跟在后面，临时填写时没有。
func TestSourceDropdownWidth(t *testing.T) {
	cfg := wbCfg()
	a := wbApp(t, cfg)
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	a.pickEndpoint(s, "ep-us")
	tt := wbTester(a)
	i := 0
	for ; a.lib.Cfg.Endpoints[i].ID != "ep-us"; i++ {
	}
	// box is the dropdown showing name, by where the pencil after it starts.
	width := func(name string) float32 {
		t.Helper()
		a.lib.Cfg.Endpoints[i].Name = name
		tt.Frame()
		tt.Frame()
		title, ok := tt.Find("接入点")
		pencil, ok2 := tt.Find(msgWbEditEndpoint())
		if !ok || !ok2 {
			t.Fatalf("没有接入点那一行: %q", tt.Texts())
		}
		return pencil.X - 8 - (title.X + connLabelW + 8)
	}
	if w := width("短"); w != sourceMinW {
		t.Errorf("短名字的下拉宽 %v，want %v", w, sourceMinW)
	}
	// 「协议版本」拉到和下拉一样宽、两格均分：两格的字中心相距半条，合起来
	// 正对下拉的中心。
	title, _ := tt.Find("接入点")
	left, _ := tt.Find("MQTT 3.1.1")
	right, _ := tt.Find("MQTT 5")
	l, r := left.X+left.W/2, right.X+right.W/2
	mid := title.X + connLabelW + 8 + sourceMinW/2
	if d := r - l; d < sourceMinW/2-2 || d > sourceMinW/2+2 {
		t.Errorf("协议版本两格中心相距 %v，want 约 %v", d, sourceMinW/2)
	}
	if d := (l+r)/2 - mid; d < -1 || d > 1 {
		t.Errorf("协议版本没和下拉对齐，中心差 %v", d)
	}
	shoot(t, tt, "source-short")
	if w := width("美国生产环境的主接入点一号机房"); w <= sourceMinW || w >= sourceMaxW {
		t.Errorf("不长不短的名字该按字宽: %v", w)
	}
	shoot(t, tt, "source-mid")
	if w := width(strings.Repeat("很长的接入点名字", 8)); w != sourceMaxW {
		t.Errorf("长名字的下拉宽 %v，want %v", w, sourceMaxW)
	}
	typeAddr(a, s, "x", "1")
	tt.Frame()
	shoot(t, tt, "source-long")

	a.typeEndpoint(s)
	tt.Frame()
	if _, ok := tt.Find(msgWbEditEndpoint()); ok {
		t.Error("临时填写没有原接入点可编辑")
	}
	shoot(t, tt, "source-typed")
}

// 单行输入框有上限，不撑满卡片；窗口窄了照样收缩，不顶出去。
func TestFieldWidth(t *testing.T) {
	a := wbApp(t, wbCfg())
	a.typeEndpoint(a.conn.cur())
	tt := wbTester(a)
	tt.Frame()
	// 「端口」紧跟在地址框后面，它的位置就是地址框的右缘。
	host := func() float32 {
		t.Helper()
		label, ok := tt.Find(msgEnvHost())
		port, ok2 := tt.Find(msgEnvPort())
		if !ok || !ok2 {
			t.Fatalf("没有地址那一行: %q", tt.Texts())
		}
		return port.X - 8 - (label.X + connLabelW + 8)
	}
	if w := host(); w != connFieldW {
		t.Errorf("地址框宽 %v，want %v", w, connFieldW)
	}
	shoot(t, tt, "field-width")
	tt.SetSize(420, 800)
	tt.Frame()
	if w := host(); w <= 0 || w >= connFieldW {
		t.Errorf("窄窗口里地址框宽 %v，该收缩", w)
	}
	shoot(t, tt, "field-width-narrow")
}
