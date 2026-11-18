package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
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

type mockMessage struct {
	Time    string
	Dir     string // 收 / 发
	Topic   string
	Payload string
}

type mockTarget struct {
	ID        string
	Region    string
	Env       string
	CredAlias string
	Protected bool
	CredReady bool
}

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

type mockKV struct{ K, V string }

type mockParamSet struct {
	ID       string
	Name     string
	Values   []mockKV
	CaseOver map[string][]mockKV
}

type mockReport struct {
	When     string
	ParamSet string
	Pass     int
	Fail     int
	Timeout  int
	Blocked  int
}

// --- 假数据 ---------------------------------------------------------------

var mockTargets = []mockTarget{
	{ID: "cn-prod", Region: "中国", Env: "线上", CredAlias: "cn-prod", Protected: true, CredReady: true},
	{ID: "cn-stg", Region: "中国", Env: "预发", CredAlias: "cn-stg", CredReady: true},
	{ID: "us-prod", Region: "美国", Env: "线上", CredAlias: "us-prod", Protected: true, CredReady: false},
	{ID: "us-stg", Region: "美国", Env: "预发", CredAlias: "us-stg", CredReady: true},
	{ID: "eu-prod", Region: "欧洲", Env: "线上", CredAlias: "eu-prod", Protected: true, CredReady: true},
	{ID: "eu-stg", Region: "欧洲", Env: "预发", CredAlias: "eu-stg", CredReady: true},
}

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

var mockParamSets = []mockParamSet{
	{
		ID:   "sn123",
		Name: "设备 SN123 · 固件 2.1",
		Values: []mockKV{
			{"sn", "SN123"},
			{"fw", "2.1"},
		},
		CaseOver: map[string][]mockKV{
			"ota": {{"bundle", "ota-2.1.bin"}},
		},
	},
	{
		ID:   "sn900",
		Name: "设备 SN900 · 固件 1.8",
		Values: []mockKV{
			{"sn", "SN900"},
			{"fw", "1.8"},
		},
		CaseOver: map[string][]mockKV{},
	},
}

var mockReports = []mockReport{
	{When: "2026-11-17 14:02:11", ParamSet: "全部", Pass: 30, Fail: 4, Timeout: 2},
	{When: "2026-11-17 09:41:50", ParamSet: "设备 SN123 · 固件 2.1", Pass: 17, Fail: 1},
	{When: "2026-11-16 18:20:03", ParamSet: "全部", Pass: 34, Blocked: 2},
}

var mockMessages = []mockMessage{
	{Time: "14:02:11.204", Dir: "发", Topic: "devices/SN123/battery", Payload: `{"soc":82,"temp":31}`},
	{Time: "14:02:11.337", Dir: "收", Topic: "devices/SN123/config", Payload: `{"cmd":"config","ttl":600}`},
	{Time: "14:02:13.880", Dir: "发", Topic: "devices/SN123/config/get", Payload: `{"ver":2}`},
	{Time: "14:02:14.002", Dir: "收", Topic: "devices/SN123/config", Payload: `{"ver":2,"ttl":600}`},
}

// --- 假状态 ---------------------------------------------------------------

type mockState struct {
	// 连接
	saving            bool   // 「存成用例」面板是否展开
	caseName          string // 要存成的用例名
	saveFile          string // 存到哪个 suite 文件
	host, port        string
	user, pass        string
	clientID          string
	connected         bool
	subTopic          string
	pubTopic, pubBody string
	msgState          ui.ListState
	connSplit         float32

	// 目标
	unlocked map[string]bool
	credFor  string // 正在填凭证的目标 ID，空串 = 没有
	credUser string
	credPass string

	// 参数集
	setIdx   int
	setList  ui.ListState
	setTable ui.ListState

	// 用例
	caseIdx   int
	caseList  ui.ListState
	caseSplit float32
	caseYAML  map[string]string

	// 历史报告
	reportIdx  int
	reportList ui.ListState
}

