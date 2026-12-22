package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/vars"
)

// wbCfg: two endpoints, a client allowed on one, a templated client, and
// environments on them.
func wbCfg() *config.Config {
	return &config.Config{
		Endpoints: []config.Endpoint{
			{ID: "ep-us", Name: "美国", Host: "us.example", Port: 1883, Tags: config.Tags{"region": "us"}},
			{ID: "ep-eu", Name: "欧洲", Host: "eu.example", Port: 1883, Tags: config.Tags{"region": "eu"}},
		},
		Clients: []config.Client{
			{ID: "us-only", Name: "只连美国", Protocol: "5", Endpoints: []string{"ep-us"}},
			{ID: "dev", Name: "设备", Protocol: "5", Username: "{{params.account}}", Endpoints: []string{"ep-us", "ep-eu"}},
		},
		Environments: []config.Environment{
			{ID: "us-dev", Name: "美国开发", Endpoint: "ep-us", Client: "us-only", Params: map[string]string{"account": "alice"}},
			{ID: "us-bare", Name: "美国空", Endpoint: "ep-us"},
		},
	}
}

// wbApp is an app on a data directory holding cfg, saved.
func wbApp(t *testing.T, cfg *config.Config) *app {
	t.Helper()
	a := catalogApp(t, cfg)
	if err := config.Save(a.lib.Dir, cfg); err != nil {
		t.Fatal(err)
	}
	a.section = "connect"
	a.conn.ensure()
	a.attachConnStore()
	return a
}

func wbTester(a *app) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.tok = nil
		a.connForm(c)
	}, 900, 800)
}

func TestPickerListsOnlyAllowedEndpoints(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	if s.form.Endpoint != "ep-us" {
		t.Errorf("只允许一个接入点的客户端应直接选上它，得到 %q", s.form.Endpoint)
	}
	s.form.Endpoint = ""
	tt := wbTester(a)
	tt.Frame()
	if err := tt.Click(msgWbPickEndpoint()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("美国  us.example") {
		t.Errorf("应列出允许的接入点: %q", tt.Texts())
	}
	if tt.HasText("欧洲  eu.example") {
		t.Error("不允许的接入点不该出现在下拉里")
	}
	// 换成一个不允许当前接入点的客户端：接入点清掉。
	s.form.Endpoint = "ep-eu"
	a.pickClient(s, "us-only")
	if s.form.Endpoint != "ep-us" {
		t.Errorf("不允许的接入点应被换掉，得到 %q", s.form.Endpoint)
	}
}

func TestPickerTemplateNeedsScope(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "dev")
	a.pickEndpoint(s, "ep-us")
	if got := a.connMissing(s.form); got != msgScopeNeedsEnv() {
		t.Errorf("有模板没选环境: %q", got)
	}
	tt := wbTester(a)
	tt.Frame()
	if !tt.HasText(msgScopeNeedsEnv()) {
		t.Errorf("原因应写在选择器下方: %q", tt.Texts())
	}
	s.form.ScopeEnv = "us-bare" // 没有 account
	if got := a.connMissing(s.form); got == "" || !strings.Contains(got, "account") {
		t.Errorf("缺参数应说出缺哪个: %q", got)
	}
	s.form.ScopeEnv = "us-dev"
	if got := a.connMissing(s.form); got != "" {
		t.Errorf("参数齐了还说缺: %q", got)
	}
	// 换到别的接入点：不在那上面的环境不再作数。
	a.pickEndpoint(s, "ep-eu")
	if s.form.ScopeEnv != "" {
		t.Errorf("换接入点后环境应清掉，得到 %q", s.form.ScopeEnv)
	}
}

func TestWorkbenchStableClientID(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	a.saveConn()
	if s.formErr != "" {
		t.Fatal(s.formErr)
	}
	connect := func(s *connSession) string {
		s.liveForm = s.form
		o, err := a.sessionOptions(s)
		if err != nil {
			t.Fatal(err)
		}
		return o.ConnectParams.ClientID
	}
	first := connect(s)
	if first == "" || connect(s) != first {
		t.Errorf("两次连接的 ClientID 应相同且非空: %q", first)
	}
	data, err := os.ReadFile(filepath.Join(a.lib.Dir, config.WorkbenchFile))
	if err != nil || !strings.Contains(string(data), first) {
		t.Errorf("生成的 ClientID 应存进 workbench.yaml: %s %v", data, err)
	}
	a.newConn()
	other := a.conn.cur()
	a.pickClient(other, "us-only")
	if got := connect(other); got == first {
		t.Errorf("两条工作台连接的 ClientID 不该一样: %q", got)
	}
}

