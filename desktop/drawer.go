package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgCloseDrawer() string { return "关闭" }
func msgDrawerLabel() string { return "环境抽屉" }
func msgCountsOf(report string, s engine.Summary) string {
	return report + "：" + msgSummaryCounts(s)
}
func msgLensSection(name string) string {
	return "以「" + name + "」跑时用例拿到的参数"
}
func msgLensClient() string            { return "客户端" }
func msgPasswordLabel() string         { return "密码" }
func msgFromCell() string              { return "选中的格子" }
func msgFromDefaultClient() string     { return "默认" }
func msgFromClient() string            { return "客户端给的" }
func msgFromEnv() string               { return "环境给的" }
func msgDeleteEnvButton() string       { return "删除环境" }
func msgDrawerConnect() string         { return "连接" }
func msgNewEnvIn(region string) string { return "在「" + region + "」新建环境" }
func msgCheckedAgo(d time.Duration) string {
	if d < time.Minute {
		return "刚刚巡检过"
	}
	return fmt.Sprintf("%d 分钟前巡检", int(d.Minutes()))
}

// ---------------------------------------------------------------------------
// 环境抽屉（主界面改版 spec §4.2、§5.4）：点矩阵的列头，在右侧浮出来，
// 就地看和改这个环境，不离开矩阵。同一时刻只有一个抽屉；×、Esc、点矩阵的空白
// 处都关掉，点另一个列头换成那一个。
//
// 解锁只在这里（spec §5.4）：§7.9 要的阻力是「多走一步，到配置那一侧去」，
// 抽屉就是配置那一侧。envForm 已经带着它。
// ---------------------------------------------------------------------------

const (
	drawerWidth float32 = 400
	drawerTop   float32 = 4 // 工具栏的按钮下面本来就空着几个像素
)

// besideDrawer is the space the drill-down panels keep at their right: the
// page's, and what the drawer covers while it is open — 抽屉开着也能点它那
// 一列的格子，展开的详情不能藏在它底下。
func (a *app) besideDrawer() float32 {
	if a.drawerEnv == "" {
		return pagePad
	}
	return pagePad + drawerWidth + pagePad
}

// newEnvDrawer is drawerEnv while the drawer holds an environment being
// created. 不可能是真的环境 ID。
const newEnvDrawer = "\x00new"

func msgDiscard() string { return "放弃修改" }
func msgDiscardForm(name string) string {
	return "放弃对「" + name + "」没保存的修改？"
}

// drawerDirty reports whether the drawer holds edits not saved.
func (a *app) drawerDirty() bool {
	ed := a.envEdit
	return a.drawerEnv != "" && ed.draft.changed(ed.orig)
}

// requestDrawer opens the drawer on environment id, or closes it when id
// is "". Unsaved edits are not dropped without a yes.
func (a *app) requestDrawer(id string) {
	if id == a.drawerEnv {
		return
	}
	a.switchDrawer(func() {
		a.envEdit = envEditing{}
		a.drawerEnv = id
	})
}

// requestNewEnv opens the drawer on a new environment connecting to
// endpoint ("" for none picked yet): a group's + passes the group's first.
func (a *app) requestNewEnv(endpoint string) {
	a.switchDrawer(func() {
		a.startNewEnv(nil)
		a.envEdit.draft.endpoint, a.envEdit.orig.endpoint = endpoint, endpoint
		a.drawerEnv = newEnvDrawer
	})
}

// requestCopyEnv opens the drawer on a copy of from, region and all (named
// 「原名 副本」 by startNewEnv).
func (a *app) requestCopyEnv(from config.Environment) {
	a.switchDrawer(func() {
		a.startNewEnv(&from)
		a.drawerEnv = newEnvDrawer
	})
}

// switchDrawer runs apply, after a yes when the drawer holds unsaved edits.
// 抽屉换了内容，上一次「在工作台打开」的原因不再作数。
func (a *app) switchDrawer(apply func()) {
	inner := apply
	apply = func() {
		a.drawerNote = ""
		inner()
	}
	name := a.envEdit.draft.name
	if name == "" {
		name = msgNewEnvItem()
	}
	a.leaveForm(a.drawerDirty(), name, apply)
}

// leaveForm runs apply, which replaces the form of name: after a yes when
// the form is dirty. 抽屉和客户端页的表单都走这里。
func (a *app) leaveForm(dirty bool, name string, apply func()) {
	if !dirty {
		apply()
		return
	}
	a.askConfirm(msgDiscardForm(name), "", msgDiscard(), apply)
}

