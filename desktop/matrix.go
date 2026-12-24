package main

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/core/report"
	"github.com/morn/buoy/desktop/theme"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
//
// 这一屏是给测试人员看的，不是给协议实现者看的：文案里只有「通过 / 失败 /
// 超时 / 错误 / 阻塞」这类结论词，没有任何 MQTT 协议词汇。
// ---------------------------------------------------------------------------

func msgRowHeader() string  { return "用例" }
func msgNoEnvs() string     { return "这个计划里还没有环境" }
func msgNoEnvsHero() string { return "先告诉 Buoy 有哪些 broker" }
func msgOrConnectFirst() string {
	return "或者在工作台连一个，再存成环境"
}
func msgPlanNoCases() string { return "这个计划里没有用例" }
func msgEnvCount(n int) string {
	return fmt.Sprintf("%d 个环境", n)
}

func msgSummaryCounts(s engine.Summary) string {
	return fmt.Sprintf("通过 %d · 失败 %d · 超时 %d · 错误 %d · 阻塞 %d",
		s.Passed, s.Failed, s.TimedOut, s.Errored, s.Blocked)
}

// statusText is the word in a cell. 待定 is "this cell has no verdict yet";
// 未知 is "this build does not know this verdict" — they are deliberately
// different words, because one is a run that has not reached the cell and the
// other is a result this interface cannot interpret.
func statusText(s engine.Status) string {
	switch s {
	case engine.Pass:
		return "通过"
	case engine.Fail:
		return "失败"
	case engine.Timeout:
		return "超时"
	case engine.Error:
		return "错误"
	case engine.Blocked:
		return "阻塞"
	case engine.Skipped:
		return "跳过"
	case "":
		return "待定"
	}
	return "未知"
}

