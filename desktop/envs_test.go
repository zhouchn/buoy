package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/plan"
)

// envApp is an app on the matrix (environments live in its drawer) over
// testLibrary (alpha, beta) plus a protected gamma, whose client cl-gamma
// has a user name.
func envApp(t *testing.T) *app {
	t.Helper()
	lib := testLibrary(t)
	lib.Cfg.Endpoints = append(lib.Cfg.Endpoints, config.Endpoint{ID: "ep-gamma", Host: "broker-gamma.local",
		Port: 8883, Transport: "mqtts", Protected: true, Tags: config.Tags{"region": "east"}})
	lib.Cfg.Clients = append(lib.Cfg.Clients, config.Client{ID: "cl-gamma", Protocol: "5",
		ClientID: "gamma-buoy", Username: "ops", Endpoints: []string{"ep-gamma"}})
	lib.Cfg.Environments = append(lib.Cfg.Environments, config.Environment{ID: "gamma", Endpoint: "ep-gamma", Clients: []string{"cl-gamma"}})
	// 环境在矩阵的抽屉里看和改（第 2 期删掉了「环境」页）。测试用
	// requestDrawer 打开要测的那个。
	a := &app{lib: lib, section: "reports"}
	a.mock = newMockState()
	a.conn = testConnState(t)
	return a
}

