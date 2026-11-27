package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/paramset"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgNoParamSets() string {
	return "还没有参数集，点侧栏「参数集」右边的 + 新建一个"
}
func msgNewParamSet() string         { return "新建参数集" }
func msgNewParamSetName() string     { return "新参数集" }
func msgParamSetName() string        { return "参数集名" }
func msgParamSetNameTaken() string   { return "已经有叫这个名字的参数集了" }
func msgCopyName(name string) string { return name + " 副本" }
func msgDeleteParamSetAsk(name string) string {
	return fmt.Sprintf("删除参数集「%s」？", name)
}
func msgCannotUndo() string { return "删了不能恢复" }
func msgParamSetsUnreadable() string {
	return "参数集文件读不出来，这一页先只读，免得保存时把原来的参数集冲掉"
}
func msgParamColumn() string { return "参数" }
func msgAppliesLabel(env string) string {
	return "在 " + env + " 上跑"
}
func msgAppliesLastOne() string { return "至少要在一个环境上跑" }
func msgNoEnvironments() string {
	return "还没有环境：在「结果」视图里点区域旁的 + 或「新建环境」"
}
func msgNoParams() string { return "这个参数集还没有参数" }
func msgAddParam() string { return "+ 添加参数" }
func msgParamKey() string { return "参数名" }
func msgBadParamKey() string {
	return "参数名只能用字母、数字和下划线，且不以数字开头"
}
func msgNoValue() string         { return "—" }
func msgEmptyValue() string      { return "（空）" }
func msgFromEnv() string         { return "环境给的" }
func msgFromDefault() string     { return "用例默认" }
func msgRequiredMissing() string { return "必填，未填" }
func msgConnectNeeds(env string) string {
	return "环境 " + env + " 的连接参数用到它"
}
func msgStepWillFail() string { return "未填，步骤会出错" }
func msgReadInSteps(cases []string) string {
	return "用例 " + strings.Join(cases, "、") + " 的步骤直接读它，没有声明默认值"
}
func envOverride(e config.Environment, v string) string {
	return e.DisplayName() + " 的 " + v
}
func msgOverridesEnvParams(over []string) string {
	return "盖过了环境参数：" + strings.Join(over, "、")
}
func msgUnusedParam() string { return "没有用例用到" }
func msgUnusedParamHint() string {
	return "没有哪条用例声明或引用它，环境的连接参数里也没用到——是不是拼错了"
}
func msgRemoveParam(k string) string { return "删掉参数 " + k }
func msgMakePerEnv() string          { return "按环境分开" }
func msgMakeShared() string          { return "合并成共用" }
func msgMakePerEnvHint() string {
	return "每个环境各给各的值；现在的值先抄到每个环境"
}
func msgMakeSharedHint() string {
	return "所有环境用同一个值；各环境的值要先一样"
}
func msgCannotMakeShared() string {
	return "各环境的值不一样，先改成一样再切成共用"
}
func msgEditCell(key, env string) string {
	if env == "" {
		return "编辑 " + key
	}
	return "编辑 " + key + " 在 " + env + " 的值"
}

// envHeaderLabel is what a column header of the parameter-set table is
// called: which environment the column is, and whether it is protected.
func envHeaderLabel(e config.Environment) string {
	s := e.DisplayName()
	if e.Protected {
		s = "🔒 " + s
	}
	return s
}
func msgOpenEnv() string { return "在右侧看它的连接设置" }

// ---------------------------------------------------------------------------
// State
// ---------------------------------------------------------------------------

// paramSetEditing is what the 参数 view is in the middle of: a name or a
// value being typed, a menu open, a delete waiting for its yes. At most one
// input shows at a time — starting one drops the others.
type paramSetEditing struct {
	// rename is the set being renamed in place, by ID.
	rename      string
	renameDraft string
	renameEdit  inPlaceEdit

	// set is the set the fields below belong to, by ID: picking another set
	// in the sidebar drops them.
	set string
	// cell is the value being edited: its key and environment, env "" for
	// a shared value.
	cell      *cellRef
	cellDraft string
	cellEdit  inPlaceEdit
	// key is the parameter being renamed, "" for none; adding is set while
	// the + 参数 row is an input.
	key      string
	keyDraft string
	keyEdit  inPlaceEdit
	adding   bool
	// pending is the new parameter whose name is typed and whose value is
	// being typed (in cellDraft). It is not in the set yet: name and value
	// are saved together, and abandoning the value drops the name too.
	//
	// 不能名字一回车就存成空串：参数集的值排在环境参数和用例默认值之上，
	// 一个没填完的 k: "" 会把它们悄悄盖成空。
	pending string
	// pendingPerEnv is set once the new parameter was switched to 按环境:
	// pendingEnv is the environment whose value is being typed (in
	// cellDraft), pendingVals what the others got so far.
	pendingPerEnv bool
	pendingEnv    string
	pendingVals   map[string]string
	// cellInit asks the input of cell to start from the value the cell
	// shows, which only that cell knows: set when Tab or the 按环境 switch
	// moves the input to a cell.
	cellInit bool

	// added is the keys added on this page since the set was picked, in the
	// order they were added: they stay at the bottom, where they were typed,
	// instead of jumping to their place in the sorted rows. 换一个参数集再
	// 回来，它们才归位。
	added []string

	// saveErr is why the last change could not be written, shown over the
	// table until the next change goes through.
	saveErr string

	// idCell is the identity cell being typed in (identity.go), idDraft
	// what it holds. A password typed is never shown back.
	idCell  *idRef
	idDraft string
	idEdit  inPlaceEdit
}

// cellRef is one value of the table: a key on an environment, or the
// shared value when env is "".
type cellRef struct{ key, env string }