// ensure 惰性补齐零值 mockState 里的 map。视图不得依赖构造函数：测试与
// 任何一处 app{} 直接构造都应当能渲染，写入 nil map 会 panic。
func (m *mockState) ensure() {
	if m.unlocked == nil {
		m.unlocked = map[string]bool{}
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
		caseName:  "battery-report",
		saveFile:  "battery.yaml",
		host:      "mqtt.example.com",
		port:      "8883",
		user:      "dev",
		clientID:  "buoy-scratch",
		subTopic:  "devices/+/config",
		pubTopic:  "devices/SN123/battery",
		pubBody:   `{"soc": 82}`,
		connSplit: 300,
		unlocked:  map[string]bool{},
		caseSplit: 420,
		caseYAML:  y,
		setIdx:    -1,
		caseIdx:   -1,
		reportIdx: -1,
	}
}

// --- 公共零件 -------------------------------------------------------------

func msgMockNotice() string { return "此页为界面骨架，数据是假的" }

// mockBanner 是每个未接真实数据的页面顶部那条提示。有它，点的人才分得清
// 「这里就长这样」和「这里还没接上」。
func mockBanner(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(6).Padding(6).Background(t.Surface).Radius(t.Radius).Children(func() {
		ui.Text(c, "草图").FontSize(11).Bold().TextColor(t.Warning)
		ui.Text(c, msgMockNotice()).FontSize(11).TextColor(t.TextMuted)
	})
}

// needWorkspace 是工作区相关的几项在没有工作区时的样子：侧栏仍在，内容区
// 说明缺什么、并把打开入口摆在这里。整窗换成引导屏会连「连接」一起挡住，
// 而那一项本就不需要工作区。
func (a *app) needWorkspace(c *ui.Context, what string) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(10).Children(func() {
		ui.Textf(c, "%s需要先打开一个工作区", what).TextColor(t.TextMuted)
		ui.Text(c, "工作区是一个文件夹，里面放着 targets.yaml 与 suites/").
			FontSize(11).TextColor(t.TextMuted)
		if ui.PrimaryButton(c.Key("needws-open"), msgOpenWorkspace()).Clicked() {
			a.pickAndOpen()
		}
		if a.api != nil {
			if dirs := a.api.Recent(); len(dirs) > 0 {
				ui.Text(c, msgRecentLabel()).FontSize(11).TextColor(t.TextMuted)
				for i, dir := range dirs {
					if ui.Button(c.Key(fmt.Sprintf("needws-recent-%d", i)), menuLabelForDir(dir)).Clicked() {
						a.openWorkspace(dir)
					}
				}
			}
		}
	})
}

// sectionTitle 是内容区的标题行。
func sectionTitle(c *ui.Context, title, sub string) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(16).Bold()
		if sub != "" {
			ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// fieldRow 是一行「标签 + 控件」。
func fieldRow(c *ui.Context, label string, build func()) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(72).FontSize(12).TextColor(t.TextMuted)
		build()
	})
}

// --- 连接：MQTT 客户端 ----------------------------------------------------