// msgCellLabel is the text assistive technology reads for one cell, and the
// tooltip the pointer reveals. A blocked cell carries the engine's reason:
// 「这一格没跑」本身不是结论，原因才是。
func msgCellLabel(rowLabel, targetLabel string, st cellState) string {
	base := fmt.Sprintf("%s · %s · %s", rowLabel, targetLabel, statusText(st.Status))
	if st.Note != "" {
		return base + "：" + st.Note
	}
	return base
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

// cellKey identifies one cell of the result matrix. The result is three
// dimensional — 用例 × 环境 × 客户端 — and all three belong in the key:
// dropping the client would make the runs of one case on one environment as
// two devices overwrite each other and show one of them as the whole truth.
// Client is the config client ID, "" for the anonymous run — the same
// convention as engine.CaseRun.Client.
type cellKey struct {
	CaseID string
	EnvID  string
	Client string
}

// cellState is what one cell knows about itself. The zero value is the
// pending cell: no verdict yet, which is what every cell is before a run.
//
// Note carries the engine's reason for a blocked cell (protected target not
// unlocked, or a required parameter missing). It is not decoration: without
// it a blocked cell is indistinguishable from a cell nobody looked at.
type cellState struct {
	Status engine.Status
	Note   string
}

// matrixCol is one column of the matrix: an environment run as one of its
// clients. An environment is as many columns as it has clients, each in
// turn; one with none is one anonymous column (Client "").
type matrixCol struct {
	EnvID  string
	Client string
}

// cell is the key of row caseID's cell in this column.
func (col matrixCol) cell(caseID string) cellKey {
	return cellKey{CaseID: caseID, EnvID: col.EnvID, Client: col.Client}
}

// envCols is e's columns: one per client, in its order; one anonymous
// column when it lists none.
func envCols(e config.Environment) []matrixCol {
	if len(e.Clients) == 0 {
		return []matrixCol{{EnvID: e.ID}}
	}
	out := make([]matrixCol, len(e.Clients))
	for i, id := range e.Clients {
		out[i] = matrixCol{EnvID: e.ID, Client: id}
	}
	return out
}

// matrixRow is one row of the matrix: one case, scored in every column.
type matrixRow struct {
	CaseID string
	Label  string
	// Cells holds this row's verdict per column. A column with no entry is
	// pending.
	Cells map[matrixCol]cellState
}

// matrixModel is the whole grid: the rows above, and the target columns they
// are scored against, in column order.
type matrixModel struct {
	Rows []matrixRow
	// Groups is the environments by region; Envs the same flattened, and
	// Cols their columns — an environment with several clients is several.
	Groups []envGroup
	Envs   []config.Environment
	Cols   []matrixCol
}

// buildMatrix builds the matrix for a plan from a finished run's cases.
// It is the entry point for results that arrive as a slice — a RunReport, or
// a report loaded from history.
//
// 实时运行走的是另一条路：引擎按格发事件，编排把它们写进 app.cells，视图直接
// 用 matrixFromCells 渲染。两条路共用同一个 cellState 和同一套排版逻辑，矩阵
// 的形状只有这一处定义。
func buildMatrix(lib *Library, p plan.Plan, runs []engine.CaseRun) matrixModel {
	return matrixFromCells(lib, p, cellsFromRuns(runs))
}

// runCell is the cell cr belongs to.
func runCell(cr engine.CaseRun) cellKey {
	return cellKey{CaseID: cr.CaseID, EnvID: cr.EnvID, Client: cr.Client}
}

// cellsFromRuns folds a slice of CaseRun into the per-cell map the matrix
// reads.
func cellsFromRuns(runs []engine.CaseRun) map[cellKey]cellState {
	if len(runs) == 0 {
		return nil
	}
	cells := make(map[cellKey]cellState, len(runs))
	for _, cr := range runs {
		cells[runCell(cr)] = cellState{Status: cr.Status, Note: cr.Note}
	}
	return cells
}

// matrixFromCells lays out the grid for one plan: rows are the plan's cases
// in library order, columns are the plan's environments grouped by region,
// each split into its clients (envCols).
func matrixFromCells(lib *Library, p plan.Plan, cells map[cellKey]cellState) matrixModel {
	var m matrixModel
	if lib == nil {
		return m
	}
	m.Groups = groupEnvs(lib.Cfg, lib.PlanEnvs(p))
	m.Envs = flattenGroups(m.Groups)
	for _, e := range m.Envs {
		m.Cols = append(m.Cols, envCols(e)...)
	}
	for _, cs := range lib.PlanCases(p) {
		label := cs.Name
		if label == "" {
			label = cs.ID
		}
		row := matrixRow{CaseID: cs.ID, Label: label, Cells: make(map[matrixCol]cellState, len(m.Cols))}
		for _, col := range m.Cols {
			row.Cells[col] = cells[col.cell(cs.ID)]
		}
		m.Rows = append(m.Rows, row)
	}
	return m
}

// columnOrder is targets in column order (groupEnvs): the matrix and the
// plan draw environments in one order, 「列 = 环境」学一次通两处.
func columnOrder(cfg *config.Config, targets []config.Environment) []config.Environment {
	return flattenGroups(groupEnvs(cfg, targets))
}

// ---------------------------------------------------------------------------
// Colors
// ---------------------------------------------------------------------------

// statusColor is the color of one cell.
//
// 它是 engine 的枚举和配色之间唯一的接头，而且方向是单向的：theme 包给出
// 「通过是什么颜色」，这里回答「engine.Pass 算通过」。反过来把 engine.Status
// 搬进 theme，就等于让配色包跟着执行引擎一起改。
//
// 未知状态返回中性色，这是一条红线。core 以后新增的 Status 在这里会落到
// default 分支；把一个没人知道结论的格子涂成绿色，等于告诉测试人员「这里没
// 问题」。engine 的 summarize 和 report 的汇总都刻意不猜未知状态，渲染层同样
// 不许猜，尤其不许猜成「通过」。
//
// 颜色从不单独承载结论：每一格同时写着状态词（statusText），色觉障碍用户和
// 截图里的灰度都读得出来。
func statusColor(sc theme.StatusColors, s engine.Status) ui.Color {
	switch s {
	case engine.Pass:
		return sc.Pass
	case engine.Fail:
		return sc.Fail
	case engine.Timeout:
		return sc.Timeout
	case engine.Error:
		// Distinct from Fail: an error is "the run could not reach a
		// verdict", not "the verdict is no".
		return sc.Error
	case engine.Blocked:
		return sc.Blocked
	case engine.Skipped:
		return sc.Skipped
	}
	// Unknown, and the pending cell: neutral. Never the pass color.
	return sc.Pending
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

// matrixView is the main screen: the inspection result matrix. Rows are
// cases, columns are environments × their clients. A plan that has not been run shows
// the same grid with every cell pending, so the shape of the work is visible
// before anything runs.
//
// 横向策略：环境列宽度固定（matrixColumnWidth），不随窗口压缩。规模前提是
// 十几个环境以内，一屏放得下；超出时格子区自己横向滚动（matrixGrid 的
// ScrollHorizontal），行头一列留在原地，所以滚到第十二个环境时仍然知道看的
// 是哪一行。宁可滚动也不压缩：压扁到 40 像素的列谁也读不出「哪几格挂了」。
const (
	cellHeight float32 = 26
	// 色块是底色不是文字：0.18 在原先那套高饱和配色上够用，换到这套偏灰的
	// 暖色上就淡得看不出来了。两件事要一起调。
	cellBackgroundTint float32 = 0.24
)

func (a *app) matrixView(c *ui.Context) {
	rep := a.currentReport()
	scope := rep.Plan
	if rep.Archived {
		scope = plan.All() // 它的 Lib 里只有当时跑的那些
	}
	m := matrixFromCells(rep.Lib, scope, rep.Cells)
	// 换了计划、那一列不在了：它的连接层下钻跟着收起。
	if a.selectedConn != "" && !slices.ContainsFunc(m.Envs, func(e config.Environment) bool { return e.ID == a.selectedConn }) {
		a.selectedConn = ""
	}

	noEnvs := !rep.Archived && a.lib != nil && a.lib.Cfg != nil && len(a.lib.Cfg.Environments) == 0
	// 环境和用例都没有：只剩那句邀请。已经写了用例的，行照样列出来：人要
	// 看得到用例载入了（原有规则）。
	blank := noEnvs && len(m.Rows) == 0

	ui.Column(c).Fill().Gap(8).Children(func() {
		// 不跟着滚的这一截自己留右边；下面的滚动区铺到窗口边。
		ui.Column(c).Gap(8).Padding(0, pagePad, 0, 0).Children(func() {
			if rep.Archived {
				a.archiveBar(c)
			}
			a.summaryBar(c, rep, len(m.Envs))
			a.pickBar(c)
			// 一个环境都没有：这一屏的问题「各环境怎么样」无从谈起，先把人领去
			// 建第一个（spec §5.8）。
			if noEnvs {
				ui.Column(c).FillWidth().PaddingY(24).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, msgNoEnvsHero())
					if widget.PrimaryButton(c.Key("hero-new-env"), a.t(), msgNewEnv()).Clicked() {
						a.requestNewEnv("")
					}
					ui.Text(c, msgOrConnectFirst()).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted)
				})
			}
			if blank {
				return
			}
			// A plan without targets still shows its rows: the user has
			// written cases and needs to see that they loaded. Only the
			// columns are missing, and the hint says so.
			if len(m.Envs) == 0 {
				ui.Text(c, msgNoEnvs()).TextColor(c.Theme().TextMuted)
			}
			// 有环境没用例：列头和连接层照画（巡检照跑），用例区说用例从哪来。
			if len(m.Rows) == 0 && a.lib != nil && !rep.Archived {
				if len(a.lib.allCases()) == 0 {
					a.noCasesHero(c)
				} else {
					ui.Text(c, msgPlanNoCases()).TextColor(c.Theme().TextMuted)
				}
			}
		})
		if blank {
			return
		}

		// 网格和下钻一起纵向滚动：自绘网格自己不纵向滚。
		// 网格铺到边（它自己在横向滚动区里留白），下钻的面板才留右边。
		pageScroll(c).PaddingEnd(0).Children(func() {
			a.matrixGrid(c, rep, m)
			if a.selectedConn == "" && a.selectedCell == nil && a.selectedSeg == nil {
				return
			}
			ui.Column(c).Gap(8).Padding(8, a.besideDrawer(), 0, 0).Children(func() {
				// The drill-down chain: 哪几格挂了 → 别的环境怎么样 → 时间花在哪
				// 一步 → 这一步到底发生了什么. Each step appears only once the one above it has been
				// answered, so the screen never opens with three panels of nothing.
				if a.selectedConn != "" {
					a.connDetailView(c, a.selectedConn)
				}
				if a.selectedCell != nil {
					a.comparePanel(c, rep, m, *a.selectedCell)
					a.laneView(c, rep, *a.selectedCell)
				}
				if a.selectedSeg != nil {
					a.detailView(c, rep, a.selectedSeg.Cell, a.selectedSeg.StepIndex)
				}
			})
		})
	})
}

