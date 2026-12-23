package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/desktop/widget"
)

func msgPlansTitle() string       { return "计划" }
func msgRenamePlan() string       { return "重命名" }
func msgDeletePlan() string       { return "删除" }
func msgPlanName() string         { return "计划名" }
func msgPlanNameTaken() string    { return "已经有叫这个名字的计划了" }
func msgPlanMenuTitle() string    { return "计划操作" }
func msgDeletePlanDetail() string { return "只删这个计划，用例和环境都还在" }
func msgDeletePlanAsk(name string) string {
	return fmt.Sprintf("删除计划「%s」？", name)
}
func msgPlanMore(name string) string { return "更多操作 " + name }
func msgSavePickAsPlan() string      { return "把当前选择存成计划…" }
func msgSavePickShort() string       { return "存成计划…" }
func msgNewPlanName() string         { return "新计划" }
func msgClearPick() string           { return "清除选择" }
func msgPickSummary(cases, envs int) string {
	return fmt.Sprintf("已选 %d 条用例 · %d 个环境", cases, envs)
}
func msgPlansReadOnly() string {
	return "计划文件读不出来，先只读，免得把文件里原来的计划冲掉"
}
func msgPlanPreflight(cases, targets, cols, cells int) string {
	if cols == targets {
		return fmt.Sprintf("跑一轮是 %d 条用例 × %d 个环境 = %d 格", cases, targets, cells)
	}
	return fmt.Sprintf("跑一轮是 %d 条用例 × %d 个环境（客户端轮流跑，共 %d 列）= %d 格", cases, targets, cols, cells)
}
func msgRolelessClients(n int) string {
	return fmt.Sprintf("%d 个客户端没设测试角色，不会参与跨环境对比", n)
}
func msgPlanPreflightBlocked(n int) string {
	return fmt.Sprintf("其中 %d 格会因缺少必填参数而阻塞", n)
}

// allPlanItemID stands for the built-in 全部 in the sidebar list. 全部's own
// ID is empty, and an empty selection is 「nothing selected」 to a Sidebar.
const allPlanItemID = "\x00all"

// ---------------------------------------------------------------------------
// 计划列表：矩阵侧栏下半部分的上一组（spec 2026-11-25 主界面改版 §4.1、§5.6）。
// 选中一项就是选中工具栏上的计划；改名、删除走行菜单；新计划从矩阵里 ⌘ 多选
// 存出来。
// ---------------------------------------------------------------------------

// planEditing is the plan list's editing state.
type planEditing struct {
	// saveErr is why the last write of plans.yaml failed, "" when it did not.
	saveErr string
	// menu is the row whose menu shows.
	menu widget.MenuState
	// rename is the plan being renamed, by ID, "" for none; renameDraft and
	// renameEdit are its input's text and state (see inPlaceInput).
	rename, renameDraft string
	renameEdit          inPlaceEdit
}

// plansWritable reports whether plans may be changed: there is a library,
// and its plans.yaml did not fail to load.
func (a *app) plansWritable() bool {
	return a.lib != nil && a.lib.PlansErr == nil
}

// savePlans writes ps and, once they are on disk, makes them the library's.
// A failure leaves what is loaded as it was and says why.
//
// 不走 reload：重新载入会取消正在跑的那一轮、清掉本轮解锁和抽屉——改个计划
// 名不该有这些代价。运行在开始时就拷走了它的计划（runPlan）。
func (a *app) savePlans(ps []plan.Plan) bool {
	if !a.plansWritable() {
		return false
	}
	if err := plan.Save(a.lib.Dir, ps); err != nil {
		a.plans.saveErr = err.Error()
		return false
	}
	a.plans.saveErr = ""
	a.lib.Plans = ps
	return true
}

// matrixList is the 矩阵 页's half of the sidebar: the plans, then the
// recent runs.
//
// 两组各是一个 ui.Sidebar：计划和报告同时各有一个「当前」，一个 Sidebar 只能
// 选中一项。计划组按内容高，最近运行占剩下的。
func (a *app) matrixList(c *ui.Context) {
	a.listGroups = 0
	a.planList(c)
	a.reportList(c)
}