func TestOpenFromEnvUsesRefs(t *testing.T) {
	cfg := wbCfg()
	a := wbApp(t, cfg)
	a.lib.ParamSets = []paramset.Set{{ID: "s1", ClientsByEnv: map[string]string{"us-dev": "dev"}}}
	before := map[string][]byte{}
	for _, f := range []string{config.EndpointsFile, config.ClientsFile, "environments.yaml"} {
		before[f], _ = os.ReadFile(filepath.Join(a.lib.Dir, f))
	}
	if blocked := a.openInWorkbench("us-dev", "s1"); blocked != "" {
		t.Fatal(blocked)
	}
	got := a.conn.cur().form
	want := connParams{ID: got.ID, Client: "dev", Endpoint: "ep-us", ScopeEnv: "us-dev", ScopeSet: "s1"}
	if got != want {
		t.Errorf("form = %+v\nwant %+v", got, want)
	}
	for f, b := range before {
		now, _ := os.ReadFile(filepath.Join(a.lib.Dir, f))
		if string(now) != string(b) {
			t.Errorf("打开工作台改了 %s", f)
		}
	}
	if _, err := os.Stat(filepath.Join(a.lib.Dir, config.WorkbenchFile)); err == nil {
		t.Error("没保存的会话不该写 workbench.yaml")
	}
}

func TestSaveAsEnvWritesRefsOnly(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	a.startSaveAsEnv(s)
	s.saveEnv.name = "新美国"
	if err := a.commitSaveAsEnv(s); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadDir(a.lib.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var e config.Environment
	for _, x := range cfg.Environments {
		if x.Name == "新美国" {
			e = x
		}
	}
	want := config.Environment{ID: e.ID, Name: "新美国", Endpoint: "ep-us", Client: "us-only"}
	if e.ID == "" || e.Endpoint != want.Endpoint || e.Client != want.Client || e.Params != nil || e.TimeoutMS != nil {
		t.Errorf("新环境 = %+v", e)
	}
	if len(cfg.Endpoints) != 2 || len(cfg.Clients) != 2 {
		t.Error("存成环境不该新增接入点或客户端")
	}
}

func TestEditEndpointFromWorkbenchAffectsEnv(t *testing.T) {
	a := wbApp(t, wbCfg())
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	tt := wbTester(a)
	tt.Frame()
	if err := tt.Click(msgEditInCatalog()); err != nil { // 客户端旁的「编辑」
		t.Fatal(err)
	}
	a.showEndpoint("ep-us") // 接入点旁的「编辑」做的事
	if a.section != "catalog" || a.catalog.ep.of != "ep-us" {
		t.Fatalf("应打开连接信息页的接入点表单: %q %+v", a.section, a.catalog.ep)
	}
	a.catalog.ep.d.port = "1884"
	if !a.saveEndpoint() {
		t.Fatal(a.catalog.ep.err)
	}
	e, _ := a.lib.Cfg.Environment("us-dev")
	cl, _ := a.lib.Cfg.Client("us-only")
	p, blocked := engine.Compose(a.lib.Cfg.EnvEndpoint(e), &cl, vars.Scope{}, e.DisplayName())
	if blocked != "" || p.Port != 1884 {
		t.Errorf("环境拼装出的端口 = %d (%s)", p.Port, blocked)
	}
	if got := a.connAddr(s.form); !strings.HasSuffix(got, ":1884") {
		t.Errorf("工作台的地址 = %q", got)
	}
}

// 从环境打开的会话本来就是那个环境：不该再提供「存成环境」，客户端没有模板
// 也一样（review：原先只看取值范围，没模板时范围是空的）。
func TestSaveAsEnvHiddenForSessionFromEnv(t *testing.T) {
	a := wbApp(t, wbCfg())
	if blocked := a.openInWorkbench("us-dev", ""); blocked != "" {
		t.Fatal(blocked)
	}
	tt := wbTester(a)
	tt.Frame()
	if tt.HasText(msgSaveAsEnv()) {
		t.Error("从环境打开的会话不该有「存成环境」")
	}
}

// 运行中 workbench.yaml 坏了、重载读不出来：保存不能拿内存里那份去盖它。
func TestWorkbenchNotOverwrittenWhenReloadFailed(t *testing.T) {
	a := wbApp(t, wbCfg())
	path := filepath.Join(a.lib.Dir, config.WorkbenchFile)
	if err := os.WriteFile(path, []byte("connections: [oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.lib.WorkbenchErr = os.ErrInvalid // 重载读坏文件后的状态
	s := a.conn.cur()
	a.pickClient(s, "us-only")
	a.saveConn()
	if s.formErr == "" {
		t.Error("应拒绝保存")
	}
	if data, _ := os.ReadFile(path); string(data) != "connections: [oops" {
		t.Errorf("坏文件被覆盖了: %s", data)
	}
}