// stopTyping drops every input of the table.
func (e *paramSetEditing) stopTyping() {
	e.cell, e.key, e.adding = nil, "", false
	e.idCell, e.idDraft = nil, ""
	e.dropPending()
}

// typing reports whether something is being typed in the table and not
// saved yet: a value, a name, a new parameter, an identity cell, a rename.
func (e *paramSetEditing) typing() bool {
	return e.cell != nil || e.key != "" || e.adding || e.pending != "" || e.idCell != nil || e.rename != ""
}

// dropPending forgets the new parameter being typed, values and all.
func (e *paramSetEditing) dropPending() {
	e.pending, e.pendingPerEnv, e.pendingEnv, e.pendingVals = "", false, "", nil
}

// paramKeyRe is what a parameter's name may be: it is written in templates
// as {{params.<name>}}.
var paramKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ---------------------------------------------------------------------------
// Saving
// ---------------------------------------------------------------------------

// paramSetsWritable reports whether the page may change the sets: there is
// a library, and its paramsets.yaml did not fail to load.
func (a *app) paramSetsWritable() bool {
	return a.lib != nil && a.lib.ParamSetsErr == nil
}

// saveParamSets writes sets and, once they are on disk, makes them the
// library's. A failure leaves what is loaded as it was and says why.
//
// 不走 reload：重新载入会取消正在跑的那一轮、清掉本轮解锁和环境面板——改一格
// 值不该有这些代价。运行在开始时就拿走了它要的参数集，换掉这个切片不影响它。
func (a *app) saveParamSets(sets []paramset.Set) bool {
	if !a.paramSetsWritable() {
		return false
	}
	if err := paramset.Save(a.lib.Dir, sets); err != nil {
		a.paramSets.saveErr = err.Error()
		return false
	}
	a.paramSets.saveErr = ""
	a.lib.ParamSets = sets
	return true
}

// saveSet replaces the set with set's ID by set and saves.
func (a *app) saveSet(set paramset.Set) bool {
	sets := slicesClone(a.lib.ParamSets)
	for i := range sets {
		if sets[i].ID == set.ID {
			sets[i] = set
		}
	}
	return a.saveParamSets(sets)
}

func slicesClone(s []paramset.Set) []paramset.Set {
	return append([]paramset.Set(nil), s...)
}

// envIDs is every environment's ID, in the table's column order.
func envIDs(envs []config.Environment) []string {
	out := make([]string, len(envs))
	for i, e := range envs {
		out[i] = e.ID
	}
	return out
}

// tableEnvs is the table's columns: every environment, grouped by region.
func (a *app) tableEnvs() []config.Environment {
	if a.lib == nil || a.lib.Cfg == nil {
		return nil
	}
	return groupEnvsByRegion(a.lib.Cfg.Environments)
}

// ---------------------------------------------------------------------------
// Sidebar
// ---------------------------------------------------------------------------

func paramSetLabel(ps paramset.Set) string {
	if ps.Name != "" {
		return ps.Name
	}
	return ps.ID
}

// newParamSet adds an empty set, selects it and opens its name for typing.
func (a *app) newParamSet() {
	name := msgNewParamSetName()
	for n := 2; a.paramSetNameTaken(name, ""); n++ {
		name = msgNewParamSetName() + " " + strconv.Itoa(n)
	}
	ps := paramset.Set{ID: paramset.NewID(a.lib.ParamSets), Name: name}
	if !a.saveParamSets(append(slicesClone(a.lib.ParamSets), ps)) {
		return
	}
	a.paramSetSel = ps.ID
	a.startParamSetRename(ps)
}

// copyParamSet adds a copy of ps right after it, with every value it has,
// selects it and opens its name for typing: a copy is made to become
// something else, and the first thing to change is what it is called.
func (a *app) copyParamSet(ps paramset.Set) {
	cp := ps.Copy(paramset.NewID(a.lib.ParamSets))
	base := msgCopyName(paramSetLabel(ps))
	cp.Name = base
	for n := 2; a.paramSetNameTaken(cp.Name, ""); n++ {
		cp.Name = base + " " + strconv.Itoa(n)
	}
	var sets []paramset.Set
	for _, s := range a.lib.ParamSets {
		sets = append(sets, s)
		if s.ID == ps.ID {
			sets = append(sets, cp)
		}
	}
	if !a.saveParamSets(sets) {
		return
	}
	// 密码按参数集 ID 存，副本换了 ID：抄过去，不然副本的身份个个「未设置」。
	for _, l := range a.setLayers() {
		a.reportErr(a.copyPassword(setLayerKey(ps.ID, l.env), setLayerKey(cp.ID, l.env), l.protected))
	}
	a.paramSetSel = cp.ID
	a.startParamSetRename(cp)
}

// setLayer is one layer a set's password can be kept for: env "" for its
// every-environment layer, else its layer on env.
type setLayer struct {
	env       string
	protected bool
}

// setLayers is every layer a set's password can be kept for (setLayerKey
// names its key).
func (a *app) setLayers() []setLayer {
	out := []setLayer{{}}
	if a.lib.Cfg != nil {
		for _, e := range a.lib.Cfg.Environments {
			out = append(out, setLayer{env: e.ID, protected: e.Protected})
		}
	}
	return out
}

func (a *app) startParamSetRename(ps paramset.Set) {
	a.paramSets.rename, a.paramSets.renameEdit = ps.ID, inPlaceEdit{}
	a.paramSets.renameDraft = paramSetLabel(ps)
}