// planList is the plan group of the matrix's sidebar list.
//
// 选中这里的一项就是选中工具栏上的计划，两处是同一个状态：矩阵回答的正是
// 「点跑一轮会跑什么」，看的和要跑的分成两份，就会出现「这里看的是冒烟，
// 跑的却是全量」。运行中不许换，理由同工具栏（见 planPicker）。
func (a *app) planList(c *ui.Context) {
	if a.lib == nil {
		return
	}
	t := c.Theme()
	sel := a.currentPlan().ID
	if sel == "" {
		sel = allPlanItemID
	}
	ui.Sidebar(c, &sel, func() {
		a.listGroup(c, msgPlansTitle(), "", func() {
			for _, p := range a.lib.PlanList() {
				a.planItem(c, p)
			}
			note, color := "", t.TextMuted
			switch {
			case a.lib.PlansErr != nil:
				note = msgPlansReadOnly()
			case a.plans.saveErr != "":
				note, color = a.plans.saveErr, t.Danger
			}
			if note != "" {
				ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(color).Wrap().PaddingX(t.Space(2))
			}
		})
	}).FillWidth().Shrink(1).MinHeight(minListHeight).Background(a.t().Chrome)
	if a.running {
		return
	}
	if sel == allPlanItemID {
		sel = ""
	}
	a.selectPlan(sel)
}

// minListHeight is how short either group of the matrix's sidebar list may
// get: a title and about three rows. 计划多了，计划组自己滚，不把最近运行挤出
// 窗口——那是回到本次运行的捷径。
const minListHeight float32 = 120

// planEditable reports whether p may be renamed or deleted now: not the
// built-in 全部, not while plans.yaml is unreadable, not while a run is in
// flight (the list is read-only then, like the toolbar's plan picker).
func (a *app) planEditable(p plan.Plan) bool {
	return p.ID != "" && a.plansWritable() && !a.running
}

// planItem is one row of the plan list. Like a saved connection's row: a
// 「⋯」 while the pointer is on it, the same menu on a right click, and a
// double click renames.
func (a *app) planItem(c *ui.Context, p plan.Plan) {
	e := &a.plans
	if p.ID != "" && e.rename == p.ID {
		a.planRenameRow(c, p)
		return
	}
	id := p.ID
	if id == "" {
		id = allPlanItemID
	}
	it := ui.SidebarItem(c, id, nil, p.Label())
	if !a.planEditable(p) {
		return
	}
	if it.Hovered() || e.menu.Shows(p.ID) {
		it.Children(func() {
			more := widget.MoreButton(c, a.t(), &e.menu, p.ID, "plan-more-"+p.ID, msgPlanMore(p.Label()))
			widget.MenuPopover(c, a.t(), &e.menu, p.ID, more, widget.MenuSpec{Title: msgPlanMenuTitle(), KeyPrefix: "plan-menu-",
				AlignEnd: true, EndFallback: a.sidebarW() - 22, Items: []widget.MenuItem{
					{Key: "rename", Label: msgRenamePlan(), Do: func() { a.startPlanRename(p.ID) }},
					{Key: "delete", Label: msgDeletePlan(), Danger: true, Do: func() { a.askDeletePlan(p.ID) }},
				}})
		})
	}
	if it.RightClicked() {
		e.menu.Open(p.ID)
	}
	if it.DoubleClicked() {
		a.startPlanRename(p.ID)
	}
}

// planRenameRow is a plan's row turned into an input holding its name:
// Enter or a click elsewhere takes the name, Esc puts the row back, an empty
// name changes nothing.
func (a *app) planRenameRow(c *ui.Context, p plan.Plan) {
	e := &a.plans
	switch a.inPlaceInput(c, "plan-rename-"+p.ID, p.Label(), &e.renameDraft, sideRowBox(c.Theme()), &e.renameEdit, func(in ui.Element) {
		in.FillWidth().Label(msgPlanName())
	}) {
	case editCancel, editEmpty:
		a.cancelPlanRename()
	case editCommit:
		a.commitPlanRename()
	}
}

