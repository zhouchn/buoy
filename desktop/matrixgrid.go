package main

import (
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgUngrouped() string { return "未分组" }
func msgConnLayer() string { return "连接层" }
func msgConnUp() string    { return "可连" }
func msgConnDown() string  { return "连不上" }
func msgNoCheck() string   { return "—" }
func msgLatency(ms int64) string {
	return fmt.Sprintf("● %d ms", ms)
}
func msgEnvHeaderLabel(name string, unlocked bool) string {
	if unlocked {
		return "环境 " + name + "，" + msgUnlockedThisRun() + "，点开看详情"
	}
	return "环境 " + name + "，点开看详情"
}
func msgUnlockedThisRun() string   { return "本轮已解锁" }
func msgOpenInWorkbench() string   { return "在工作台打开" }
func msgCheckColumn() string       { return "巡检这一列" }
func msgCopyEnv() string           { return "复制环境" }
func msgHeadMenuTitle() string     { return "环境操作" }
func msgRowTip(name string) string { return name + "（⌘ 点击选中，可存成计划）" }
func msgClientsRow() string        { return "客户端" }

// msgRoleNow says a role was changed after the run shown.
func msgRoleNow(role string) string {
	if role == "" {
		return "（现在没有角色）"
	}
	return "（现在的角色是「" + role + "」）"
}

// ---------------------------------------------------------------------------
// 矩阵网格（主界面改版 spec §5.2）：列头是环境卡片，按区域分组；一个环境有
// 几个客户端就分几列，卡片横跨它们，下面一行写各列是哪个角色或客户端；再下一行是
// 巡检的连接层结论（按环境，巡检只用默认客户端）；其后每行一条用例。
//
// 不用 ui.Table：它的列头只能是一行字，放不下环境的状态。自己排：列宽固定，外面一层 ScrollHorizontal——宁可滚动也不压缩，压扁的列
// 谁也读不出「哪几格挂了」（原 matrixView 注释）。
// ---------------------------------------------------------------------------

const (
	matrixRowHeaderWidth float32 = 168
	matrixColumnWidth    float32 = 128
	matrixColumnGap      float32 = 4
	matrixRowGap         float32 = 4
	matrixBarRoom        float32 = 12 // 横向滚动条占的地方
	// 行高固定：行头一列和格子区是两棵树，靠同样的行高对齐。
	matrixRegionRowHeight float32 = 24
	matrixCardRowHeight   float32 = 44
)

// envGroup is the columns whose endpoint carries one value of the group-by
// tag. Value "" is 未分组. First is the group's first endpoint: a new
// environment made from the group's + connects to it.
type envGroup struct {
	Value string
	Envs  []config.Environment
}

// stageOf is e's stage: its endpoint's stage tag, or its env tag (old
// labels.env, kept as it was by the conversion, spec §5.9).
func stageOf(cfg *config.Config, e config.Environment) string {
	tags := cfg.EnvEndpoint(e).Tags
	if s := tags["stage"]; s != "" {
		return s
	}
	return tags["env"]
}

// groupEnvs groups envs by the group-by tag of their endpoint (cfg.GroupBy):
// values in order of first appearance, 未分组 always last; within a
// group by stage, then name.
func groupEnvs(cfg *config.Config, envs []config.Environment) []envGroup {
	key := cfg.GroupBy()
	var order []string
	by := map[string][]config.Environment{}
	for _, e := range envs {
		r := cfg.EnvEndpoint(e).Tags[key]
		if _, seen := by[r]; !seen && r != "" {
			order = append(order, r)
		}
		by[r] = append(by[r], e)
	}
	if _, ok := by[""]; ok {
		order = append(order, "")
	}
	out := make([]envGroup, 0, len(order))
	for _, r := range order {
		es := by[r]
		sort.SliceStable(es, func(i, j int) bool {
			si, sj := stageOf(cfg, es[i]), stageOf(cfg, es[j])
			if si != sj {
				return si < sj
			}
			return es[i].DisplayName() < es[j].DisplayName()
		})
		out = append(out, envGroup{Value: r, Envs: es})
	}
	return out
}

// flattenGroups is the columns of gs, left to right.
func flattenGroups(gs []envGroup) []config.Environment {
	var out []config.Environment
	for _, g := range gs {
		out = append(out, g.Envs...)
	}
	return out
}

// firstLine is s up to its first newline.
func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

// spanWidth is how wide n adjacent columns are, the gaps between them
// included.
func spanWidth(n int) float32 {
	return float32(n)*matrixColumnWidth + float32(max(n-1, 0))*matrixColumnGap
}

// colLabel is what column col is called in a cell's label: the environment,
// and the client when there is one — 读屏、悬停要说清是哪台设备的结论。
func colLabel(cfg *config.Config, e config.Environment, col matrixCol) string {
	if col.Client == "" {
		return e.DisplayName()
	}
	return e.DisplayName() + " · " + clientName(cfg, col.Client)
}

// colHead is what the clients row of rep says of col, and its tooltip: the
// role it stands for there (roleOf), else the client's name.
func (a *app) colHead(rep reportView, col matrixCol) (text, tip string) {
	name := clientName(rep.Lib.Cfg, col.Client)
	text, tip = name, name
	role := a.roleOf(rep, col)
	if role != "" {
		text, tip = role, role+" · "+name
	}
	if cl, ok := rep.Lib.Cfg.Client(col.Client); ok && cl.Role != role {
		tip += msgRoleNow(cl.Role)
	}
	return text, tip
}

// matrixGrid draws m, the grid of rep: region row, environment cards, the
// clients row when an environment has several or a client has a role, the
// 连接层 row, then the case rows.
func (a *app) matrixGrid(c *ui.Context, rep reportView, m matrixModel) {
	t := c.Theme()
	meta := a.t().Text.Meta
	// 没载入数据时 m 是空的：cfg 用不上，但不能先去读 a.lib。
	var cfg *config.Config
	if rep.Lib != nil {
		cfg = rep.Lib.Cfg
	}
	row := func(h float32, fn func()) {
		ui.Row(c).Height(h).Gap(matrixColumnGap).AlignItems(ui.Center).Children(fn)
	}
	// 只有一个客户端（或匿名）的环境就是普通的一列；有环境分了列，或者有客户端
	// 标了角色，才多画一行，不然这一行全是空的。
	roles := slices.ContainsFunc(m.Cols, func(col matrixCol) bool { return a.roleOf(rep, col) != "" })
	split := roles || slices.ContainsFunc(m.Envs, func(e config.Environment) bool { return len(e.Clients) > 1 })
	// 先记下来：下面画到一半，点击就会改掉 a.selectedCell。
	var peers map[matrixCol]bool
	peerCase := ""
	if a.selectedCell != nil {
		peers, peerCase = a.peerCols(rep, m, *a.selectedCell), a.selectedCell.CaseID
	}
	// 行头一列在左边不动，格子在右边横着滚：滚到第十二个环境时仍知道看的是
	// 哪一行（原 ui.Table 的 Fixed 行头列）。没有共享滚动偏移的接口，两边靠
	// 同样的固定行高对齐。
	ui.Row(c).FillWidth().Gap(matrixColumnGap).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Width(matrixRowHeaderWidth).Shrink(0).Gap(matrixRowGap).Children(func() {
			row(matrixRegionRowHeight, func() {
				ui.Text(c, msgRowHeader()).SingleLine().FontSize(meta).TextColor(t.TextMuted)
			})
			row(matrixCardRowHeight, func() {})
			if split {
				row(matrixRegionRowHeight, func() {
					ui.Text(c, msgClientsRow()).SingleLine().FontSize(meta).TextColor(t.TextMuted)
				})
			}
			if !rep.Archived { // 巡检说的是现在，存档里没有
				row(cellHeight, func() {
					ui.Text(c, msgConnLayer()).SingleLine().TextColor(t.TextMuted)
				})
			}
			for _, r := range m.Rows {
				// ButtonBase 而不是 Box：Tab 够得着、空格回车按得动、读屏读作按钮。
				tip := msgRowTip(r.Label)
				if rep.Archived {
					tip = r.Label
				}
				head := ui.ButtonBase(c.Key("row-head-" + r.CaseID)).FillWidth().Height(cellHeight).
					Radius(t.Radius).Label(r.Label).Tooltip(tip).AlignItems(ui.Center).Justify(ui.Start)
				head.Children(func() {
					ui.Text(c, r.Label).SingleLine()
				})
				if a.pick.cases[r.CaseID] {
					head.Background(a.t().Fill.Accent)
				}
				switch {
				case !head.Clicked():
				case rep.Archived:
					a.showCase(r.CaseID) // 已经删了的用例没有地方可去
				case head.ClickModifiers()&ui.Cmd != 0:
					// ⌘ 点是多选（存成计划用），不跳页。
					a.togglePickCase(r.CaseID)
				default:
					a.showCase(r.CaseID)
				}
			}
		})
		// 横向滚动区铺到窗口边，留白在里面：滚到头才看得见。留在
		// 外面的话，没滚到头的列在离边 16 的地方就被切断，像画坏了。底下留出
		// 滚动条的位置，不压在最后一行格子上。
		//
		// 抽屉盖住的列不在这里另留余地：为它留的话，本来放得下的矩阵一开抽屉
		// 就冒出一条滚动条；要看那几列，点空白处关掉抽屉就是。
		ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Children(func() {
			ui.Column(c).Gap(matrixRowGap).Padding(0, pagePad, matrixBarRoom, 0).AlignItems(ui.Start).Children(func() {
				// 区域，各带一个新建
				row(matrixRegionRowHeight, func() {
					for _, g := range m.Groups {
						name := g.Value
						if name == "" {
							name = msgUngrouped()
						}
						group := g
						n := 0
						for _, e := range g.Envs {
							n += len(envCols(e))
						}
						ui.Row(c).Width(spanWidth(n)).Shrink(0).AlignItems(ui.Center).Children(func() {
							// + 紧跟在区域名后面，不放到组的末尾：组宽到要横滚时，末尾那个
							// 按钮就在屏幕外了。
							ui.Text(c, name).Shrink(1).MinWidth(0).SingleLine().FontSize(meta).TextColor(t.TextMuted)
							if rep.Archived {
								return
							}
							// 安静的小按钮：它挨着一行小字的区域名，一个带边框的整号按钮
							// 会比列头卡片还抢眼。
							plus := widget.IconButton(c.Key("new-env-in-"+group.Value), a.t(), msgNewEnvIn(name), widget.PlusIcon)
							if plus.Clicked() {
								a.requestNewEnv(group.Envs[0].Endpoint)
							}
						})
					}
				})
				// 环境卡片，横跨它的各列
				row(matrixCardRowHeight, func() {
					for _, e := range m.Envs {
						a.envHeaderCard(c, rep, e, spanWidth(len(envCols(e))))
					}
				})
				// 客户端：没人标角色时只给分了列的环境写，单列的环境留空——它就是
				// 普通的一列。标了角色就每列都写，看得出谁和谁比、谁还没标。
				if split {
					row(matrixRegionRowHeight, func() {
						for _, e := range m.Envs {
							for _, col := range envCols(e) {
								name, tip := "", ""
								if roles || len(e.Clients) > 1 {
									name, tip = a.colHead(rep, col)
								}
								ui.Row(c).Width(matrixColumnWidth).Shrink(0).Justify(ui.Center).Children(func() {
									ui.Text(c, name).SingleLine().Shrink(1).MinWidth(0).FontSize(meta).TextColor(t.TextMuted).Tooltip(tip)
								})
							}
						}
					})
				}
				// 连接层
				if !rep.Archived {
					row(cellHeight, func() {
						for _, e := range m.Envs {
							a.connLayerCell(c, e, spanWidth(len(envCols(e))))
						}
					})
				}
				// 用例 × 各列
				envByID := make(map[string]config.Environment, len(m.Envs))
				for _, e := range m.Envs {
					envByID[e.ID] = e
				}
				for _, r := range m.Rows {
					row(cellHeight, func() {
						for _, col := range m.Cols {
							ui.Column(c).Width(matrixColumnWidth).Shrink(0).Children(func() {
								a.matrixCell(c, r, col, colLabel(cfg, envByID[col.EnvID], col),
									peers[col] && r.CaseID == peerCase)
							})
						}
					})
				}
			})
		})
	})
}