func (a *app) commitParamSetRename(ps paramset.Set) {
	e := &a.paramSets
	name := strings.TrimSpace(e.renameDraft)
	if a.paramSetNameTaken(name, ps.ID) {
		e.renameEdit.err = msgParamSetNameTaken()
		return
	}
	ps.Name = name
	if a.saveSet(ps) {
		e.rename = ""
	}
}

// paramSetNameTaken reports whether a set other than except is shown as name.
func (a *app) paramSetNameTaken(name, except string) bool {
	for _, ps := range a.lib.ParamSets {
		if ps.ID != except && paramSetLabel(ps) == name {
			return true
		}
	}
	return false
}

// deleteParamSet removes the set and forgets it wherever it was picked.
func (a *app) deleteParamSet(id string) {
	var sets []paramset.Set
	for _, ps := range a.lib.ParamSets {
		if ps.ID != id {
			sets = append(sets, ps)
		}
	}
	if !a.saveParamSets(sets) {
		return
	}
	for _, l := range a.setLayers() {
		a.reportErr(a.deletePassword(setLayerKey(id, l.env)))
	}
	delete(a.selectedSets, id)
	// 删的是唯一选中的那个（取消勾选别的得来的透镜）：剩下的都是 false，
	// 等于一组都没选——回到全选，别让下一轮无参数集可跑（review I1）。
	if _, ok := a.runParamSets(); !ok {
		a.selectedSets = nil
	}
	if a.paramSetSel == id {
		a.paramSetSel = ""
	}
}

// selectedParamSet is the set the page shows: the one picked in the sidebar,
// or the first one when nothing (or something since removed) is picked.
func (a *app) selectedParamSet() (paramset.Set, bool) {
	if a.lib == nil || len(a.lib.ParamSets) == 0 {
		return paramset.Set{}, false
	}
	for _, ps := range a.lib.ParamSets {
		if ps.ID == a.paramSetSel {
			return ps, true
		}
	}
	return a.lib.ParamSets[0], true
}

// ---------------------------------------------------------------------------
// Page
// ---------------------------------------------------------------------------

const (
	paramKeyColumnWidth float32 = 160
	paramEnvColumnWidth float32 = 190
	paramColumnGap      float32 = 8
	// paramMenuWidth is the room at a row's end for its ×, kept even while
	// the × is hidden so the row does not shift when it shows.
	paramMenuWidth float32 = 20
	// paramModeWidth is the room before the × for 按环境分开 / 合并成共用
	// switch, kept like paramMenuWidth while the switch is hidden.
	paramModeWidth  float32 = 96
	paramModeHeight float32 = 24
)

// cellBox is the box a value or a key is shown in, which its input keeps.
//
// 行本身不留上下内边距、高度全由格子撑：列之间的竖线要从上一道横线画到
// 下一道，行有内边距竖线就断成一截一截。
var cellBox = editBox{padX: 8, padY: 8}

// colLine is the hairline between two columns of the table, as wide as
// the gap it stands in and as tall as the row. A value given once for every
// environment has none between the environment columns: the cells merge,
// as in a spreadsheet, and that is what says the value spans them.
func (a *app) colLine(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(paramColumnGap).Shrink(0).AlignSelf(ui.Stretch).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(1).Grow(1).Background(t.Border)
	})
}

// colGap is the gap between the table's last column and the row's actions.
func colGap(c *ui.Context) { ui.Column(c).Width(paramColumnGap).Shrink(0) }

// tableWidth is how wide the table's rows are with n environment columns:
// the dividers are drawn this wide.
func tableWidth(n int) float32 {
	cols := float32(max(n, 1))
	return paramKeyColumnWidth + cols*(paramColumnGap+paramEnvColumnWidth) +
		paramColumnGap + paramModeWidth + paramColumnGap + paramMenuWidth
}

// sharedWidth is how wide a shared value is: it spans every column.
func sharedWidth(n int) float32 {
	cols := float32(max(n, 1))
	return cols*paramEnvColumnWidth + (cols-1)*paramColumnGap
}

// askDeleteParamSet asks for the yes to delete ps.
func (a *app) askDeleteParamSet(ps paramset.Set) {
	a.askDelete(msgDeleteParamSetAsk(paramSetLabel(ps)), msgCannotUndo(), func() { a.deleteParamSet(ps.ID) })
}

// paramSetTable is the set as a table: a header of environments, one row per
// parameter and the 添加参数 row, a hairline between rows. editable is false
// with no set, or while the file cannot be saved.
//
// 表格不用外框按钮、不用一排排勾选框：原先列头是三个带边框的大按钮，下面再
// 一行橙色勾选框，满屏都是控件，值反倒不显眼。现在列头是字，能点的地方悬停
// 才显出来；「在不在这个环境上跑」的勾选框收进列头、紧挨环境名。
func (a *app) paramSetTable(c *ui.Context, set paramset.Set, editable bool, envs []config.Environment) {
	t := c.Theme()
	ids := envIDs(envs)
	w := tableWidth(len(envs))
	divider := func() { ui.Column(c).Height(1).Width(w).Background(t.Border).Shrink(0) }
	a.card(c, ui.Column(c).PaddingX(8).PaddingY(4).AlignItems(ui.Start)).Children(func() {
		a.tableHeader(c, set, editable, envs, ids)
		divider()
		if len(envs) == 0 {
			ui.Text(c, msgNoEnvironments()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).
				PaddingX(cellBox.padX).PaddingY(cellBox.padY)
		}

		if set.ID != "" {
			a.identityRows(c, set, editable, envs, divider)
		}
		needs := a.paramNeeds(set)
		keys := tableKeys(set, needs, a.paramSets.added, a.paramSets.pending)
		if len(keys) == 0 && !a.paramSets.adding && a.paramSets.pending == "" {
			ui.Text(c, msgNoParams()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).
				PaddingX(cellBox.padX).PaddingY(cellBox.padY)
		}
		unused := a.unusedParamKeys(set)
		for i, k := range keys {
			if i > 0 {
				divider()
			}
			a.paramRow(c, set, k, needs[k], unused[k], editable, envs, ids)
		}
		if editable {
			if len(keys) > 0 {
				divider()
			}
			a.addParamRow(c, set, envs, ids)
		}
	})
}