// startPlanRename turns plan id's row into an input holding its name.
func (a *app) startPlanRename(id string) {
	for _, p := range a.lib.Plans {
		if p.ID == id {
			a.plans.menu.Close()
			a.plans.rename, a.plans.renameEdit = id, inPlaceEdit{}
			a.plans.renameDraft = p.Label()
			return
		}
	}
}

func (a *app) cancelPlanRename() {
	a.plans.rename, a.plans.renameEdit = "", inPlaceEdit{}
}

// commitPlanRename takes the draft as the plan's name. A name another plan —
// or 全部 — is shown as stays an error under the input, and nothing is
// written: two items called the same in the list cannot be told apart.
func (a *app) commitPlanRename() {
	e := &a.plans
	name := strings.TrimSpace(e.renameDraft)
	if a.planNameTaken(name, e.rename) {
		e.renameEdit.err = msgPlanNameTaken()
		return
	}
	ps := slices.Clone(a.lib.Plans)
	for i := range ps {
		if ps[i].ID == e.rename {
			ps[i].Name = name
		}
	}
	if a.savePlans(ps) {
		a.cancelPlanRename()
	}
}

// planNameTaken reports whether a plan other than except, 全部 included, is
// shown as name.
func (a *app) planNameTaken(name, except string) bool {
	for _, p := range a.lib.PlanList() {
		if p.ID != except && p.Label() == name {
			return true
		}
	}
	return false
}

// askDeletePlan asks before plan id is deleted.
func (a *app) askDeletePlan(id string) {
	p, ok := a.lib.FindPlan(id)
	if !ok || id == "" {
		return
	}
	a.askDelete(msgDeletePlanAsk(p.Label()), msgDeletePlanDetail(), func() { a.deletePlan(id) })
}

// deletePlan removes plan id from plans.yaml. The selection falls back to
// 全部 when it was the plan deleted; a run in flight keeps its own copy
// (runPlan) and is not touched.
func (a *app) deletePlan(id string) bool {
	ps := slices.DeleteFunc(slices.Clone(a.lib.Plans), func(p plan.Plan) bool { return p.ID == id })
	if !a.savePlans(ps) {
		return false
	}
	if a.selectedPlan == id {
		a.selectPlan("")
	}
	return true
}

// preflight is what 跑一轮 would produce with the plan selected right now:
// how many cases, targets and columns (targets × their clients), how many
// cells, and how many of them are bound to be blocked.
type preflight struct{ Cases, Envs, Cols, Cells, Blocked int }

// planPreflight counts p's cells the way the engine does.
func (a *app) planPreflight(p plan.Plan) preflight {
	cases := a.lib.PlanCases(p)
	targets := a.lib.PlanEnvs(p)
	out := preflight{Cases: len(cases), Envs: len(targets)}
	// 按引擎的口径数：每个环境按它的每个客户端各跑一遍；参数按 环境共用参数 →
	// 客户端参数 合并之后仍缺必填的才算阻塞（engine.CellScope，和跑的时候同一份）。
	for _, e := range targets {
		for _, col := range envCols(e) {
			out.Cols++
			var cl *config.Client
			if found, ok := a.lib.Cfg.Client(col.Client); ok {
				cl = &found
			}
			for _, cs := range cases {
				out.Cells++
				if _, err := engine.CellScope(e, cl, cs); err != nil {
					out.Blocked++
				}
			}
		}
	}
	return out
}

// rolelessClients is the clients of p's environments with no role that only
// one of them uses, in column order: nothing in another environment is
// compared with them. 只有一个环境时本来就没有对比，不提。
func (a *app) rolelessClients(p plan.Plan) []string {
	envs := columnOrder(a.lib.Cfg, a.lib.PlanEnvs(p))
	if len(envs) < 2 {
		return nil
	}
	used := map[string]int{}
	var order []string
	for _, e := range envs {
		for _, id := range e.Clients {
			if used[id]++; used[id] == 1 {
				order = append(order, id)
			}
		}
	}
	return slices.DeleteFunc(order, func(id string) bool {
		cl, ok := a.lib.Cfg.Client(id)
		return !ok || cl.Role != "" || used[id] > 1
	})
}

