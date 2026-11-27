package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgViewResults() string    { return "结果" }
func msgViewParams() string     { return "参数" }
func msgCopyParamSet() string   { return "复制" }
func msgDeleteParamSet() string { return "删除参数集" }
func msgRenameParamSet() string { return "重命名参数集" }
func msgPickOneSet() string {
	return "在工具栏的参数集里只选一个，这里就是它在各环境的值"
}

// ---------------------------------------------------------------------------
// 参数视图（主界面改版 spec §5.5）：列不变，行换成「透镜」参数集的身份三行
// 与参数——就是原来参数集页的那张表（paramSetTable）。参数集因此不再有自己
// 的页：它是矩阵在另一个视图下的样子。
// ---------------------------------------------------------------------------

// Matrix views.
const (
	modeResults = iota
	modeParams
)

// lensSet is the parameter set the matrix looks through: the one picked in
// the toolbar when exactly one is (spec §5.1). 选了几个或全选时没有透镜。
func (a *app) lensSet() (paramset.Set, bool) {
	// 库里只有一个参数集时「全选」就是它，也算透镜。
	if sets, ok := a.runParamSets(); ok && len(sets) == 1 {
		return sets[0], true
	}
	return paramset.Set{}, false
}

// setLens makes the parameter set id the lens.
func (a *app) setLens(id string) {
	a.selectedSets = map[string]bool{id: true}
}

// newLensSet makes a new parameter set the lens, in the 参数 view.
func (a *app) newLensSet() {
	before := len(a.lib.ParamSets)
	a.newParamSet()
	if len(a.lib.ParamSets) > before {
		a.setLens(a.paramSetSel)
		a.matrixMode = modeParams
	}
}

// paramView is the matrix's 参数 view over the columns envs.
func (a *app) paramView(c *ui.Context, envs []config.Environment) {
	t := c.Theme()
	writable := a.paramSetsWritable()
	// 读不出来、存不进去：不管下面走哪条分支都先说（review I3）。
	if a.lib.ParamSetsErr != nil {
		ui.Text(c, msgParamSetsUnreadable()).FontSize(a.t().Text.Meta).TextColor(t.Danger)
	}
	if err := a.paramSets.saveErr; err != "" {
		ui.Text(c, err).FontSize(a.t().Text.Meta).TextColor(t.Danger)
	}
	if len(a.lib.ParamSets) == 0 {
		ui.Text(c, msgNoParamSets()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		if writable && widget.Button(c.Key("lens-new-empty"), a.t(), msgNewParamSet()).Clicked() {
			a.newLensSet()
		}
		return
	}
	set, ok := a.lensSet()
	if !ok {
		ui.Text(c, msgPickOneSet()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		return
	}
	a.lensHeader(c, set, writable)
	// lensHeader 可能刚删了它或换了透镜：这一帧按新的画。
	if set, ok = a.lensSet(); !ok {
		return
	}
	// 表格读 paramSetSel（selectedParamSet）；透镜一换，正在输的格子收起。
	if a.paramSetSel != set.ID || a.paramSets.set != set.ID {
		a.paramSets.stopTyping()
		a.paramSetSel = set.ID
		a.paramSets.set, a.paramSets.added = set.ID, nil
	}
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		a.paramSetTable(c, set, a.paramSetsWritable(), envs)
	})
}

// lensHeader is the row above the 参数 view's table: the lens's name, renamed
// in place, and 新建 / 复制 / 删除 (spec §5.5；管理放在用它的地方，而不是下拉
// 每一项的 ⋯ 里——mygo 的菜单项不能再挂菜单)。
func (a *app) lensHeader(c *ui.Context, set paramset.Set, writable bool) {
	e := &a.paramSets
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		res, start := a.editableTitle(c, "lens-title", paramSetLabel(set), msgRenameParamSet(), msgParamSetName(),
			e.rename == set.ID, &e.renameDraft, &e.renameEdit)
		switch res {
		case editCancel, editEmpty:
			e.rename = ""
		case editCommit:
			a.commitParamSetRename(set)
		}
		if start && writable {
			a.startParamSetRename(set)
		}
		ui.Spacer(c)
		if !writable {
			return
		}
		if widget.Button(c.Key("lens-new"), a.t(), msgNewParamSet()).Clicked() {
			a.newLensSet()
		}
		if widget.Button(c.Key("lens-copy"), a.t(), msgCopyParamSet()).Clicked() {
			before := len(a.lib.ParamSets)
			a.copyParamSet(set)
			if len(a.lib.ParamSets) > before {
				a.setLens(a.paramSetSel)
			}
		}
		if widget.Button(c.Key("lens-delete"), a.t(), msgDeleteParamSet()).Clicked() {
			a.askDeleteParamSet(set)
		}
	})
}

// paramViewEnvs is the 参数 view's columns: every environment, in the
// matrix's order — not only the plan's. 参数集的编辑（WithApplies、WithShared、
// WithEnvValue……）要拿到全部环境才算得对：只给计划里那几列，「适用全部」会
// 被展开成只适用那几列，别的环境悄悄掉出去，或者被排除的受保护环境被悄悄
// 加回来（review C1）。
func (a *app) paramViewEnvs() []config.Environment {
	return a.tableEnvs()
}
