package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgCloseDrawer() string      { return "关闭" }
func msgDrawerLabel() string      { return "环境抽屉" }
func msgNoPasswordNeeded() string { return "匿名，不用密码" }
func msgCountsOf(report string, s engine.Summary) string {
	return report + "：" + msgSummaryCounts(s)
}
func msgLensSection(name string) string {
	return "参数集「" + name + "」在这里的值"
}
func msgLensNotApplicable() string     { return "这个参数集不在这个环境上跑" }
func msgEditInParamView() string       { return "在参数视图里改" }
func msgDeleteEnvButton() string       { return "删除环境" }
func msgFromThisEnv() string           { return "这个环境" }
func msgDrawerStatus() string          { return "状态" }
func msgDrawerConnect() string         { return "连接" }
func msgNewEnvIn(region string) string { return "在「" + region + "」新建环境" }
func msgCheckedAgo(d time.Duration) string {
	if d < time.Minute {
		return "刚刚巡检过"
	}
	return fmt.Sprintf("%d 分钟前巡检", int(d.Minutes()))
}

// ---------------------------------------------------------------------------
// 环境抽屉（主界面改版 spec §4.2、§5.4）：点矩阵的列头，在右侧就地看和改
// 这个环境，不离开矩阵。同一时刻只有一个抽屉；×、Esc 关掉。
//
// 解锁只在这里（spec §5.4）：§7.9 要的阻力是「多走一步，到配置那一侧去」，
// 抽屉就是配置那一侧。envForm 已经带着它。
// ---------------------------------------------------------------------------

const drawerWidth float32 = 400

// newEnvDrawer is drawerEnv while the drawer holds an environment being
// created. 不可能是真的环境 ID。
const newEnvDrawer = "\x00new"

func msgDiscard() string { return "放弃修改" }
func msgDiscardDrawer(name string) string {
	return "放弃对「" + name + "」没保存的修改？"
}