// mockConnect 是「连接」项：一个随手连一下的台子，和工作区无关。
func (a *app) mockConnect(c *ui.Context) {
	a.mock.ensure()
	t := c.Theme()
	ui.Column(c).Fill().Gap(10).Children(func() {
		mockBanner(c)
		sectionTitle(c, "连接", "验证一个 broker 通不通，不建目标")

		// 两列用 Split：这个工具包里 Grow 撑出来的列没有确定宽度，FillWidth
		// 在它里面解析到的参照宽度是错的，卡片会一路画到窗口右缘被切掉。
		// Split 给两侧确定宽度，里面的 FillWidth 才算得准。
		ui.Split(c, &a.mock.connSplit, func() {
			// 左：连接设置
			ui.Column(c).Fill().Gap(8).Padding(10).
				Background(t.Surface).Radius(t.Radius).Children(func() {
				fieldRow(c, "地址", func() {
					ui.TextInput(c.Key("mk-host"), &a.mock.host).FillWidth().Placeholder("mqtt.example.com")
				})
				fieldRow(c, "端口", func() {
					ui.TextInput(c.Key("mk-port"), &a.mock.port).Width(90)
				})
				fieldRow(c, "用户名", func() {
					ui.TextInput(c.Key("mk-user"), &a.mock.user).FillWidth()
				})
				fieldRow(c, "密码", func() {
					ui.TextInput(c.Key("mk-pass"), &a.mock.pass).FillWidth().Password()
				})
				fieldRow(c, "Client ID", func() {
					ui.TextInput(c.Key("mk-cid"), &a.mock.clientID).FillWidth()
				})
				ui.Divider(c)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if a.mock.connected {
						if ui.Button(c.Key("mk-disconnect"), "断开").Clicked() {
							a.mock.connected = false
						}
						ui.Badge(c, "已连接")
					} else {
						if ui.PrimaryButton(c.Key("mk-connect"), "连接").Clicked() {
							a.mock.connected = true
						}
						ui.Text(c, "未连接").FontSize(11).TextColor(t.TextMuted)
					}
				})
				if ui.Button(c.Key("mk-save-case"), "把这几步存成用例").
					Disabled(!a.mock.connected).Clicked() {
					a.mock.saving = !a.mock.saving
				}
				ui.Text(c, "手工试通之后，一键固化成用例").
					FontSize(11).TextColor(t.TextMuted)
			})
		}, func() {
			// 右：订阅 / 发布 / 消息流
			// AlignItems(Stretch)：卡片靠父列撑宽，而不是自己 FillWidth——
			// FillWidth 与 Padding 用在同一个元素上会让它比父容器宽一个内边距，
			// 右边缘正好被窗口切掉。
			ui.Column(c).Fill().MinWidth(0).Gap(8).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c).Gap(6).Padding(8).
					Background(t.Surface).Radius(t.Radius).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "订阅").FontSize(12).TextColor(t.TextMuted)
						ui.Button(c.Key("mk-sub-go"), "订阅").Disabled(!a.mock.connected)
					})
					ui.TextInput(c.Key("mk-sub"), &a.mock.subTopic).FillWidth()
				})
				ui.Column(c).Gap(6).Padding(8).
					Background(t.Surface).Radius(t.Radius).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "发布").FontSize(12).TextColor(t.TextMuted)
						ui.Button(c.Key("mk-pub-go"), "发送").Disabled(!a.mock.connected)
					})
					ui.TextInput(c.Key("mk-pub"), &a.mock.pubTopic).FillWidth()
					ui.TextArea(c.Key("mk-body"), &a.mock.pubBody).Height(60).FillWidth()
				})
				if a.mock.saving {
					a.mockSaveCasePanel(c)
				}
				ui.Text(c, "消息流").FontSize(12).TextColor(t.TextMuted)
				cols := []ui.TableColumn{
					{Title: "时间", Width: 110},
					{Title: "方向", Width: 48},
					{Title: "主题", Width: 220},
					{Title: "内容", Width: 240},
				}
				ui.Table(c, &a.mock.msgState, cols, len(mockMessages), func(row, col int) {
					m := mockMessages[row]
					switch col {
					case 0:
						ui.Text(c, m.Time).FontSize(11).TextColor(t.TextMuted).SingleLine()
					case 1:
						ui.Text(c, m.Dir).FontSize(11).SingleLine()
					case 2:
						ui.Text(c, m.Topic).FontSize(11).SingleLine()
					case 3:
						ui.Text(c, m.Payload).FontSize(11).SingleLine()
					}
				}).Grow(1).FillWidth()
			})
		}).Grow(1)
	})
}

// mockSaveCasePanel 是「存成用例」的落点选择。
//
// 这是连接页上唯一一个 workspace-scoped 的动作：连接本身什么都不读写，而
// 这一步要往 suites/ 里写文件。没有工作区时不能把人甩到「用例」页去撞一句
// 「需要先打开工作区」——手工刚调通的那几步正是最该留住的东西，所以这里
// 既能打开已有工作区，也能当场新建一个。
func (a *app) mockSaveCasePanel(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(8).Padding(10).Background(t.Surface).Radius(t.Radius).Children(func() {
		ui.Text(c, "存成用例").FontSize(13).Bold()

		if a.ws == nil {
			ui.Text(c, "还没有工作区。用例要存进工作区的 suites/ 里。").
				FontSize(11).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c.Key("mk-save-newws"), "新建工作区…").Clicked() {
					// 真实实现：选一个空文件夹，生成 targets.yaml 骨架与 suites/
					a.pickAndOpen()
				}
				if ui.Button(c.Key("mk-save-openws"), "打开已有工作区…").Clicked() {
					a.pickAndOpen()
				}
			})
			return
		}

		fieldRow(c, "用例名", func() {
			ui.TextInput(c.Key("mk-save-name"), &a.mock.caseName).FillWidth()
		})
		fieldRow(c, "存到", func() {
			ui.TextInput(c.Key("mk-save-file"), &a.mock.saveFile).FillWidth()
		})
		ui.Textf(c, "将写入 %s 的 suites/ 下", filepath.Base(a.ws.Dir)).
			FontSize(11).TextColor(t.TextMuted)
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c.Key("mk-save-do"), "保存并打开").Clicked() {
				a.mock.saving = false
				a.section = "cases"
			}
			if ui.Button(c.Key("mk-save-cancel"), "取消").Clicked() {
				a.mock.saving = false
			}
		})
	})
}