// matrixCell draws one cell: the status word on a tinted background, labeled
// for assistive technology and the tooltip with the full conclusion, reason
// included. Clicking a cell selects it for the swimlane drill-down below.
// colLabel names the column — the environment, and its client when it has
// several; peer marks a cell the selected one is compared with.
func (a *app) matrixCell(c *ui.Context, r matrixRow, col matrixCol, colLabel string, peer bool) {
	st := r.Cells[col]
	color := statusColor(a.t().Status, st.Status)
	label := msgCellLabel(r.Label, colLabel, st)

	// FillWidth：底色要铺满整格，不是只垫在那两个字下面。这一屏的问题是
	// 「哪几格挂了」，答案要在扫一眼的距离上成立；贴着字的一小块色斑在一
	// 米外什么也不是。Height 给固定值而不是让它跟着内容——各格高度不齐的
	// 一张表，扫起来比没有底色还累。
	box := ui.Box(c).
		FillWidth().
		Height(cellHeight).
		Background(color.Alpha(cellBackgroundTint)).
		Radius(a.t().Radius.Inner).
		Label(label).
		Tooltip(label).
		Children(func() {
			ui.Row(c).Fill().Center().Children(func() {
				ui.Text(c, statusText(st.Status)).SingleLine()
			})
		})

	k := col.cell(r.CaseID)
	switch {
	case a.selectedCell != nil && *a.selectedCell == k:
		box.Border(1, c.Theme().Accent)
	case peer:
		box.Border(1, c.Theme().TextMuted)
	}

	if box.Clicked() {
		// 抽屉开着时，点它那一列的格子是换个客户端看参数（lensClient），留着；
		// 点别的列就是去看别的了，关掉。
		if k.EnvID != a.drawerEnv {
			a.closeDrawer()
		}
		// Toggle: clicking the same cell again closes the lane.
		if a.selectedCell != nil && *a.selectedCell == k {
			a.selectedCell = nil
			a.selectedSeg = nil
		} else {
			a.selectedCell = &k
			a.selectedSeg = nil
			a.selectedConn = "" // 两种下钻一次只开一个
		}
	}
}