// loadEnvs reads back what the page saved.
func loadEnvs(t *testing.T, a *app) []config.Environment {
	t.Helper()
	cfg, err := config.LoadDir(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Environments
}

// 侧栏的 + 打开新环境：顶栏标题就是名字的输入框，表单里没有 id。什么都
// 不存，地址填了、点保存才存；id 随机生成，不出现在界面上。
func TestNewEnvSavesOnlyWhenComplete(t *testing.T) {
	a := envApp(t)
	tt := ui.NewTester(a.view, 1300, 900)
	if err := tt.Click(msgNewEnvIn("north")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.envEdit.isNew || !a.envEdit.naming {
		t.Fatalf("应打开新环境表单，标题直接可输入名字; isNew=%v naming=%v", a.envEdit.isNew, a.envEdit.naming)
	}
	tt.Type("美西预发")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.envEdit.draft.name != "美西预发" || len(loadEnvs(t, a)) != 2 {
		t.Fatalf("名字应只进草稿，得到 name=%q", a.envEdit.draft.name)
	}
	// 分组的 + 带上这一组的接入点。
	if a.envEdit.draft.endpoint != "ep-alpha" {
		t.Fatalf("在 north 新建应预选它的接入点 ep-alpha，得到 %q", a.envEdit.draft.endpoint)
	}
	a.envEdit.draft.endpoint = ""
	tt.Frame() // 接入点的 tag 一行没了，按钮挪了位置
	if err := tt.Click(msgSaveNewEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envEdit.errField != "endpoint" || len(loadEnvs(t, a)) != 2 {
		t.Fatalf("没选接入点应拒绝，得到 err=%q field=%q", a.envEdit.err, a.envEdit.errField)
	}
	a.envEdit.draft.endpoint = "ep-alpha"
	tt.Frame()
	if err := tt.Click(msgSaveNewEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	envs := loadEnvs(t, a)
	last := envs[len(envs)-1]
	if last.Name != "美西预发" || len(last.ID) != 6 || last.Endpoint != "ep-alpha" {
		t.Fatalf("文件里应多出美西预发、带随机 id，得到 %+v", last)
	}
	if a.envEdit.isNew || a.drawerEnv != last.ID {
		t.Errorf("保存后抽屉应换成它，得到 isNew=%v drawer=%q", a.envEdit.isNew, a.drawerEnv)
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, last.ID) {
			t.Errorf("界面上不该出现内部 id %q: %q", last.ID, s)
		}
	}
}

// 新环境的名字不填，就叫「新环境」；已经有了就往后编号。
func TestNewEnvDefaultName(t *testing.T) {
	a := envApp(t)
	tt := ui.NewTester(a.view, 1300, 900)
	for _, want := range []string{"新环境", "新环境 2"} {
		if err := tt.Click(msgNewEnvIn("north")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if err := tt.Click(msgSaveNewEnv()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		envs := loadEnvs(t, a)
		if got := envs[len(envs)-1].Name; got != want {
			t.Fatalf("默认名应为 %q，得到 %q", want, got)
		}
	}
}

// 复制带上原环境的全部设置，名字是「原名 副本」。
func TestCopyEnvPrefillsAll(t *testing.T) {
	a := envApp(t)
	gamma := a.lib.Cfg.Environments[2]
	a.startNewEnv(&gamma)
	d := a.envEdit.draft
	if d.name != "gamma 副本" || d.endpoint != "ep-gamma" || !slices.Equal(d.clients, []string{"cl-gamma"}) {
		t.Fatalf("复制应带全部设置、名字为副本，得到 %+v", d)
	}
}

// 已有的环境点标题就改名，和连接一样当场存：名字就是侧栏里那一项，标题
// 改了侧栏还是旧名，读起来像没改成。id 不变，引用不断。
func TestRenameEnvFromTitle(t *testing.T) {
	a := envApp(t)
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	if err := tt.Click(msgRenameEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("北岸")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	e, _ := (&config.Config{Environments: loadEnvs(t, a)}).Environment("alpha")
	if e.Name != "北岸" {
		t.Fatalf("应当场存成北岸，得到 %+v", e)
	}
	if !tt.HasText("北岸") {
		t.Errorf("侧栏应显示新名字; texts %q", tt.Texts())
	}

	// 和别的环境重名：不存，说明为什么，框还开着等人改。
	if err := tt.Click(msgRenameEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.TypeKey(ui.Cmd, ui.KeyA, "")
	tt.Type("beta")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	e, _ = (&config.Config{Environments: loadEnvs(t, a)}).Environment("alpha")
	if e.Name != "北岸" || !a.envEdit.naming || a.envEdit.nameEdit.err == "" {
		t.Fatalf("重名不该存，应说明并留着输入框; name=%q naming=%v err=%q", e.Name, a.envEdit.naming, a.envEdit.nameEdit.err)
	}
}

func TestEditEnvSavesOnlyOnSave(t *testing.T) {
	a := envApp(t)
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	a.envEdit.draft.timeout = "x"
	a.envEdit.draft.params = []paramDraft{{"topicPrefix", "eu"}}
	tt.Frame()
	if loadEnvs(t, a)[0].Params["topicPrefix"] == "eu" {
		t.Fatal("没点保存不该写文件")
	}
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envEdit.err != msgBadTimeout() {
		t.Fatalf("超时不对应报错，得到 %q", a.envEdit.err)
	}
	a.envEdit.draft.timeout = "1884"
	tt.Frame()
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	e := loadEnvs(t, a)[0]
	if e.TimeoutMS == nil || *e.TimeoutMS != 1884 || e.Params["topicPrefix"] != "eu" {
		t.Fatalf("保存后文件应是新值，得到 %+v", e)
	}
	if e.Endpoint != "ep-alpha" || !slices.Equal(e.Clients, []string{"cl-v5"}) {
		t.Errorf("没动的接入点和客户端应保留，得到 %q %q", e.Endpoint, e.Clients)
	}
}

func TestEditEnvRequiresEndpoint(t *testing.T) {
	a := envApp(t)
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	tt.Frame()
	a.envEdit.draft.endpoint = ""
	tt.Frame()
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envEdit.err != msgEndpointRequired() || loadEnvs(t, a)[0].Endpoint != "ep-alpha" {
		t.Fatalf("清空接入点应拒绝保存，得到 err=%q", a.envEdit.err)
	}
}

func TestDeleteEnvAfterConfirm(t *testing.T) {
	a := envApp(t)
	a.lib.Plans = []plan.Plan{{ID: "p", Name: "冒烟", Envs: []string{"alpha"}}}
	a.unlocked = map[string]bool{"alpha": true}
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	if err := clickEnvMenuDelete(tt, a, "alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	title, detail := msgDeleteEnvAsk("alpha", []string{"冒烟"})
	if !tt.HasText(title) || !tt.HasText(detail) {
		t.Fatalf("应先问，并提到计划; texts %q", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, e := range loadEnvs(t, a) {
		if e.ID == "alpha" {
			t.Fatal("alpha 应已删掉")
		}
	}
	if a.unlocked["alpha"] {
		t.Error("删掉的环境不该还解锁着")
	}
}

// 环境文件读不出来时（Cfg 为 nil）没有新建：一保存就会把原来的冲掉。
func TestNoNewEnvWithoutLoadedEnvironments(t *testing.T) {
	a := envApp(t)
	a.lib.Cfg = nil
	tt := ui.NewTester(a.view, 1300, 900)
	if _, ok := tt.Find(msgNewEnv()); ok {
		t.Error("环境没载入时不该能新建环境")
	}
}

// 刚加的参数留在最下面，不跳到排序后的位置；存的时候才按名字排。
func TestAddedParamStaysAtTheBottom(t *testing.T) {
	a := envApp(t)
	a.lib.Cfg.Environments[0].Params = map[string]string{"m": "1", "z": "2"}
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 1200)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d := a.envEdit.draft.params
	if len(d) != 3 || d[2] != (paramDraft{}) {
		t.Fatalf("新加的一行应在最下面: %+v", d)
	}
}

// clickEnvMenuDelete deletes env id the way a user does: its row menu's 删除.
func clickEnvMenuDelete(tt *ui.Tester, a *app, id string) error {
	// 删除在矩阵列头的菜单里（第 3 期从抽屉挪回）。
	if err := tt.RightClick(msgEnvHeaderLabel(id, false)); err != nil {
		return err
	}
	tt.Frame()
	return tt.Click(msgDeleteEnvButton())
}

// 超时留空时用的是多少，框里直接写出来；文件里写了 defaultTimeoutMs 就写
// 那个数，没写就是兜底值。
func TestTimeoutPlaceholderSaysTheDefault(t *testing.T) {
	a := envApp(t)
	if got := a.timeoutHint(); got != msgDefaultTimeout(5000) {
		t.Errorf("应写出文件里的默认 5000，得到 %q", got)
	}
	a.lib.Cfg.DefaultTimeoutMS = 0
	if got := a.timeoutHint(); got != msgDefaultTimeout(config.DefaultStepTimeoutMS) {
		t.Errorf("文件没写时应写出兜底值，得到 %q", got)
	}
}

// envClientsApp is envApp with clients cl-a and cl-b allowed on ep-alpha,
// cl-c on ep-beta only, and alpha's drawer open.
func envClientsApp(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	a := envApp(t)
	cfg := a.lib.Cfg.Clone()
	cfg.Environments[0].Clients = nil
	cfg.Clients = append(cfg.Clients,
		config.Client{ID: "cl-a", Name: "设备 A", Protocol: "5", Endpoints: []string{"ep-alpha"}},
		config.Client{ID: "cl-b", Name: "设备 B", Protocol: "5", Endpoints: []string{"ep-alpha", "ep-beta"}},
		config.Client{ID: "cl-c", Name: "设备 C", Protocol: "5", Endpoints: []string{"ep-beta"}})
	if err := a.saveEnvs(cfg); err != nil {
		t.Fatal(err)
	}
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 1400)
	return a, tt
}

// addClientItems is what 添加客户端 offers now: the clients whose name
// shows once more with its menu open (表单里已经列着的名字本来就在).
func addClientItems(t *testing.T, a *app, tt *ui.Tester) []string {
	t.Helper()
	count := func() map[string]int {
		n := map[string]int{}
		for _, s := range tt.Texts() {
			n[s]++
		}
		return n
	}
	before := count()
	if err := tt.Click(msgAddEnvClient()); err != nil {
		t.Fatalf("没有添加客户端: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	after := count()
	var out []string
	for _, cl := range a.lib.Cfg.Clients {
		if after[cl.DisplayName()] > before[cl.DisplayName()] {
			out = append(out, cl.ID)
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	return out
}

// 环境轮流用几个客户端：加两个、把第二个设为默认，存下来是这个顺序。
func TestEnvClientsAddMakeDefaultSave(t *testing.T) {
	a, tt := envClientsApp(t)
	for _, name := range []string{"设备 A", "设备 B"} {
		if err := tt.Click(msgAddEnvClient()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(name); err != nil {
			t.Fatalf("菜单里应有 %s: %v; %q", name, err, tt.Texts())
		}
		tt.Frame()
	}
	if got := a.envEdit.draft.clients; !slices.Equal(got, []string{"cl-a", "cl-b"}) {
		t.Fatalf("加的顺序应保留: %v", got)
	}
	if !tt.HasText(msgEnvDefaultClient()) {
		t.Errorf("第一个应标默认; %q", tt.Texts())
	}
	if err := tt.Click(msgMakeDefault()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := loadEnvs(t, a)[0].Clients; !slices.Equal(got, []string{"cl-b", "cl-a"}) {
		t.Fatalf("设为默认后应 B 在前: %v (err %q)", got, a.envEdit.err)
	}
}

// 添加客户端只列允许这个接入点、还没加上的。
func TestEnvAddClientListsOnlyAllowed(t *testing.T) {
	a, tt := envClientsApp(t)
	if got := addClientItems(t, a, tt); !slices.Equal(got, []string{"cl-v5", "cl-a", "cl-b"}) {
		t.Fatalf("应只列 ep-alpha 上允许的: %v", got)
	}
	a.envEdit.draft.clients = []string{"cl-a"}
	tt.Frame()
	if got := addClientItems(t, a, tt); !slices.Equal(got, []string{"cl-v5", "cl-b"}) {
		t.Fatalf("加过的不该再列: %v", got)
	}
}

// 换接入点：不允许新接入点的客户端从列表里去掉，允许的留着、顺序不变。
func TestEnvEndpointChangeDropsDisallowedClients(t *testing.T) {
	a, tt := envClientsApp(t)
	a.envEdit.draft.clients = []string{"cl-a", "cl-b"}
	tt.Frame()
	if err := tt.Click("ep-alpha  " + envAddress(config.Endpoint{Host: "broker-alpha.local", Port: 1883})); err != nil {
		t.Fatalf("没有接入点下拉: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("ep-beta  broker-beta.local"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.envEdit.draft.clients; !slices.Equal(got, []string{"cl-b"}) {
		t.Fatalf("cl-a 不允许 ep-beta，应去掉: %v", got)
	}
}

// 点列头在矩阵的抽屉里打开那个环境；受保护的环境才有「本轮解锁」。
func TestHeaderOpensEnvDrawerAndUnlock(t *testing.T) {
	a := envApp(t)
	tt := ui.NewTester(a.view, 1200, 900)
	if err := tt.Click(msgEnvHeaderLabel("gamma", false)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.section != "reports" || a.drawerEnv != "gamma" {
		t.Fatalf("应在矩阵的抽屉里打开 gamma，得到 section=%q drawer=%q", a.section, a.drawerEnv)
	}
	d := a.envEdit.draft
	if d.endpoint != "ep-gamma" || !slices.Equal(d.clients, []string{"cl-gamma"}) {
		t.Errorf("表单没装上 gamma 的值: %+v", d)
	}
	if err := tt.Click(msgUnlockThisRun()); err != nil {
		t.Fatalf("受保护环境应有「%s」: %v; texts %q", msgUnlockThisRun(), err, tt.Texts())
	}
	tt.Frame()
	if !a.unlocked["gamma"] {
		t.Error("点了本轮解锁，a.unlocked[gamma] 仍为 false")
	}
	a.requestDrawer("alpha")
	tt.Frame()
	if tt.HasText(msgUnlockThisRun()) {
		t.Error("不受保护的环境不该有解锁开关")
	}
}

func TestEnvClientRowShowsRole(t *testing.T) {
	a, tt := envClientsApp(t)
	a.lib.Cfg.Clients[slices.IndexFunc(a.lib.Cfg.Clients, func(c config.Client) bool { return c.ID == "cl-a" })].Role = "设备"
	a.envEdit.draft.clients = []string{"cl-a"}
	tt.Frame()
	if !tt.HasText("设备") {
		t.Errorf("客户端旁应写角色: %q", tt.Texts())
	}
}

func TestAddClientWithTakenRoleDisabled(t *testing.T) {
	a, tt := envClientsApp(t)
	for i := range a.lib.Cfg.Clients {
		if id := a.lib.Cfg.Clients[i].ID; id == "cl-a" || id == "cl-b" {
			a.lib.Cfg.Clients[i].Role = "设备"
		}
	}
	a.envEdit.draft.clients = []string{"cl-a"}
	tt.Frame()
	if err := tt.Click(msgAddEnvClient()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	const item = "设备 B（角色「设备」已有）"
	if err := tt.Click(item); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	tt.Frame()
	if got := a.envEdit.draft.clients; !slices.Equal(got, []string{"cl-a"}) {
		t.Errorf("角色已有的客户端不该加得上: %v", got)
	}
}