// --- 目标 -----------------------------------------------------------------

func (a *app) mockTargetsView(c *ui.Context) {
	a.mock.ensure()
	t := c.Theme()
	ui.Column(c).Fill().Gap(10).Children(func() {
		mockBanner(c)
		sectionTitle(c, "目标", "受保护的目标要显式解锁，解锁不跨轮保留")

		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				region := ""
				for i, tg := range mockTargets {
					if tg.Region != region {
						region = tg.Region
						ui.Text(c, region).FontSize(12).Bold().TextColor(t.TextMuted)
					}
					a.mockTargetCard(c, i, tg)
				}
			})
		})
	})
}

func (a *app) mockTargetCard(c *ui.Context, i int, tg mockTarget) {
	t := c.Theme()
	ui.Column(c).Gap(6).Padding(10).Background(t.Surface).Radius(t.Radius).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Textf(c, "%s %s", tg.Region, tg.Env).FontSize(13).Bold()
			ui.Text(c, tg.ID).FontSize(11).TextColor(t.TextMuted)
			if tg.Protected {
				if a.mock.unlocked[tg.ID] {
					ui.Badge(c, "已解锁")
					if ui.Button(c.Key(fmt.Sprintf("mk-lock-%d", i)), "重新锁定").Clicked() {
						delete(a.mock.unlocked, tg.ID)
					}
				} else {
					ui.Text(c, "受保护").FontSize(11).TextColor(t.Warning)
					if ui.Button(c.Key(fmt.Sprintf("mk-unlock-%d", i)), "解锁").Clicked() {
						a.mock.unlocked[tg.ID] = true
					}
				}
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Textf(c, "凭证别名 %s", tg.CredAlias).FontSize(11).TextColor(t.TextMuted)
			if tg.CredReady {
				ui.Text(c, "已就绪").FontSize(11).TextColor(t.Success)
			} else {
				ui.Text(c, "缺凭证").FontSize(11).TextColor(t.Danger)
				if ui.Button(c.Key(fmt.Sprintf("mk-cred-%d", i)), "填写").Clicked() {
					if a.mock.credFor == tg.ID {
						a.mock.credFor = ""
					} else {
						a.mock.credFor = tg.ID
						a.mock.credUser, a.mock.credPass = "", ""
					}
				}
			}
		})
		if a.mock.credFor == tg.ID {
			ui.Column(c).Gap(6).Padding(8).Background(t.Background).Radius(t.Radius).Children(func() {
				fieldRow(c, "用户名", func() {
					ui.TextInput(c.Key("mk-cred-user"), &a.mock.credUser).Grow(1)
				})
				fieldRow(c, "密码", func() {
					ui.TextInput(c.Key("mk-cred-pass"), &a.mock.credPass).Grow(1).Password()
				})
				ui.Row(c).Gap(8).Children(func() {
					if ui.PrimaryButton(c.Key("mk-cred-save"), "写入钥匙串").Clicked() {
						a.mock.credFor = ""
					}
					if ui.Button(c.Key("mk-cred-cancel"), "取消").Clicked() {
						a.mock.credFor = ""
					}
				})
			})
		}
	})
}

// --- 参数集 ---------------------------------------------------------------