// summaryBar is the one line above the matrix: how many targets the report's
// plan scores against, and the counts the engine produced.
//
// 数字取自 engine.Summary，不在视图里重算一遍：重算会悄悄和 engine 的口径分叉
// （未知状态怎么计、总数是不是各桶之和），而桶的定义是 engine 的事。
func (a *app) summaryBar(c *ui.Context, rep reportView, targets int) {
	ui.Row(c).Gap(12).Children(func() {
		ui.Text(c, msgEnvCount(targets)).SingleLine()
		// 没跑过就说没跑过：一排 0 像是已经有了结果。没有可跑的，下面的提示
		// 说明原因，这里不提跑不跑。
		text := ""
		switch {
		case a.running || rep.Summary.Total > 0:
			text = msgSummaryCounts(rep.Summary)
		case a.canRun():
			text = msgRunStateIdle()
		}
		if text != "" {
			ui.Text(c, text).SingleLine().TextColor(c.Theme().TextMuted)
		}
	})
	// 这个范围还没跑：运行前预检，点下去之前就知道会跑多少格、哪些格注定阻塞
	// （原计划页的那一块）。跑过之后格子本身就是答案。
	if a.running || rep.Ran || !a.canRun() {
		return
	}
	pf := a.planPreflight(rep.Plan)
	ui.Text(c, msgPlanPreflight(pf.Cases, pf.Envs, pf.Cols, pf.Cells)).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted)
	if pf.Blocked > 0 {
		ui.Text(c, msgPlanPreflightBlocked(pf.Blocked)).FontSize(a.t().Text.Meta).TextColor(c.Theme().Warning)
	}
	if ids := a.rolelessClients(rep.Plan); len(ids) > 0 {
		hint := a.linkButton(c.Key("roleless-hint"), msgRolelessClients(len(ids))).AlignSelf(ui.Start)
		if hint.Clicked() {
			a.showClient(ids[0])
		}
	}
}