// envHeaderCard is one column head: the environment's name, a lock when
// protected, its stage, and the host it connects to; w wide, across the environment's
// columns. Clicking it opens the drawer, but in a past run.
func (a *app) envHeaderCard(c *ui.Context, rep reportView, e config.Environment, w float32) {
	t := c.Theme()
	meta := a.t().Text.Meta
	cfg := rep.Lib.Cfg
	title, stage := e.DisplayName(), stageOf(cfg, e)
	protected := cfg.Protected(e)
	unlocked := protected && a.unlocked[e.ID]
	switch {
	case unlocked:
		title = "🔓 " + title // 解锁了：这一列跑的时候会真的打到它
	case protected:
		title = "🔒 " + title
	}
	// 地址写在列头上：两个环境连的是同一个 broker，一眼要看得出来。能不能连上
	// 是连接层那一行说的，这里不重复。
	ep := cfg.EnvEndpoint(e)
	tip := e.DisplayName() + " · " + envAddress(ep)
	selected := a.drawerEnv == e.ID
	if rep.Archived {
		tip = e.DisplayName() + " · " + ep.Host
	}
	box := ui.ButtonBase(c.Key("env-head-"+e.ID)).Width(w).Height(matrixCardRowHeight).Shrink(0).
		Justify(ui.Start).AlignItems(ui.Center).
		PaddingX(a.t().Control.Quiet.X).PaddingY(a.t().Control.Quiet.Y).Radius(a.t().Radius.Inner).Border(1, t.Border).
		Label(msgEnvHeaderLabel(e.DisplayName(), unlocked)).Tooltip(tip)
	box.Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).SingleLine().Shrink(1).MinWidth(0)
				if stage != "" && stage != e.DisplayName() {
					ui.Text(c, stage).SingleLine().Shrink(0).FontSize(meta).TextColor(t.TextMuted)
				}
			})
			ui.Text(c, ep.Host).SingleLine().FontSize(meta).TextColor(t.TextMuted)
		})
	})
	if rep.Archived { // 当时的环境，只看：现在的可能已经改了、删了
		return
	}
	if selected || a.pick.envs[e.ID] {
		box.Border(1, t.Accent)
	}
	// ⌘ 选中的列多一层底色：和「抽屉开着的那一列」（只有描边）分得开。
	if a.pick.envs[e.ID] {
		box.Background(a.t().Fill.Accent)
	}
	a.headMenu(c, e, box)
	switch {
	case !box.Clicked():
	case box.ClickModifiers()&ui.Cmd != 0:
		a.togglePickEnv(e.ID)
	default:
		a.requestDrawer(e.ID)
	}
}