// tableHeader is the row of environments. Each is the environment's name,
// which opens its panel, and while the set can be edited a check box in
// front of it saying whether the set runs there; the last one on cannot be
// turned off.
func (a *app) tableHeader(c *ui.Context, set paramset.Set, editable bool, envs []config.Environment, ids []string) {
	t := c.Theme()
	on := 0
	for _, e := range envs {
		if set.Applies(e.ID) {
			on++
		}
	}
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msgParamColumn()).Width(paramKeyColumnWidth).PaddingX(cellBox.padX).PaddingY(cellBox.padY).
			FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		for _, e := range envs {
			a.colLine(c)
			ui.Row(c).Width(paramEnvColumnWidth).Gap(2).AlignItems(ui.Center).Children(func() {
				if editable {
					applies := set.Applies(e.ID)
					checked := applies
					last := applies && on == 1
					cb := ui.Checkbox(c.Key("applies-"+e.ID), &checked, "").
						Label(msgAppliesLabel(e.DisplayName())).Disabled(last).
						Margin(0, 0, 0, cellBox.padX).Shrink(0)
					if last {
						cb.Tooltip(msgAppliesLastOne())
					}
					if checked != applies {
						a.saveSet(set.WithApplies(e.ID, checked, ids))
					}
				}
				a.envHeaderButton(c, e)
			})
		}
	})
}

// envHeaderButton is an environment's name in the table's header: it opens
// the environment's drawer.
func (a *app) envHeaderButton(c *ui.Context, e config.Environment) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("env-col-" + e.ID)).Grow(1).MinWidth(0).Justify(ui.Start).
		PaddingX(a.t().Control.Quiet.X).PaddingY(cellBox.padY).Radius(t.Radius).Label(envHeaderLabel(e)).
		Tooltip(msgOpenEnv())
	if b.Hovered() {
		b.Background(a.t().Fill.Hover)
	}
	b.Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).MinWidth(0).Children(func() {
			if e.Protected {
				ui.Text(c, "🔒").FontSize(a.t().Text.Meta).Shrink(0)
			}
			ui.Text(c, e.DisplayName()).FontSize(a.t().Text.Body).FontWeight(600).
				SingleLine().Shrink(1).MinWidth(0)
			// 没填地址的环境连不上：列头就得让人看见，不用等跑一轮全红才发现。
			if e.Connect.Host == "" {
				ui.Column(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Danger).
					Label(msgEnvNoHost()).Tooltip(msgEnvNoHost())
			}
		})
	})
	if b.Clicked() {
		// 环境在矩阵的抽屉里看和改（主界面改版 spec §5.4）。
		a.section = "reports"
		a.requestDrawer(e.ID)
	}
}

// unusedParamKeys is the keys of set no case or environment reads, worked
// out every frame so a rename or a delete shows at once.
//
// 一条用例都没有时什么都不标：那时每个键都「没用到」，标出来只是噪音，
// 说明不了拼没拼错。
func (a *app) unusedParamKeys(set paramset.Set) map[string]bool {
	cases := a.lib.allCases()
	if len(cases) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, k := range paramset.UnusedKeys(set, a.paramNeeds(set)) {
		out[k] = true
	}
	return out
}

// paramRow is one parameter: its name, then its shared value across every
// column, or one value per column. Its 共用 / 按环境 switch and × show while
// the pointer is on the row, or one of its values is being typed, and the
// set gives the parameter: one only a case declares has nothing to switch
// or delete.
//
// 一格没给值时显示到时候真正会用的值，淡显：环境共用参数给的、用例声明的
// 默认值，或者「必填，未填」。空着的一格不该让人猜它会是什么。
func (a *app) paramRow(c *ui.Context, set paramset.Set, k string, need paramset.Need, unused, editable bool, envs []config.Environment, ids []string) {
	t := c.Theme()
	given := set.HasKey(k)
	row := ui.Row(c).AlignItems(ui.Center)
	editing := a.paramSets.cell != nil && a.paramSets.cell.key == k
	showMenu := editable && given && (row.Hovered() || editing)
	row.Children(func() {
		a.paramKeyCell(c, k, set, need, given, unused, editable)
		a.colLine(c)
		switch {
		case set.IsShared(k):
			// 共用值是横跨所有列的一格，中间没有竖线：合并单元格。
			v := set.Params[k]
			show := cellText{text: v, note: overridesNote(k, v, envs, set)}
			if v == "" {
				show.text, show.tone = msgEmptyValue(), toneMuted
			}
			a.valueCell(c, set, cellRef{key: k}, show, sharedWidth(len(envs)), editable, ids)
		case !given && sameFallback(k, need, envs, set):
			// 参数集还没给、各环境到时候用的又是同一个值：一格横跨，填了就是
			// 共用值。
			show := fallbackText(k, need, firstApplicable(envs, set))
			a.valueCell(c, set, cellRef{key: k}, show, sharedWidth(len(envs)), editable, ids)
		default:
			for i, e := range envs {
				if i > 0 {
					a.colLine(c)
				}
				if !set.Applies(e.ID) {
					ui.Text(c, msgNotApplicable()).Width(paramEnvColumnWidth).
						PaddingX(cellBox.padX).PaddingY(cellBox.padY).
						FontSize(a.t().Text.Body).TextColor(t.TextMuted).SingleLine()
					continue
				}
				v, ok := set.Environments[e.ID][k]
				show := cellText{text: v}
				if !ok {
					show = fallbackText(k, need, &e)
				}
				a.valueCell(c, set, cellRef{key: k, env: e.ID}, show, paramEnvColumnWidth, editable, ids)
			}
		}
		// 最后一列之后不画竖线：画了，右边放开关和 × 的地方就像多出一列空的。
		colGap(c)
		if showMenu {
			a.paramModeSwitch(c, k, set.IsShared(k), ids)
			colGap(c)
			a.removeParamButton(c, set, k, ids)
		} else {
			ui.Column(c).Width(paramModeWidth + paramColumnGap + paramMenuWidth).Shrink(0)
		}
	})
}

