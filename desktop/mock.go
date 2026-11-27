package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
)

// ---------------------------------------------------------------------------
// mock.go —— 界面骨架：把六项都搭出来，数据是假的。
//
// 这个文件的全部目的，是让人能把应用跑起来、点一遍、对 UI 和 UX 下判断。
// 在此之前所有界面决策都只是纸上推演——第一次开窗就发现引导屏把不需要
// 工作区的「连接」也挡在外面，正是纸上推不出来的那类问题。
//
// 因此：这里的数据写死，交互只改本地状态，不碰 core、不发消息、不落盘。
// 界面定稿后，每一项各自接回真实数据，这个文件随之消失。
// 不要在这里加业务逻辑，也不要让别处依赖这里的任何类型。
// ---------------------------------------------------------------------------

type mockStep struct {
	Name     string
	Kind     string // 发布 / 等待
	Topic    string
	Payload  string
	Assert   string
	Editable bool // false = 表单认不出这一步，只读，只能在 YAML 侧改
}

type mockCase struct {
	ID    string
	Name  string
	Steps []mockStep
	YAML  string
}

// mockReport is one entry of the fake archive behind the 报告 选择器.
//
// 计数不写死：矩阵和摘要都由 shape 生成的格子算出来，摘要走的是
// engine.Summarize，和真实那一轮一模一样。写死一组好看的数字，再在旁边画一张
// 对不上的矩阵，正是这个骨架文件存在的意义所要防的那种假。
type mockReport struct {
	When     string
	ParamSet string
	// shape 决定这份报告里哪几格是红的。写死而不是随机：同一份报告反复点开
	// 必须是同一张矩阵，否则没法拿它判断界面。
	shape mockShape
}

// mockShape is the failure pattern of a fake report. The three shapes are the
// ones §7.7 says the matrix exists to make obvious at a glance.
type mockShape int

const (
	shapeOneRegionDown    mockShape = iota // 某个区域整列红
	shapeOneCaseSlow                       // 某条用例在哪都超时
	shapeProtectedBlocked                  // 线上那一格没解锁
)

// --- 假数据 ---------------------------------------------------------------

var mockCases = []mockCase{
	{
		ID:   "battery",
		Name: "电量上报",
		Steps: []mockStep{
			{Name: "上报 battery", Kind: "发布", Topic: "devices/{{sn}}/battery", Payload: `{"soc": 82, "temp": 31}`, Editable: true},
			{Name: "等 config 下发", Kind: "等待", Topic: "devices/{{sn}}/config", Assert: "ttl 等于 300", Editable: true},
		},
		YAML: "name: 电量上报\nsteps:\n  - publish: devices/{{sn}}/battery\n    payload: {soc: 82, temp: 31}\n    qos: 1\n  - await: devices/{{sn}}/config\n    timeout: 5s\n    assert:\n      - path: ttl\n        equals: 300\n",
	},
	{
		ID:   "config",
		Name: "配置下发",
		Steps: []mockStep{
			{Name: "请求配置", Kind: "发布", Topic: "devices/{{sn}}/config/get", Payload: `{"ver": 2}`, Editable: true},
			{Name: "等配置回包", Kind: "等待", Topic: "devices/{{sn}}/config", Assert: "ver 等于 2", Editable: true},
		},
		YAML: "name: 配置下发\nsteps:\n  - publish: devices/{{sn}}/config/get\n    payload: {ver: 2}\n  - await: devices/{{sn}}/config\n    assert:\n      - path: ver\n        equals: 2\n",
	},
	{
		ID:   "ota",
		Name: "固件升级",
		Steps: []mockStep{
			{Name: "下发升级包", Kind: "发布", Topic: "devices/{{sn}}/ota", Payload: `{"bundle": "{{bundle}}"}`, Editable: true},
			{Name: "等升级回执", Kind: "等待", Topic: "devices/{{sn}}/ota/ack", Assert: "state 等于 accepted", Editable: false},
		},
		YAML: "name: 固件升级\nsteps:\n  - publish: devices/{{sn}}/ota\n    payload: {bundle: \"{{bundle}}\"}\n  - await: devices/{{sn}}/ota/ack\n    retain_handling: 2   # 表单没做这个字段，这一步在表单侧只读\n    assert:\n      - path: state\n        equals: accepted\n",
	},
}