func (a *app) mockParamSetsView(c *ui.Context) {
	a.mock.ensure()
	t := c.Theme()
	ui.Column(c).Fill().Gap(10).Children(func() {
		mockBanner(c)
		sectionTitle(c, "参数集", "同一套用例换一组参数反复验证")
		ui.Row(c).Gap(12).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			// 左：列表
			ui.Column(c).Width(240).FillHeight().Gap(6).Children(func() {
				ui.List(c, &a.mock.setList, len(mockParamSets), func(i int) {
					ps := mockParamSets[i]
					sel := a.mock.setIdx == i
					row := ui.Column(c).Gap(2).Padding(8).Radius(t.Radius)
					if sel {
						row.Background(t.Surface)
					}
					row.Children(func() {
						ui.Text(c, ps.Name).FontSize(12).SingleLine()
						ui.Textf(c, "%d 个参数", len(ps.Values)).
							FontSize(11).TextColor(t.TextMuted)
					})
					if row.Clicked() {
						a.mock.setIdx = i
					}
				}).Grow(1)
				ui.Button(c.Key("mk-set-new"), "新建参数集")
			})
			// 右：编辑
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				if a.mock.setIdx < 0 || a.mock.setIdx >= len(mockParamSets) {
					ui.Column(c).Fill().Center().Children(func() {
						ui.Text(c, "选一个参数集").TextColor(t.TextMuted)
					})
					return
				}
				ps := mockParamSets[a.mock.setIdx]
				ui.Text(c, ps.Name).FontSize(14).Bold()
				ui.Text(c, "全局参数 —— 覆盖所有用例").FontSize(11).TextColor(t.TextMuted)
				ui.Column(c).Gap(4).Padding(8).Background(t.Surface).Radius(t.Radius).Children(func() {
					for _, kv := range ps.Values {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, kv.K).Width(120).FontSize(12)
							ui.Text(c, kv.V).FontSize(12).TextColor(t.TextMuted)
						})
					}
					ui.Button(c.Key("mk-kv-add"), "添加参数")
				})
				ui.Text(c, "按用例覆盖 —— 只对某条用例生效").FontSize(11).TextColor(t.TextMuted)
				ui.Column(c).Gap(4).Padding(8).Background(t.Surface).Radius(t.Radius).Children(func() {
					if len(ps.CaseOver) == 0 {
						ui.Text(c, "没有按用例的覆盖").FontSize(11).TextColor(t.TextMuted)
					}
					for caseID, kvs := range ps.CaseOver {
						for _, kv := range kvs {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, caseID).Width(80).FontSize(12).TextColor(t.TextMuted)
								ui.Text(c, kv.K).Width(120).FontSize(12)
								ui.Text(c, kv.V).FontSize(12).TextColor(t.TextMuted)
							})
						}
					}
					ui.Button(c.Key("mk-over-add"), "添加覆盖")
				})
			})
		})
	})
}

// --- 用例 -----------------------------------------------------------------

func (a *app) mockCasesView(c *ui.Context) {
	a.mock.ensure()
	t := c.Theme()
	ui.Column(c).Fill().Gap(10).Children(func() {
		mockBanner(c)
		sectionTitle(c, "用例", "表单与 YAML 并排，表单认不出的步骤只读")
		ui.Row(c).Gap(12).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			// 左：用例列表
			ui.Column(c).Width(180).FillHeight().Gap(6).Children(func() {
				ui.List(c, &a.mock.caseList, len(mockCases), func(i int) {
					mc := mockCases[i]
					row := ui.Column(c).Gap(2).Padding(8).Radius(t.Radius)
					if a.mock.caseIdx == i {
						row.Background(t.Surface)
					}
					row.Children(func() {
						ui.Text(c, mc.Name).FontSize(12).SingleLine()
						ui.Text(c, mc.ID).FontSize(11).TextColor(t.TextMuted).SingleLine()
					})
					if row.Clicked() {
						a.mock.caseIdx = i
					}
				}).Grow(1)
				ui.Button(c.Key("mk-case-new"), "新建用例")
			})
			// 右：表单 | YAML
			if a.mock.caseIdx < 0 || a.mock.caseIdx >= len(mockCases) {
				ui.Column(c).Grow(1).Fill().Center().Children(func() {
					ui.Text(c, "选一条用例").TextColor(t.TextMuted)
				})
				return
			}
			mc := mockCases[a.mock.caseIdx]
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
				ui.Split(c, &a.mock.caseSplit, func() {
					a.mockCaseForm(c, mc)
				}, func() {
					a.mockCaseYAML(c, mc)
				}).Grow(1)
			})
		})
	})
}

