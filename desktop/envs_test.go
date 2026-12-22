package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/plan"
)

// envApp is an app on the matrix (environments live in its drawer) over paramSetApp's library.
func envApp(t *testing.T, set paramset.Set) *app {
	t.Helper()
	// 环境在矩阵的抽屉里看和改（第 2 期删掉了「环境」页）。测试用
	// requestDrawer 打开要测的那个。
	a := paramSetApp(t, set)
	a.section = "reports"
	a.matrixMode = modeResults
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
	a := envApp(t, paramset.Set{ID: "s"})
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
	a := envApp(t, paramset.Set{ID: "s"})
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
	a := envApp(t, paramset.Set{ID: "s"})
	gamma := a.lib.Cfg.Environments[2]
	a.startNewEnv(&gamma)
	d := a.envEdit.draft
	if d.name != "gamma 副本" || d.endpoint != "ep-gamma" || d.client != "cl-gamma" {
		t.Fatalf("复制应带全部设置、名字为副本，得到 %+v", d)
	}
}

// 已有的环境点标题就改名，和连接一样当场存：名字就是侧栏里那一项，标题
// 改了侧栏还是旧名，读起来像没改成。id 不变，引用不断。
func TestRenameEnvFromTitle(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s"})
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
	a := envApp(t, paramset.Set{ID: "s"})
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	a.envEdit.draft.timeout = "x"
	a.envEdit.draft.params = []envParamDraft{{"topicPrefix", "eu"}}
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
	if e.Endpoint != "ep-alpha" || e.Client != "cl-v5" {
		t.Errorf("没动的接入点和客户端应保留，得到 %q %q", e.Endpoint, e.Client)
	}
}

func TestEditEnvRequiresEndpoint(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s"})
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

func TestDeleteEnvBlockedBySetOnlyOnIt(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s", Name: "只跑 alpha", Environments: map[string]map[string]string{"alpha": {}}})
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	if err := clickEnvMenuDelete(tt, a, "alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envEdit.err != msgDeleteEnvBlocked([]string{"只跑 alpha"}) || a.delAsk.open {
		t.Fatalf("应拒绝并说明，得到 err=%q asking=%v", a.envEdit.err, a.delAsk.open)
	}
}

func TestDeleteEnvCleansSetsAfterConfirm(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s", Environments: map[string]map[string]string{
		"alpha": {"sn": "1"}, "beta": {"sn": "2"}}})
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
	set := loadSets(t, a)[0]
	if _, ok := set.Environments["alpha"]; ok || set.Environments["beta"]["sn"] != "2" {
		t.Errorf("参数集里 alpha 那一列应删掉、beta 留着，得到 %v", set.Environments)
	}
	if a.unlocked["alpha"] {
		t.Error("删掉的环境不该还解锁着")
	}
}

// 环境文件读不出来时（Cfg 为 nil）没有新建：一保存就会把原来的冲掉。
func TestNoNewEnvWithoutLoadedEnvironments(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s"})
	a.lib.Cfg = nil
	tt := ui.NewTester(a.view, 1300, 900)
	if _, ok := tt.Find(msgNewEnv()); ok {
		t.Error("环境没载入时不该能新建环境")
	}
}

// 刚加的参数留在最下面，不跳到排序后的位置。
func TestAddedParamStaysAtTheBottom(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Params: map[string]string{"m": "1", "z": "2"}})
	tt := ui.NewTester(a.view, 1400, 900)
	if err := tt.Click(msgAddParam()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("a")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("3")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	ra, _ := tt.Find("a")
	rz, _ := tt.Find("z")
	if ra.Y <= rz.Y {
		t.Fatalf("新加的 a 应在 z 下面: a.Y=%.0f z.Y=%.0f", ra.Y, rz.Y)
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
	a := envApp(t, paramset.Set{ID: "s"})
	if got := a.timeoutHint(); got != msgDefaultTimeout(5000) {
		t.Errorf("应写出文件里的默认 5000，得到 %q", got)
	}
	a.lib.Cfg.DefaultTimeoutMS = 0
	if got := a.timeoutHint(); got != msgDefaultTimeout(config.DefaultStepTimeoutMS) {
		t.Errorf("文件没写时应写出兜底值，得到 %q", got)
	}
}