// envAddress is endpoint ep as a URL — transport://host:port, the path on
// ws / wss: what hovering a column head shows (spec §5.2「悬停显示完整地址」).
func envAddress(ep config.Endpoint) string {
	p := config.ConnectParams{Transport: ep.Transport, Host: ep.Host, Port: ep.Port, Path: ep.Path}
	s := p.EffectiveTransport() + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	if p.IsWS() {
		s += p.WSPath()
	}
	return s
}

// healthLine is the drawer's line on what the last check said, and its color.
func (a *app) healthLine(id string) (string, ui.Color) {
	t := a.t()
	h, ok := a.health[id]
	switch {
	case !ok:
		return msgNoCheck(), t.UI.TextMuted
	case h.Checking:
		return msgChecking(), t.UI.TextMuted
	case h.Result.Connected:
		return msgLatency(h.Result.Elapsed.Milliseconds()), statusColor(t.Status, engine.Pass)
	default:
		return firstLine(h.Result.Error), statusColor(t.Status, engine.Error)
	}
}

// connLayerCell is the 连接层 row's cell for e: the check's verdict, as a
// word on a tint — 颜色从不单独承载结论（statusColor 的注释）— w wide,
// across the environment's columns: 巡检按环境，不按客户端。
func (a *app) connLayerCell(c *ui.Context, e config.Environment, w float32) {
	t := c.Theme()
	h, ok := a.health[e.ID]
	word, st, detail := msgNoCheck(), engine.Status(""), ""
	latency := ""
	switch {
	case !ok:
	case h.Checking:
		word = msgChecking()
	case h.Result.Connected:
		word, st, detail = msgConnUp(), engine.Pass, msgLatency(h.Result.Elapsed.Milliseconds())
		latency = fmt.Sprintf(" · %d ms", h.Result.Elapsed.Milliseconds())
	default:
		word, st, detail = msgConnDown(), engine.Error, firstLine(h.Result.Error)
	}
	color := statusColor(a.t().Status, st)
	// 读屏读到的和悬停看到的是同一句：原因、时延不能只给看得见的人。
	label := msgConnCellLabel(e.DisplayName(), word, detail)
	// ButtonBase：点开看那次巡检的详情（spec §5.3），Tab 够得着。
	b := ui.ButtonBase(c.Key("conn-cell-" + e.ID)).Width(w).Shrink(0).Height(cellHeight).
		Radius(a.t().Radius.Inner).Background(color.Alpha(cellBackgroundTint)).Label(label).Tooltip(label)
	if a.selectedConn == e.ID {
		b.Border(1, t.Accent)
	}
	b.Children(func() {
		ui.Row(c).Fill().Center().Children(func() {
			ui.Text(c, word+latency).SingleLine()
		})
	})
	if b.Clicked() {
		a.closeDrawer() // 去看下面的详情了
		a.toggleConnDetail(e.ID)
	}
}