// paramNeeds is every parameter the library reads when it runs set
// (paramset.Needs): the table's rows besides the keys the set gives.
func (a *app) paramNeeds(set paramset.Set) map[string]paramset.Need {
	var envs []config.Environment
	if a.lib.Cfg != nil {
		envs = a.lib.Cfg.Environments
	}
	return paramset.Needs(envs, a.lib.allCases(), set)
}

// paramAbout is what hovering a parameter's name says about it: the case's
// label and description, else who reads it.
func paramAbout(need paramset.Need) string {
	switch {
	case need.About != "":
		return need.About
	case len(need.Undeclared) > 0:
		return msgReadInSteps(need.Undeclared)
	case len(need.Connects) > 0:
		return msgConnectNeeds(slices.Sorted(maps.Keys(need.Connects))[0])
	}
	return ""
}

// tableKeys is the table's rows: every key the set gives and every one a
// case or a connection needs, sorted — one order, so a row does not jump
// when its first value is filled in — then the keys just added, in the
// order they were added, at the bottom where they were typed.
func tableKeys(set paramset.Set, needs map[string]paramset.Need, added []string, pending string) []string {
	// pending 由「添加参数」那一行自己画；用例读到的键也先让开，免得同名两行。
	late := map[string]bool{pending: pending != ""}
	for _, k := range added {
		late[k] = true
	}
	seen := map[string]bool{}
	var keys []string
	add := func(k string) {
		if !seen[k] && !late[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for k := range set.Params {
		add(k)
	}
	for _, vals := range set.Environments {
		for k := range vals {
			add(k)
		}
	}
	for k := range needs {
		add(k)
	}
	sort.Strings(keys)
	for _, k := range added {
		if _, read := needs[k]; set.HasKey(k) || read {
			keys = append(keys, k)
		}
	}
	return keys
}

// cellTone is how a cell's text reads.
type cellTone int

const (
	toneNormal cellTone = iota
	toneMuted           // not given here: what will be used instead, or nothing
	toneWarn            // required and nothing gives it: the cell will be blocked
)

// cellText is what a cell shows while it is not being edited. tag is a
// faint word at its right end.
type cellText struct {
	text string
	tone cellTone
	tag  string
	// value is, for a cell the set gives nothing, the value it will get
	// all the same: what its input starts from, and what committing it
	// unchanged leaves ungiven. Empty when nothing gives one.
	value string
	// note is said by a small dot after the text, on hover: something the
	// value does that the cell does not show.
	note string
}

// fallbackText is what a cell the set gives no value shows: the value it will
// get on e — the environment's shared parameter, then the case's default —
// or 必填，未填, or —. e is nil with no environment.
//
// 有用例的步骤没声明就读它时，别的用例声明的默认值不算数：默认值只落到声明它
// 的那条用例里，读它却没声明的那条照样渲染不出来。
func fallbackText(k string, need paramset.Need, e *config.Environment) cellText {
	if e != nil {
		if v, ok := e.Params[k]; ok {
			return cellText{text: v, tone: toneMuted, tag: msgFromEnv(), value: v}
		}
	}
	switch {
	case need.Default != "" && len(need.Undeclared) == 0:
		return cellText{text: need.Default, tone: toneMuted, tag: msgFromDefault(), value: need.Default}
	case need.Required, e != nil && need.Connects[e.ID]:
		return cellText{text: msgRequiredMissing(), tone: toneWarn}
	case len(need.Undeclared) > 0:
		return cellText{text: msgStepWillFail(), tone: toneWarn}
	}
	return cellText{text: msgNoValue(), tone: toneMuted}
}

// overridesNote is, for the set's value v given on every environment, the
// environment parameters it overrides with a different value, as a note; ""
// when it overrides none.
//
// 参数集的「所有环境」值排在环境参数之上：alpha 的环境参数是 north，参数集
// 给了 cn，alpha 上跑的就是 cn。表格里只有一格 cn，north 被盖掉却看不见。
func overridesNote(k, v string, envs []config.Environment, set paramset.Set) string {
	var over []string
	for _, e := range envs {
		if ev, ok := e.Params[k]; ok && ev != v && set.Applies(e.ID) {
			over = append(over, envOverride(e, ev))
		}
	}
	if len(over) == 0 {
		return ""
	}
	return msgOverridesEnvParams(over)
}

// sameFallback reports whether every environment the set runs on falls back
// to the same value for k, so the row can be one spanning cell.
func sameFallback(k string, need paramset.Need, envs []config.Environment, set paramset.Set) bool {
	var first *cellText
	for i := range envs {
		if !set.Applies(envs[i].ID) {
			continue
		}
		ft := fallbackText(k, need, &envs[i])
		if first == nil {
			first = &ft
		} else if *first != ft {
			return false
		}
	}
	return true
}

// firstApplicable is the first environment the set runs on, nil for none.
func firstApplicable(envs []config.Environment, set paramset.Set) *config.Environment {
	for i := range envs {
		if set.Applies(envs[i].ID) {
			return &envs[i]
		}
	}
	return nil
}

// paramKeyCell is a parameter's name. Clicking a name the set gives renames
// it; a name only a case declares is the case's, and is not renamed here.
// unused puts a small warning dot after the name, explained on hover.
//
// 不在名字下面另起一行写「没有用例用到」：那一行会比别的行高，表格参差不齐。
func (a *app) paramKeyCell(c *ui.Context, k string, set paramset.Set, need paramset.Need, given, unused, editable bool) {
	t := c.Theme()
	e := &a.paramSets
	if e.key == k {
		switch a.inPlaceInput(c, "ps-key-"+k, k, &e.keyDraft, cellBox, &e.keyEdit, func(in ui.Element) {
			in.Width(paramKeyColumnWidth).Label(msgParamKey())
		}) {
		case editCancel, editEmpty:
			e.key = ""
		case editCommit:
			to := strings.TrimSpace(e.keyDraft)
			if !paramKeyRe.MatchString(to) {
				e.keyEdit.err = msgBadParamKey()
				return
			}
			renamed, err := set.WithKeyRenamed(k, to)
			if err != nil {
				e.keyEdit.err = err.Error()
				return
			}
			if a.saveSet(renamed) {
				e.key = ""
				for i := range e.added {
					if e.added[i] == k {
						e.added[i] = to // 改了名的新参数留在原地
					}
				}
			}
		}
		return
	}
	content := func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			name := ui.Text(c, k).FontSize(a.t().Text.Body).SingleLine().Shrink(1).MinWidth(0)
			if about := paramAbout(need); about != "" {
				name.Tooltip(about)
			}
			if unused {
				ui.Column(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Warning).
					Label(msgUnusedParam()).Tooltip(msgUnusedParamHint())
			}
		})
	}
	if !editable || !given {
		ui.Row(c).Width(paramKeyColumnWidth).PaddingX(cellBox.padX).PaddingY(cellBox.padY).Children(content)
		return
	}
	b := a.cellButton(c, "ps-keycell-"+k, k, paramKeyColumnWidth)
	b.Children(content)
	if b.Clicked() {
		e.stopTyping()
		e.key, e.keyDraft, e.keyEdit = k, k, inPlaceEdit{}
	}
}