// drawerDirty reports whether the drawer holds edits not saved.
func (a *app) drawerDirty() bool {
	ed := a.envEdit
	return a.drawerEnv != "" && (ed.draft.changed(ed.orig) || ed.draft.password != "")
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

// requestNewEnv opens the drawer on a new environment in region.
func (a *app) requestNewEnv(region string) {
	a.switchDrawer(func() {
		a.startNewEnv(nil)
		a.envEdit.draft.region, a.envEdit.orig.region = region, region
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
// 抽屉换了内容，上一次「在工作台打开」的原因和参数集选择都不再作数。
func (a *app) switchDrawer(apply func()) {
	inner := apply
	apply = func() {
		a.drawerNote = ""
		inner()
	}
	if !a.drawerDirty() {
		apply()
		return
	}
	name := a.envEdit.draft.name
	if name == "" {
		name = msgNewEnvItem()
	}
	a.askConfirm(msgDiscardDrawer(name), "", msgDiscard(), apply)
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

// envDrawer is the drawer, or nothing when none is open.
func (a *app) envDrawer(c *ui.Context) {
	if a.drawerPanel(c) {
		a.closeDrawer()
	}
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
	panel := ui.Column(c.Key("env-drawer")).Width(drawerWidth).Shrink(0).FillHeight().Label(msgDrawerLabel()).
		BorderStartWidth(1).BorderColor(t.Border).Background(a.t().Panel)
	if panel.OverlayShortcut(0, ui.KeyEscape) {
		return true
	}
	panel.Children(func() {
		ui.Row(c).FillWidth().Padding(12, 12, 4, 12).AlignItems(ui.Center).Children(func() {
			// 名字就地改：新环境一打开就在起名（startNewEnv 打开了它）。
			ui.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
				if isEnv && e.Protected {
					ui.Text(c, "🔒").Shrink(0)
				}
				if isEnv {
					a.envTitle(c, e)
				} else {
					a.envTitle(c, newEnvironment())
				}
			})
			if widget.IconButton(c.Key("drawer-close"), a.t(), msgCloseDrawer(), widget.CloseIcon).Clicked() {
				closing = true
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(4, 12, 12, 12).Gap(8).Children(func() {
				if isEnv {
					ui.Text(c, msgDrawerStatus()).FontSize(meta).TextColor(t.TextMuted)
					status, color := a.healthLine(e.ID)
					ui.Text(c, status).TextColor(color).Wrap()
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						if h, ok := a.health[e.ID]; ok && !h.At.IsZero() {
							ui.Text(c, msgCheckedAgo(time.Since(h.At))).FontSize(meta).TextColor(t.TextMuted)
						}
						checking := a.health[e.ID].Checking
						if widget.Button(c.Key("drawer-check"), a.t(), msgHealthCheck()).Disabled(checking).Clicked() {
							a.startHealthCheck([]string{e.ID}, time.Now())
						}
					})
					// 说是哪一份的：看的可能是存档，不是本次运行。
					if rep := a.shownReport(); envRunSummary(rep.Cells, e.ID).Total > 0 {
						ui.Text(c, msgCountsOf(rep.Label, envRunSummary(rep.Cells, e.ID))).FontSize(meta).TextColor(t.TextMuted).Wrap()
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

// lensValue is one value the lens parameter set gives an environment, and
// which layer gave it.
type lensValue struct {
	Label, Value, From string
	Muted              bool
}

// lensValues is what set gives e: client ID and user name first (resolved
// as a run would — paramset.Identify, 受保护环境不吃「所有环境」那一层),
// then the parameters by name. Highest layer wins: 这个环境, 所有环境,
// then the environment's own. Muted is a value that falls back from a lower
// layer than 这个环境, or nothing (spec §5.4「回落值淡显并标来源」). The
// password row is lensSection's: whether one is kept is the store's to say.
func lensValues(e config.Environment, set paramset.Set) []lensValue {
	from := map[paramset.Layer]string{
		paramset.FromEnv: msgFromEnv(), paramset.FromSet: msgFromAllEnvs(), paramset.FromSetEnv: msgFromThisEnv(),
	}
	who := paramset.Identify(e, set)
	var out []lensValue
	for _, f := range []struct {
		field    paramset.IdentityField
		label    string
		fallback string
	}{
		{paramset.ClientIDField, msgEnvClientID(), msgAutoClientIDCell()},
		{paramset.UsernameField, msgEnvUsername(), msgAnonymousCell()},
	} {
		v, layer := whoField(who, f.field)
		if v == "" {
			out = append(out, lensValue{Label: f.label, Value: f.fallback, Muted: true})
			continue
		}
		out = append(out, lensValue{Label: f.label, Value: v, From: from[layer], Muted: layer != paramset.FromSetEnv})
	}
	keys := map[string]string{}
	for _, m := range []map[string]string{e.Params, set.Params, set.Environments[e.ID]} {
		for k := range m {
			keys[k] = ""
		}
	}
	for _, k := range sortedMapKeys(keys) {
		if v, ok := set.Environments[e.ID][k]; ok {
			out = append(out, lensValue{Label: k, Value: v, From: msgFromThisEnv()})
		} else if v, ok := set.Params[k]; ok {
			out = append(out, lensValue{Label: k, Value: v, From: msgFromAllEnvs(), Muted: true})
		} else {
			out = append(out, lensValue{Label: k, Value: e.Params[k], From: msgFromEnv(), Muted: true})
		}
	}
	return out
}

// lensPassword is the password row for set on e, after the user name row
// user: whether the layer that gave the user name keeps a password. 从不
// 显示明文。
func (a *app) lensPassword(e config.Environment, set paramset.Set, user lensValue) lensValue {
	who := paramset.Identify(e, set)
	if who.Username == "" {
		return lensValue{Label: msgPasswordLabel(), Value: msgNoPasswordNeeded(), Muted: true}
	}
	v := msgPasswordUnsetCell()
	if a.hasPassword(who.PasswordKey) {
		v = msgPasswordSetCell()
	}
	return lensValue{Label: msgPasswordLabel(), Value: v, From: user.From, Muted: user.Muted}
}

// envRunSummary counts the verdicts of environment envID's column. 待定与
// 不适用不算：它们不是结论。
func envRunSummary(cells map[cellKey]cellState, envID string) engine.Summary {
	var s engine.Summary
	for k, st := range cells {
		if k.EnvID != envID || st.NotApplicable {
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

// lensSection is the drawer's 本参数集的值: read-only, with a way to the
// 参数 view where they are edited (spec §5.4 第 3 段).
func (a *app) lensSection(c *ui.Context, e config.Environment) {
	t := c.Theme()
	meta := a.t().Text.Meta
	set, ok := a.lensSet()
	if !ok {
		ui.Text(c, msgPickOneSet()).FontSize(meta).TextColor(t.TextMuted).Wrap()
		return
	}
	ui.Text(c, msgLensSection(paramSetLabel(set))).FontSize(meta).TextColor(t.TextMuted)
	if !set.Applies(e.ID) {
		ui.Text(c, msgLensNotApplicable()).TextColor(t.TextMuted).Wrap()
	} else {
		vals := lensValues(e, set)
		// 密码跟着用户名走（身份第三行，§7.12）：插在用户名后面。
		for i, v := range vals {
			if v.Label == msgEnvUsername() {
				vals = slices.Insert(vals, i+1, a.lensPassword(e, set, v))
				break
			}
		}
		for _, v := range vals {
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
	if widget.Button(c.Key("drawer-edit-params"), a.t(), msgEditInParamView()).Clicked() {
		a.matrixMode = modeParams
	}
}