var mockReports = []mockReport{
	{When: "2026-11-17 14:02:11", ParamSet: "全部", shape: shapeOneRegionDown},
	{When: "2026-11-17 09:41:50", ParamSet: "设备 SN123 · 固件 2.1", shape: shapeOneCaseSlow},
	{When: "2026-11-16 18:20:03", ParamSet: "全部", shape: shapeProtectedBlocked},
}

// --- 假状态 ---------------------------------------------------------------

type mockState struct {
	// 连接（见 mock_connect.go）
	conn mockConnState

	// 用例
	caseSel   string // 选中的用例 ID
	caseSplit float32
	caseYAML  map[string]string
}

// ensure 惰性补齐零值 mockState 里的 map。视图不得依赖构造函数：测试与
// 任何一处 app{} 直接构造都应当能渲染，写入 nil map 会 panic。
func (m *mockState) ensure() {
	if m.conn.sessions == nil {
		m.conn = newMockConnState()
	}
	if m.caseYAML == nil {
		m.caseYAML = make(map[string]string, len(mockCases))
		for _, mc := range mockCases {
			m.caseYAML[mc.ID] = mc.YAML
		}
	}
}

func newMockState() mockState {
	y := make(map[string]string, len(mockCases))
	for _, mc := range mockCases {
		y[mc.ID] = mc.YAML
	}
	return mockState{
		conn:      newMockConnState(),
		caseSplit: 420,
		caseYAML:  y,
		// 侧栏列表进来就选中第一项：列表和详情同屏，空着一块「选一条」
		// 的详情区只是让人多点一次。
		caseSel: mockCases[0].ID,
	}
}

// --- 公共零件 -------------------------------------------------------------

func msgMockNotice() string { return "此页为界面骨架，数据是假的" }

// mockBanner 是每个未接真实数据的页面顶部那条提示。有它，点的人才分得清
// 「这里就长这样」和「这里还没接上」。
func (a *app) mockBanner(c *ui.Context) {
	t := c.Theme()
	a.card(c, ui.Row(c).Gap(6).Padding(6)).Children(func() {
		ui.Text(c, "草图").FontSize(a.t().Text.Meta).Bold().TextColor(t.Warning)
		ui.Text(c, msgMockNotice()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
	})
}

// fieldRow 是一行「标签 + 控件」。
func (a *app) fieldRow(c *ui.Context, label string, build func()) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(72).FontSize(a.t().Text.Body).TextColor(t.TextMuted)
		build()
	})
}

// mockPickHint fills the content area when nothing is selected in the
// sidebar list.
func (a *app) mockPickHint(c *ui.Context, text string) {
	ui.Column(c).Grow(1).Center().Children(func() {
		ui.Text(c, text).TextColor(c.Theme().TextMuted)
	})
}

// --- 用例 -----------------------------------------------------------------

func (a *app) mockCasesView(c *ui.Context) {
	a.mock.ensure()
	mc, ok := mockFindCase(a.mock.caseSel)
	ui.Column(c).Fill().Gap(10).Children(func() {
		a.mockBanner(c)
		if !ok {
			a.mockPickHint(c, "选一条用例")
			return
		}
		ui.Column(c).Grow(1).MinWidth(0).FillWidth().Children(func() {
			ui.Split(c, &a.mock.caseSplit, func() {
				a.mockCaseForm(c, mc)
			}, func() {
				a.mockCaseYAML(c, mc)
			}).Grow(1)
		})
	})
}

// mockCaseList is the 用例 页's half of the sidebar, one section per suite
// file. 骨架里只有一个文件。
func (a *app) mockCaseList(c *ui.Context) {
	a.mock.ensure()
	a.listSidebar(c, &a.mock.caseSel, func() {
		a.listGroup(c, "battery.yaml", "新建用例", func() {
			for _, mc := range mockCases {
				ui.SidebarItem(c, mc.ID, nil, mc.Name)
			}
		})
	})
}

func mockFindCase(id string) (mockCase, bool) {
	for _, mc := range mockCases {
		if mc.ID == id {
			return mc, true
		}
	}
	return mockCase{}, false
}