// planPick is the matrix's ⌘-click selection: the cases (by row head) and
// environments (by column head) a new plan would hold.
type planPick struct{ cases, envs map[string]bool }

func (p planPick) empty() bool { return len(p.cases) == 0 && len(p.envs) == 0 }

// togglePickCase adds case id to the pick, or takes it out. While a run is
// in flight nothing is picked: it could not be saved anyway.
func (a *app) togglePickCase(id string) { a.togglePick(&a.pick.cases, id) }

// togglePickEnv is togglePickCase for an environment.
func (a *app) togglePickEnv(id string) { a.togglePick(&a.pick.envs, id) }

func (a *app) togglePick(set *map[string]bool, id string) {
	if a.running {
		return
	}
	if *set == nil {
		*set = map[string]bool{}
	}
	if (*set)[id] {
		delete(*set, id)
	} else {
		(*set)[id] = true
	}
}

// canSavePick reports whether 「存成计划」 would do anything now.
func (a *app) canSavePick() bool {
	return !a.pick.empty() && a.plansWritable() && !a.running
}

// savePickAsPlan saves the pick as a new plan, selects it and opens its name
// for typing (a new plan is made to be named, like a new parameter set).
//
// 一维什么都没选，就沿用矩阵画着的计划的那一维：只 ⌘ 点了几列的人要的是「这些
// 用例在这几个环境上」，不是「所有用例」——那个计划本来就是全部时，那一维
// 照样是全部（空列表）。
func (a *app) savePickAsPlan() {
	if !a.canSavePick() {
		return
	}
	// 取矩阵正画着的计划，不是工具栏选中的那个：跑过一轮之后矩阵画的是那一轮
	// 的计划（runPlan），存档画的是存档的计划，人是对着画出来的行列在选。
	cur := a.shownReport().Plan
	p := plan.Plan{ID: plan.NewID(a.lib.Plans), Cases: slices.Clone(cur.Cases), Envs: slices.Clone(cur.Envs)}
	if len(a.pick.cases) > 0 {
		p.Cases = nil
		for _, cs := range a.lib.allCases() {
			if a.pick.cases[cs.ID] && !slices.Contains(p.Cases, cs.ID) {
				p.Cases = append(p.Cases, cs.ID)
			}
		}
	}
	if len(a.pick.envs) > 0 {
		p.Envs = nil
		for _, e := range a.lib.Cfg.Environments {
			if a.pick.envs[e.ID] {
				p.Envs = append(p.Envs, e.ID)
			}
		}
	}
	p.Name = msgNewPlanName()
	for n := 2; a.planNameTaken(p.Name, ""); n++ {
		p.Name = msgNewPlanName() + " " + strconv.Itoa(n)
	}
	if !a.savePlans(append(slices.Clone(a.lib.Plans), p)) {
		return
	}
	a.selectPlan(p.ID)
	a.startPlanRename(p.ID)
}

// pickBar is the line under the summary while something is ⌘-picked: what
// is picked, 存成计划…, and 清除选择. The same save is at the end of the
// plan picker (spec §5.1); this line is where the person doing the picking
// is looking.
func (a *app) pickBar(c *ui.Context) {
	if a.pick.empty() {
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msgPickSummary(len(a.pick.cases), len(a.pick.envs))).SingleLine().TextColor(c.Theme().TextMuted)
		if widget.Button(c.Key("save-pick"), a.t(), msgSavePickShort()).Disabled(!a.canSavePick()).Clicked() {
			a.savePickAsPlan()
		}
		if widget.Button(c.Key("clear-pick"), a.t(), msgClearPick()).Clicked() {
			a.pick = planPick{}
		}
	})
}