// valueCell is one value, which show says how to read. Clicked, its input
// starts from the value the set gives there, or for one it gives nothing the
// value the cell will get all the same (show.value), to change from there.
// Emptying a per-environment value removes it, emptying a shared one leaves
// it the empty string.
func (a *app) valueCell(c *ui.Context, set paramset.Set, ref cellRef, show cellText, w float32, editable bool, ids []string) {
	e := &a.paramSets
	v, given := set.Params[ref.key], set.HasKey(ref.key)
	if ref.env != "" {
		v, given = set.Environments[ref.env][ref.key]
	}
	if !given {
		v = show.value
	}
	if e.cell != nil && *e.cell == ref {
		if e.cellInit {
			e.cellDraft, e.cellEdit, e.cellInit = v, inPlaceEdit{}, false
		}
		switch a.inPlaceInput(c, "ps-cell-"+ref.key+"@"+ref.env, "", &e.cellDraft, cellBox, &e.cellEdit, func(in ui.Element) {
			in.Width(w).Label(msgEditCell(ref.key, ref.env))
		}) {
		case editCancel:
			e.cell = nil
		case editCommit, editEmpty:
			changed := true
			var next paramset.Set
			switch {
			case !given && (strings.TrimSpace(e.cellDraft) == "" || e.cellDraft == show.value):
				// 没给过的参数什么都没填，或原样提交了到时候本来就会用的值：
				// 不平白多出一个空串，也不把默认值冻进参数集。
				changed = false
			case ref.env == "":
				next = set.WithShared(ref.key, e.cellDraft, ids)
			case strings.TrimSpace(e.cellDraft) == "":
				next = set.WithoutEnvValue(ref.key, ref.env, ids)
			default:
				next = set.WithEnvValue(ref.key, ref.env, e.cellDraft, ids)
			}
			if changed && !a.saveSet(next) {
				return
			}
			e.cell = nil
			// 按环境的一行，Tab 走到右边下一个环境那格；最后一格 Tab 收起。
			if e.cellEdit.ended == endTab && ref.env != "" {
				if env := nextEnv(ids, ref.env, set); env != "" {
					e.cell, e.cellInit = &cellRef{key: ref.key, env: env}, true
				}
			}
		}
		return
	}
	a.displayCell(c, "ps-cell-btn-"+ref.key+"@"+ref.env, msgEditCell(ref.key, ref.env), show, w, editable, func() {
		e.stopTyping()
		r := ref
		e.cell, e.cellDraft, e.cellEdit = &r, v, inPlaceEdit{}
	})
}