// roleOf is the role col's client stands for in rep: the one it ran with,
// else the one it has now. 这一屏画的是一轮的结果：跑完再改角色，表头、描边和
// 对比都还按当时的说。
func (a *app) roleOf(rep reportView, col matrixCol) string {
	for _, cr := range rep.Runs {
		if cr.EnvID == col.EnvID && cr.Client == col.Client {
			return cr.ClientRole
		}
	}
	cl, _ := rep.Lib.Cfg.Client(col.Client)
	return cl.Role
}

// peerCols is the columns of m whose cells the one at k is compared with.
// 谁和谁比由 report.Compare 说了算，描边和下面的对比不会是两套话。
//
// 还没跑、正在跑时，没有结果的格子也描：先按没参与算进去。跑完（或取消）以后
// 没有结果的列是后来才加的，对比里没有它。
func (a *app) peerCols(rep reportView, m matrixModel, k cellKey) map[matrixCol]bool {
	if a.lib == nil {
		return nil
	}
	runs := rep.Runs
	if a.running || len(runs) == 0 {
		runs = slices.Clone(runs)
		for _, col := range m.Cols {
			if rep.findRun(col.cell(k.CaseID)) == nil {
				runs = append(runs, engine.CaseRun{CaseID: k.CaseID, EnvID: col.EnvID, Client: col.Client,
					ClientRole: a.roleOf(rep, col), Status: engine.Blocked})
			}
		}
	}
	cmp, _ := report.Compare(runs, report.Selection{EnvID: k.EnvID, CaseID: k.CaseID, Client: k.Client, StepIndex: report.WholeCase})
	out := map[matrixCol]bool{}
	for _, p := range cmp.Members {
		out[matrixCol{p.EnvID, p.Client}] = true
	}
	for _, e := range cmp.Excluded {
		if e.Status != "" { // 空的是没有这个角色的环境
			out[matrixCol{e.EnvID, e.Client}] = true
		}
	}
	delete(out, matrixCol{k.EnvID, k.Client})
	return out
}

// clientName is client id as shown, the ID itself when there is no such
// client (a reference the checks already report), 匿名 for "".
func clientName(cfg *config.Config, id string) string {
	if id == "" {
		return msgAnonymous()
	}
	if cl, ok := cfg.Client(id); ok {
		return cl.DisplayName()
	}
	return id
}

func msgAnonymous() string { return "匿名" }