// headMenu is a column head's menu — right-click, or the menu key / Shift+F10
// on a focused head (spec §5.2): 在工作台
// 打开、巡检这一列、复制、删除. 只读的库只给前两项。
func (a *app) headMenu(c *ui.Context, e config.Environment, head ui.Element) {
	m := &a.headMenuState
	// 右键，或列头有焦点时按菜单键 / Shift+F10：键盘也够得着复制、删除
	// （review I2，不在卡片里再套一个 ⋯ 按钮）。
	if head.RightClicked() || head.Focused() && (head.Shortcut(0, ui.KeyContextMenu) || head.Shortcut(ui.Shift, ui.KeyF10)) {
		m.Open(e.ID)
	}
	if !m.Shows(e.ID) {
		return
	}
	entries := []widget.MenuItem{
		{Key: "open", Label: msgOpenInWorkbench(), Do: func() { a.openInWorkbenchFromHead(e.ID) }},
		{Key: "check", Label: msgCheckColumn(), Do: func() { a.startHealthCheck([]string{e.ID}, time.Now()) }},
	}
	if a.envsWritable() {
		entries = append(entries,
			widget.MenuItem{Key: "copy", Label: msgCopyEnv(), Do: func() { a.requestCopyEnv(e) }})
		if !a.running { // 跑着的那一轮打的就是这些列（askDeleteEnv 也拦着）
			entries = append(entries, widget.MenuItem{Key: "delete", Label: msgDeleteEnvButton(), Danger: true, Do: func() { a.askDeleteEnv(e.ID) }})
		}
	}
	widget.MenuPopover(c, a.t(), m, e.ID, head, widget.MenuSpec{Title: msgHeadMenuTitle(), KeyPrefix: "head-menu-" + e.ID + "-", Items: entries, AlignEnd: true, EndFallback: a.sidebarW() - 22})
}