// pendingPerEnvCells is the new parameter's values per environment: an
// input in the one being typed, what the others got so far in the rest.
// Clicking another moves the input there, keeping what was typed.
func (a *app) pendingPerEnvCells(c *ui.Context, set paramset.Set, k string, envs []config.Environment, ids []string) {
	t := c.Theme()
	e := &a.paramSets
	for i, env := range envs {
		if i > 0 {
			a.colLine(c)
		}
		if !set.Applies(env.ID) {
			ui.Text(c, msgNotApplicable()).Width(paramEnvColumnWidth).
				PaddingX(cellBox.padX).PaddingY(cellBox.padY).
				FontSize(a.t().Text.Body).TextColor(t.TextMuted).SingleLine()
			continue
		}
		if env.ID != e.pendingEnv {
			v := e.pendingVals[env.ID]
			b := a.cellButton(c, "ps-add-cell-"+env.ID, msgEditCell(k, env.ID), paramEnvColumnWidth).KeepFocus()
			b.Children(func() {
				if v == "" {
					ui.Text(c, msgNoValue()).FontSize(a.t().Text.Body).TextColor(t.TextMuted)
				} else {
					ui.Text(c, v).FontSize(a.t().Text.Body).SingleLine()
				}
			})
			if b.Clicked() {
				e.pendingVals[e.pendingEnv] = e.cellDraft
				e.pendingEnv, e.cellDraft, e.cellEdit = env.ID, v, inPlaceEdit{}
			}
			continue
		}
		switch a.inPlaceInput(c, "ps-add-value@"+env.ID, "", &e.cellDraft, cellBox, &e.cellEdit, func(in ui.Element) {
			in.Width(paramEnvColumnWidth).Label(msgEditCell(k, env.ID))
		}) {
		case editCancel:
			e.dropPending()
			return
		case editCommit, editEmpty:
			e.pendingVals[env.ID] = e.cellDraft
			if e.cellEdit.ended == endTab {
				if next := nextEnv(ids, env.ID, set); next != "" {
					e.pendingEnv, e.cellDraft, e.cellEdit = next, e.pendingVals[next], inPlaceEdit{}
					continue
				}
			}
			// 填完了：给了值的环境连名字一起存；一个都没给就整行作废。
			next, filled := set, false
			for _, id := range ids {
				if v := e.pendingVals[id]; strings.TrimSpace(v) != "" && set.Applies(id) {
					next, filled = next.WithEnvValue(k, id, v, ids), true
				}
			}
			if filled {
				a.finishPending(next)
			} else {
				e.dropPending()
			}
			return
		}
	}
}

// finishPending saves the new parameter as next has it and, unless its
// value was committed by a click elsewhere, opens the name of the next.
func (a *app) finishPending(next paramset.Set) {
	e := &a.paramSets
	k := e.pending
	if !a.saveSet(next) {
		return
	}
	e.dropPending()
	e.added = append(e.added, k)
	if e.cellEdit.ended != endClick {
		e.adding, e.keyDraft, e.keyEdit = true, "", inPlaceEdit{}
	}
}

// switchPending turns the new parameter between one value and one per
// environment, as paramModeSwitch does a saved one: the value typed is
// copied to every environment; going back needs the values to agree.
func (a *app) switchPending(toShared bool, set paramset.Set, ids []string) {
	e := &a.paramSets
	if !toShared {
		e.pendingVals = map[string]string{}
		for _, id := range ids {
			if set.Applies(id) {
				e.pendingVals[id] = e.cellDraft
			}
		}
		e.pendingPerEnv, e.pendingEnv, e.cellEdit = true, nextEnv(ids, "", set), inPlaceEdit{}
		e.cellDraft = e.pendingVals[e.pendingEnv]
		return
	}
	e.pendingVals[e.pendingEnv] = e.cellDraft
	v, found := "", false
	for _, x := range e.pendingVals {
		if strings.TrimSpace(x) == "" {
			continue
		}
		if found && x != v {
			e.saveErr = msgCannotMakeShared()
			return
		}
		v, found = x, true
	}
	e.pendingPerEnv, e.pendingEnv, e.pendingVals = false, "", nil
	e.cellDraft, e.cellEdit = v, inPlaceEdit{}
}

// cellButton is a table cell that turns into an input when clicked: the
// same box as the input (cellBox), a faint background while pointed at.
func (a *app) cellButton(c *ui.Context, key, label string, w float32) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Width(w).Justify(ui.Start).
		PaddingX(cellBox.padX).PaddingY(cellBox.padY).Radius(t.Radius).Label(label)
	if b.Hovered() {
		b.Background(a.t().Fill.Hover)
	}
	return b
}

// removeParamButton is the × at the end of a parameter's row: it drops the
// parameter, every value it has, at once — the same × as an environment's
// parameters. 行尾原先是「⋯」菜单，开关搬出来后里面只剩删除一项，为它
// 多点一层菜单不值。
func (a *app) removeParamButton(c *ui.Context, set paramset.Set, k string, ids []string) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("ps-remove-" + k)).Width(paramMenuWidth).Shrink(0).Center().
		Radius(t.Radius).Label(msgRemoveParam(k)).Tooltip(msgRemoveParam(k))
	if b.Hovered() {
		b.Background(a.t().Fill.Hover)
	}
	b.Children(func() {
		ui.Text(c, "×").FontSize(a.t().Text.Body).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		a.paramSets.stopTyping()
		a.saveSet(set.WithoutKey(k, ids))
	}
}

// modeSwitch is the quiet action at a row's end that turns the value the
// other way: 按环境分开 on a shared value, 合并成共用 on one per
// environment. keep leaves the keyboard focus in the input being typed
// while it is clicked — the new parameter's value, which switching must not
// commit.
//
// 只写能做的那一个动作，不画「共用 | 按环境」分段开关：现在是哪种，表格
// 自己已经画出来了（横跨的一格带「所有环境」，或一列一格），开关再说一遍
// 只是多一个带框的重控件，比值还显眼。样子跟「+ 添加参数」一样淡。
func (a *app) modeSwitch(c *ui.Context, key, k string, shared, keep bool, change func(toShared bool)) {
	t := c.Theme()
	label, hint := msgMakePerEnv(), msgMakePerEnvHint()
	if !shared {
		label, hint = msgMakeShared(), msgMakeSharedHint()
	}
	ui.Row(c).Width(paramModeWidth).Shrink(0).Justify(ui.End).Children(func() {
		// 比一格矮，悬停时这一行不长高，下面的行也就不跳。
		b := ui.ButtonBase(c.Key(key)).Height(paramModeHeight).PaddingX(a.t().Control.Quiet.X).Center().
			Radius(t.Radius).Label(label).Tooltip(hint)
		if keep {
			b.KeepFocus()
		}
		if b.Hovered() {
			b.Background(a.t().Fill.Hover)
		}
		b.Children(func() {
			ui.Text(c, label).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine()
		})
		if b.Clicked() {
			change(!shared)
		}
	})
}