func (a *app) mockCaseForm(c *ui.Context, mc mockCase) {
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			for i, st := range mc.Steps {
				a.card(c, ui.Column(c).Gap(6).Padding(10)).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Textf(c, "步骤 %d · %s", i+1, st.Name).FontSize(a.t().Text.Body).Bold()
						if !st.Editable {
							ui.Badge(c, "只读")
						}
					})
					if !st.Editable {
						ui.Text(c, "这一步用了表单没做的写法，只能在右侧 YAML 里改").
							FontSize(a.t().Text.Meta).TextColor(t.Warning)
					}
					a.fieldRow(c, st.Kind, func() {
						ui.Text(c, st.Topic).FontSize(a.t().Text.Body).TextColor(t.TextMuted).Grow(1)
					})
					if st.Payload != "" {
						a.fieldRow(c, "内容", func() {
							ui.Text(c, st.Payload).FontSize(a.t().Text.Body).TextColor(t.TextMuted).Grow(1)
						})
					}
					if st.Assert != "" {
						a.fieldRow(c, "断言", func() {
							ui.Text(c, st.Assert).FontSize(a.t().Text.Body).TextColor(t.TextMuted).Grow(1)
						})
					}
				})
			}
			ui.Button(c.Key("mk-step-add"), "添加步骤")
		})
	})
}

func (a *app) mockCaseYAML(c *ui.Context, mc mockCase) {
	t := c.Theme()
	ui.Column(c).Fill().Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "YAML").FontSize(a.t().Text.Body).TextColor(t.TextMuted)
			ui.Button(c.Key("mk-yaml-save"), "保存")
		})
		body := a.mock.caseYAML[mc.ID]
		ui.TextArea(c.Key("mk-yaml"), &body).Grow(1).Fill()
		a.mock.caseYAML[mc.ID] = body
		ui.Text(c, "保存会重写整个文件，注释与排版会丢失").
			FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
	})
}

// --- 存档报告 -------------------------------------------------------------

// archivedReports is the fake archive behind the 报告 选择器, newest first.
//
// 这些报告是假的，但它们走的是真路：每一份都生成 []engine.CaseRun，再由
// cellsFromRuns 和 engine.Summarize 变成矩阵和摘要——和真实那一轮完全同一条
// 路径。接上真实存储时，这个函数换成「读磁盘」，视图一行都不用改。
//
// 假存档都当作「全部」那个计划跑出来的。
//
// 行列直接取 matrixFromCells(lib, 全部, nil)：矩阵的形状（哪些用例 × 哪些参数集、
// 列怎么按区域排）只有那一处定义，在这儿照着再写一遍迟早和它分叉。
func (a *app) archivedReports() []reportView {
	if a.lib == nil {
		return nil
	}
	all := plan.All()
	m := matrixFromCells(a.lib, all, nil)
	if len(m.Rows) == 0 || len(m.Envs) == 0 {
		return nil
	}
	out := make([]reportView, 0, len(mockReports))
	for _, r := range mockReports {
		var runs []engine.CaseRun
		for ri, row := range m.Rows {
			for ci, tg := range m.Envs {
				runs = append(runs, engine.CaseRun{
					CaseID:     row.CaseID,
					ParamSetID: row.ParamSetID,
					EnvID:      tg.ID,
					Status:     r.shape.statusAt(ri, ci, len(m.Envs)),
				})
			}
		}
		out = append(out, reportView{
			ID: r.When,
			// 侧栏放不下整串时间戳：日期去年份、时间去秒。ID 仍是完整的。
			Label:   r.When[5:16] + " · " + all.Label(),
			Plan:    all,
			Cells:   cellsFromRuns(runs),
			Summary: engine.Summarize(runs),
			Runs:    runs,
		})
	}
	return out
}

// statusAt is the verdict this shape puts in one cell.
func (s mockShape) statusAt(row, col, cols int) engine.Status {
	switch s {
	case shapeOneRegionDown:
		// 最后一列整列红：「欧洲整列红」那种一眼就有结论的样子。
		if col == cols-1 {
			return engine.Fail
		}
	case shapeOneCaseSlow:
		// 第二行整行超时：某条用例在哪个环境都慢。
		if row == 1 {
			return engine.Timeout
		}
	case shapeProtectedBlocked:
		// 第一列受保护没解锁：灰格子，附原因由真实引擎给。
		if col == 0 {
			return engine.Blocked
		}
	}
	return engine.Pass
}