// closeDrawer closes the drawer, asking first when there are edits.
func (a *app) closeDrawer() { a.requestDrawer("") }

// drawerTarget settles what the drawer shows this frame, closing it when
// its environment is gone; ok is false when there is no drawer. It runs
// before each frame draws the drawer: a new environment that was just saved
// becomes the drawer of that environment here, and one that was cancelled
// closes it.
func (a *app) drawerTarget() (ok bool) {
	switch {
	case a.drawerEnv == "" || a.lib == nil || a.lib.Cfg == nil:
		return false
	case a.drawerEnv == newEnvDrawer:
		if a.envEdit.isNew {
			return true
		}
		// 新环境存好了就换成看它；没有 ID 说明是被取消了，关掉。
		a.drawerEnv = a.envEdit.id
		return a.drawerTarget()
	}
	if _, found := a.lib.Cfg.Environment(a.drawerEnv); !found {
		a.drawerEnv, a.envEdit = "", envEditing{}
		return false
	}
	return true
}

// drawerSlide slides the drawer in from beyond the window's right edge and
// back out. 系统要求减弱动态效果时，库直接让它出现、消失。
var drawerSlide = func() ui.ElementTransition {
	// 多出去的 pagePad 让阴影也滑到窗口外，不会在最后一下突然没了。
	out := &ui.Motion{X: drawerWidth + 3*pagePad, Opacity: 1}
	return ui.ElementTransition{Duration: 220 * time.Millisecond, Position: true, Enter: out, Exit: out}
}()

// envDrawer is the layer the drawer is in, empty when none is open.
//
// 这一层一直在，抽屉才有进出场：库只在父元素上一帧就在时播进场、父元素还在
// 时播退场。它也得是单独一层：退场的那份画在兄弟元素下面，和矩阵做兄弟的话，
// 矩阵的字会透到正在滑走的抽屉上。宽是 0，抽屉往左伸出去，关着时不挡矩阵。
func (a *app) envDrawer(c *ui.Context) {
	ui.Box(c.Key("env-drawer-layer")).Absolute().Top(drawerTop).Right(0).Bottom(pagePad).Width(0).Children(func() {
		if a.drawerPanel(c) {
			a.closeDrawer()
		}
	})
}

// drawerPanel draws the drawer and reports whether × or Esc asked to close
// it.
func (a *app) drawerPanel(c *ui.Context) (closing bool) {
	if !a.drawerTarget() {
		return false
	}
	t := c.Theme()
	meta := a.t().Text.Meta
	e, isEnv := a.lib.Cfg.Environment(a.drawerEnv)
	// 右缘和工具栏最右的按钮对齐；四周都露出底下的页面，加上圆角和阴影，看得
	// 出是浮着的一块。高跟着内容走，最高到页面底边的留白，再多就在里面滚：
	// 新建时只有几行，撑满窗口就空一大半。
	panel := ui.Column(c.Key("env-drawer")).Absolute().Top(0).Right(pagePad).MaxHeightPercent(100).Width(drawerWidth).
		Label(msgDrawerLabel()).Border(1, t.Border).Radius(a.t().Radius.Panel).Background(a.t().Panel).
		Shadow(0, 8, 28, 0, ui.RGBA(0, 0, 0, 0.18)).Transition(drawerSlide)
	// 按了 Esc 这一帧也把内容画完：滑出去的是这一帧的样子。
	closing = panel.OverlayShortcut(0, ui.KeyEscape)
	panel.Children(func() {
		ui.Row(c).FillWidth().Padding(12, 6, 4, 12).AlignItems(ui.Center).Children(func() {
			// 已有的环境名字就地改；新环境的名字是表单第一行（envForm）。
			ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
				if isEnv && a.lib.Cfg.Protected(e) {
					ui.Text(c, "🔒").Shrink(0)
				}
				if isEnv {
					a.envTitle(c, e)
				} else {
					ui.Text(c, msgNewEnv()).FontSize(a.t().Text.Title).Bold().SingleLine()
				}
			})
			if widget.IconButton(c.Key("drawer-close"), a.t(), msgCloseDrawer(), widget.CloseIcon).Clicked() {
				closing = true
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(4, 12, 12, 12).Gap(8).Children(func() {
				if isEnv {
					// 状态和「巡检」并排：结论在左，再问一次在右。
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							status, color := a.healthLine(e.ID)
							ui.Text(c, status).TextColor(color).Wrap()
							if h, ok := a.health[e.ID]; ok && !h.At.IsZero() {
								ui.Text(c, msgCheckedAgo(time.Since(h.At))).FontSize(meta).TextColor(t.TextMuted)
							}
						})
						checking := a.health[e.ID].Checking
						if widget.Button(c.Key("drawer-check"), a.t(), msgHealthCheck()).Disabled(checking).Clicked() {
							a.startHealthCheck([]string{e.ID}, time.Now())
						}
					})
					// 说清是运行的结果，不是巡检的。
					if rep := a.currentReport(); envRunSummary(rep.Cells, e.ID).Total > 0 {
						ui.Text(c, msgCountsOf(msgCurrentRun(), envRunSummary(rep.Cells, e.ID))).FontSize(meta).TextColor(t.TextMuted).Wrap()
					}
					ui.Divider(c)
					ui.Text(c, msgDrawerConnect()).FontSize(meta).TextColor(t.TextMuted)
					a.envForm(c, e)
					ui.Divider(c)
					a.lensSection(c, e)
					ui.Divider(c)
					a.drawerOpenRow(c, e)
					return
				}
				a.envForm(c, newEnvironment())
			})
		})
	})
	return closing
}