func (a *app) mockCaseForm(c *ui.Context, mc mockCase) {
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			for i, st := range mc.Steps {
				ui.Column(c).Gap(6).Padding(10).Background(t.Surface).Radius(t.Radius).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Textf(c, "步骤 %d · %s", i+1, st.Name).FontSize(12).Bold()
						if !st.Editable {
							ui.Badge(c, "只读")
						}
					})
					if !st.Editable {
						ui.Text(c, "这一步用了表单没做的写法，只能在右侧 YAML 里改").
							FontSize(11).TextColor(t.Warning)
					}
					fieldRow(c, st.Kind, func() {
						ui.Text(c, st.Topic).FontSize(12).TextColor(t.TextMuted).Grow(1)
					})
					if st.Payload != "" {
						fieldRow(c, "内容", func() {
							ui.Text(c, st.Payload).FontSize(12).TextColor(t.TextMuted).Grow(1)
						})
					}
					if st.Assert != "" {
						fieldRow(c, "断言", func() {
							ui.Text(c, st.Assert).FontSize(12).TextColor(t.TextMuted).Grow(1)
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
			ui.Text(c, "YAML").FontSize(12).TextColor(t.TextMuted)
			ui.Button(c.Key("mk-yaml-save"), "保存")
		})
		body := a.mock.caseYAML[mc.ID]
		ui.TextArea(c.Key("mk-yaml"), &body).Grow(1).Fill()
		a.mock.caseYAML[mc.ID] = body
		ui.Text(c, "保存会重写整个文件，注释与排版会丢失").
			FontSize(11).TextColor(t.TextMuted)
	})
}

// --- 历史报告 -------------------------------------------------------------

func (a *app) mockHistoryView(c *ui.Context) {
	a.mock.ensure()
	t := c.Theme()
	ui.Column(c).Fill().Gap(10).Children(func() {
		mockBanner(c)
		sectionTitle(c, "历史报告", "按时间倒序，点开就是当时那一屏")
		ui.Row(c).Gap(12).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(300).FillHeight().Gap(6).Children(func() {
				ui.List(c, &a.mock.reportList, len(mockReports), func(i int) {
					r := mockReports[i]
					row := ui.Column(c).Gap(3).Padding(8).Radius(t.Radius)
					if a.mock.reportIdx == i {
						row.Background(t.Surface)
					}
					row.Children(func() {
						ui.Text(c, r.When).FontSize(12).SingleLine()
						ui.Row(c).Gap(8).Children(func() {
							ui.Textf(c, "通过 %d", r.Pass).FontSize(11).TextColor(t.Success)
							if r.Fail > 0 {
								ui.Textf(c, "失败 %d", r.Fail).FontSize(11).TextColor(t.Danger)
							}
							if r.Timeout > 0 {
								ui.Textf(c, "超时 %d", r.Timeout).FontSize(11).TextColor(t.Warning)
							}
							if r.Blocked > 0 {
								ui.Textf(c, "阻塞 %d", r.Blocked).FontSize(11).TextColor(t.TextMuted)
							}
						})
						ui.Text(c, r.ParamSet).FontSize(11).TextColor(t.TextMuted).SingleLine()
					})
					if row.Clicked() {
						a.mock.reportIdx = i
					}
				}).Grow(1)
			})
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				if a.mock.reportIdx < 0 || a.mock.reportIdx >= len(mockReports) {
					ui.Column(c).Fill().Center().Children(func() {
						ui.Text(c, "选一份报告").TextColor(t.TextMuted)
					})
					return
				}
				r := mockReports[a.mock.reportIdx]
				ui.Column(c).Fill().Gap(8).Children(func() {
					ui.Textf(c, "%s · %s", r.When, r.ParamSet).FontSize(14).Bold()
					ui.Text(c, "下面就是当时那一屏的矩阵与泳道").
						FontSize(11).TextColor(t.TextMuted)
					ui.Column(c).Fill().Center().Padding(20).
						Background(t.Surface).Radius(t.Radius).Children(func() {
						ui.Text(c, "（矩阵在这里，接真实存档后复用巡检结果那一屏）").
							FontSize(12).TextColor(t.TextMuted)
					})
				})
			})
		})
	})
}