// paramModeSwitch turns a saved parameter between one value for every
// environment and one per environment.
//
// 共用 → 按环境：值抄到每个环境（PerEnv），接着打开第一个环境那格，Tab 往右
// 逐格改。按环境 → 共用：只在各环境的值一样时做——不一样就得扔掉别的，那要
// 用户自己先改成一样，这里说明为什么没切。
//
// 读最新的参数集，不用这一帧画表时拿到的：点开关的同一帧里，正在改的那格
// 可能刚因为失去焦点存过一次。
func (a *app) paramModeSwitch(c *ui.Context, k string, shared bool, ids []string) {
	e := &a.paramSets
	a.modeSwitch(c, "ps-mode-"+k, k, shared, false, func(toShared bool) {
		set, ok := a.selectedParamSet()
		if !ok {
			return
		}
		if toShared {
			v, ok := set.SharedValue(k)
			if !ok {
				e.saveErr = msgCannotMakeShared()
				return
			}
			a.saveSet(set.WithShared(k, v, ids))
			return
		}
		next := set.PerEnv(k, ids)
		if a.saveSet(next) {
			e.stopTyping()
			if env := nextEnv(ids, "", next); env != "" {
				e.cell, e.cellInit = &cellRef{key: k, env: env}, true
			}
		}
	})
}

// nextEnv is the first environment after env in ids that set runs on, or
// with env "" the first of all; "" when there is none.
func nextEnv(ids []string, env string, set paramset.Set) string {
	i := 0
	if env != "" {
		i = slices.Index(ids, env) + 1
	}
	for ; i < len(ids); i++ {
		if set.Applies(ids[i]) {
			return ids[i]
		}
	}
	return ""
}

// addParamRow is the 添加参数 row: a quiet button in the name column, the
// new parameter's name being typed, or — once the name is in — its value,
// one for every environment or, switched to 按环境 at the row's end, one per
// environment. The parameter is saved, name and values together, only once
// a value is given; Esc, or leaving every value empty, drops it.
//
// 连续录入：值用 Enter 或 Tab 提交后，紧接着出下一个参数名的框，一批参数
// 一路键盘敲完；名字框留空回车或 Esc 收起。按环境填时 Tab 往右走一格，
// 最后一格的 Tab 或任何一格的 Enter 才算这个参数填完。值是点了别处提交
// 的，就存下、不再出下一个框——人已经去做别的了。
func (a *app) addParamRow(c *ui.Context, set paramset.Set, envs []config.Environment, ids []string) {
	t := c.Theme()
	e := &a.paramSets
	if e.pending != "" {
		k := e.pending
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, k).FontSize(a.t().Text.Body).SingleLine().Width(paramKeyColumnWidth).
				PaddingX(cellBox.padX).PaddingY(cellBox.padY)
			a.colLine(c)
			if e.pendingPerEnv {
				a.pendingPerEnvCells(c, set, k, envs, ids)
			} else {
				switch a.inPlaceInput(c, "ps-add-value", "", &e.cellDraft, cellBox, &e.cellEdit, func(in ui.Element) {
					in.Width(sharedWidth(len(ids))).Label(msgEditCell(k, ""))
				}) {
				case editCancel, editEmpty:
					e.dropPending()
				case editCommit:
					a.finishPending(set.WithShared(k, e.cellDraft, ids))
				}
			}
			colGap(c)
			a.modeSwitch(c, "ps-add-mode", k, !e.pendingPerEnv, true, func(toShared bool) {
				a.switchPending(toShared, set, ids)
			})
			ui.Column(c).Width(paramColumnGap + paramMenuWidth).Shrink(0)
		})
		return
	}
	ui.Row(c).Children(func() {
		if !e.adding {
			b := a.cellButton(c, "ps-add-param", msgAddParam(), paramKeyColumnWidth)
			b.Children(func() {
				ui.Text(c, msgAddParam()).FontSize(a.t().Text.Body).TextColor(t.TextMuted)
			})
			if b.Clicked() {
				e.stopTyping()
				e.adding, e.keyDraft, e.keyEdit = true, "", inPlaceEdit{}
			}
			return
		}
		switch a.inPlaceInput(c, "ps-add-key", msgParamKey(), &e.keyDraft, cellBox, &e.keyEdit, func(in ui.Element) {
			in.Width(paramKeyColumnWidth).Label(msgParamKey())
		}) {
		case editCancel, editEmpty:
			e.adding = false
		case editCommit:
			k := strings.TrimSpace(e.keyDraft)
			switch {
			case !paramKeyRe.MatchString(k):
				e.keyEdit.err = msgBadParamKey()
			case set.HasKey(k):
				e.keyEdit.err = fmt.Sprintf("已经有参数 %s 了", k)
			default:
				// 名字定了接着填值：新参数就是为了给它一个值。先不存，值给了
				// 才连名字一起存。
				e.adding = false
				e.pending, e.cellDraft, e.cellEdit = k, "", inPlaceEdit{}
			}
		}
	})
}