// lensValue is one value a client is run with on an environment, and who
// gave it.
type lensValue struct {
	Label, Value, From string
	Muted              bool
}

// lensClient is the client the drawer's lens shows e run as: the selected
// cell's when it is in e's column, else e's default — and what says so.
func (a *app) lensClient(e config.Environment) (id, from string) {
	if k := a.selectedCell; k != nil && k.EnvID == e.ID {
		return k.Client, msgFromCell()
	}
	return defaultClient(e), msgFromDefaultClient()
}

// lensValues is what e run as client clientID gives the cases: the client
// first and whether its password is there, then the parameters by name —
// the client's own over the environment's (engine.CellScope's order). Muted
// is a value that falls back to the environment's, or nothing (spec §5.4
// 「回落值淡显并标来源」).
func (a *app) lensValues(e config.Environment, clientID, from string) []lensValue {
	cfg := a.lib.Cfg
	cl, ok := cfg.Client(clientID)
	out := []lensValue{{Label: msgLensClient(), Value: clientName(cfg, clientID), From: from, Muted: !ok}}
	if ok && cl.Username != "" {
		out = append(out, lensValue{Label: msgPasswordLabel(), Value: a.passwordState(cl).String(), Muted: true})
	}
	keys := map[string]string{}
	for _, m := range []map[string]string{e.Params, cl.Params} {
		for k := range m {
			keys[k] = ""
		}
	}
	for _, k := range sortedMapKeys(keys) {
		if v, ok := cl.Params[k]; ok {
			out = append(out, lensValue{Label: k, Value: v, From: msgFromClient()})
		} else {
			out = append(out, lensValue{Label: k, Value: e.Params[k], From: msgFromEnv(), Muted: true})
		}
	}
	return out
}

// envRunSummary counts the verdicts of environment envID's columns, all its
// clients'. 待定不算：它不是结论。
func envRunSummary(cells map[cellKey]cellState, envID string) engine.Summary {
	var s engine.Summary
	for k, st := range cells {
		if k.EnvID != envID {
			continue
		}
		switch st.Status {
		case engine.Pass:
			s.Passed++
		case engine.Fail:
			s.Failed++
		case engine.Timeout:
			s.TimedOut++
		case engine.Error:
			s.Errored++
		case engine.Blocked:
			s.Blocked++
		default:
			continue
		}
		s.Total++
	}
	return s
}

// lensSection is the drawer's read-only view of what the cases get on e as
// one client (lensClient): the client, its password, the parameters and
// whose they are. 改在上面的表单和客户端页。
func (a *app) lensSection(c *ui.Context, e config.Environment) {
	t := c.Theme()
	meta := a.t().Text.Meta
	id, from := a.lensClient(e)
	ui.Text(c, msgLensSection(clientName(a.lib.Cfg, id))).FontSize(meta).TextColor(t.TextMuted)
	for _, v := range a.lensValues(e, id, from) {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, v.Label).Width(112).Shrink(0).SingleLine().TextColor(t.TextMuted)
			col := t.Text
			if v.Muted {
				col = t.TextMuted
			}
			ui.Text(c, v.Value).Grow(1).MinWidth(0).SingleLine().TextColor(col).Tooltip(v.Value)
			if v.From != "" {
				ui.Text(c, v.From).FontSize(meta).TextColor(t.TextMuted).Shrink(0)
			}
		})
	}
}
