package migrate

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/vars"
)

// fakeKeychain is the login keychain, in memory.
type fakeKeychain map[string]creds.Credential

func (k fakeKeychain) Resolve(alias string) (creds.Credential, error) {
	if c, ok := k[alias]; ok {
		return c, nil
	}
	return creds.Credential{}, creds.ErrMiss
}
func (k fakeKeychain) Set(alias string, c creds.Credential) error { k[alias] = c; return nil }
func (k fakeKeychain) Delete(alias string) error                  { delete(k, alias); return nil }

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

var testKey = creds.MasterKey{1, 2, 3}

// workspace writes files into a new data directory.
func workspace(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// loaded is a migrated directory, read back with the new code only.
type loaded struct {
	cfg  *config.Config
	sets []paramset.Set
	wb   []config.WorkbenchConn
}

func load(t *testing.T, dir string) loaded {
	t.Helper()
	cfg, err := config.LoadDir(dir)
	if err != nil {
		t.Fatalf("转换后的目录读不出来: %v", err)
	}
	sets, _, err := paramset.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	wb, err := config.LoadWorkbench(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return loaded{cfg, sets, wb}
}

// cell is what (set, env) dials with after migration, and the password.
func (l loaded) cell(t *testing.T, setID, envID string) (config.ConnectParams, string) {
	t.Helper()
	e, ok := l.cfg.Environment(envID)
	if !ok {
		t.Fatalf("没有环境 %s", envID)
	}
	var s paramset.Set
	for _, x := range l.sets {
		if x.ID == setID {
			s = x
		}
	}
	pick := paramset.Identify(l.cfg, e, s)
	var cl *config.Client
	if pick.ClientID != "" {
		c, _ := l.cfg.Client(pick.ClientID)
		cl = &c
	}
	params := map[string]string{}
	for k, v := range e.Params {
		params[k] = v
	}
	for k, v := range s.For(e.ID) {
		params[k] = v
	}
	p, blocked := engine.Compose(l.cfg.EnvEndpoint(e), cl, vars.Scope{Params: params}, e.DisplayName())
	if blocked != "" {
		t.Fatalf("格子 %s/%s 被阻塞: %s", setID, envID, blocked)
	}
	pw := ""
	if cl != nil && cl.Password != "" {
		var err error
		if pw, err = creds.Open(testKey, cl.Password); err != nil {
			t.Fatal(err)
		}
	}
	return p, pw
}

func TestMigrateMixedLayerCell(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: a1b2c3
    name: US Prod
    connect: { host: b.example.com, port: 1883, protocol: "5", username: alice }
`,
		"paramsets.yaml": `param_sets:
  - id: fw
    name: FW
    params: { sn: SN1 }
    connect: { clientId: "{{params.sn}}-x" }
`,
		"credentials.yaml": "passwords:\n  env/a1b2c3: pw-env\n",
	})
	if _, err := Run(dir, testKey, Sources{Getenv: env(nil)}); err != nil {
		t.Fatal(err)
	}
	l := load(t, dir)
	p, pw := l.cell(t, "fw", "a1b2c3")
	if p.ClientID != "SN1-x" || p.Username != "alice" || p.Protocol != "5" || p.Host != "b.example.com" || pw != "pw-env" {
		t.Errorf("参数集格子 = %+v pw=%q", p, pw)
	}
	p, pw = l.cell(t, "", "a1b2c3")
	if p.ClientID != "" || p.Username != "alice" || pw != "pw-env" {
		t.Errorf("环境自身的格子 = %+v pw=%q", p, pw)
	}
}

func TestMigrateDedupEndpoints(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: Alpha
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1" }
  - id: e2
    name: Beta
    connect: { host: b.example.com, port: 1883, protocol: "5" }
`,
		"connections.yaml": `connections:
  - id: c1
    name: Mine
    connect: { host: b.example.com, port: 1883, protocol: "5", clientId: fixed-1 }
`,
	})
	rep, err := Run(dir, testKey, Sources{Getenv: env(nil)})
	if err != nil {
		t.Fatal(err)
	}
	l := load(t, dir)
	if len(l.cfg.Endpoints) != 1 || rep.Endpoints != 1 {
		t.Fatalf("接入点 = %d（报告 %d），想要 1", len(l.cfg.Endpoints), rep.Endpoints)
	}
	if len(rep.Merged) != 1 || !strings.Contains(rep.Merged[0], "Beta") || !strings.Contains(rep.Merged[0], "Mine") {
		t.Errorf("Merged = %q", rep.Merged)
	}
	if len(l.wb) != 1 || l.wb[0].ClientID != "fixed-1" || l.wb[0].Endpoint != l.cfg.Endpoints[0].ID {
		t.Errorf("工作台连接 = %+v", l.wb)
	}
}

func TestMigrateSplitProtected(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: Prod
    protected: true
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1" }
  - id: e2
    name: Shadow
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1" }
`,
	})
	rep, err := Run(dir, testKey, Sources{Getenv: env(nil)})
	if err != nil {
		t.Fatal(err)
	}
	l := load(t, dir)
	if len(l.cfg.Endpoints) != 2 {
		t.Fatalf("接入点 = %d，想要 2", len(l.cfg.Endpoints))
	}
	e1, _ := l.cfg.Environment("e1")
	e2, _ := l.cfg.Environment("e2")
	if !l.cfg.Protected(e1) || l.cfg.Protected(e2) {
		t.Error("受保护状态变了")
	}
	if len(rep.SplitProtected) != 1 {
		t.Errorf("SplitProtected = %q", rep.SplitProtected)
	}
}

func TestMigrateTagConflict(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: A
    labels: { region: us, stage: prod }
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1" }
  - id: e2
    name: B
    labels: { region: eu }
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1" }
`,
	})
	rep, err := Run(dir, testKey, Sources{Getenv: env(nil)})
	if err != nil {
		t.Fatal(err)
	}
	l := load(t, dir)
	if got := l.cfg.Endpoints[0].Tags; got["region"] != "us" || got["stage"] != "prod" {
		t.Errorf("tags = %v，应取第一个环境的", got)
	}
	if len(rep.TagConflicts) != 1 || !strings.Contains(rep.TagConflicts[0], "B") {
		t.Errorf("TagConflicts = %q", rep.TagConflicts)
	}
}

func TestMigrateAnonymousWithV5(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: A
    connect:
      host: b.example.com
      port: 1883
      protocol: "5"
      will: { topic: lwt, payload: "off", qos: 1 }
`,
	})
	if _, err := Run(dir, testKey, Sources{Getenv: env(nil)}); err != nil {
		t.Fatal(err)
	}
	l := load(t, dir)
	e, _ := l.cfg.Environment("e1")
	cl, ok := l.cfg.Client(e.Client)
	if !ok || cl.Username != "" || cl.Will == nil || cl.Will.Topic != "lwt" || cl.Protocol != "5" {
		t.Fatalf("匿名客户端 = %+v (ok=%v)", cl, ok)
	}
}

func hashDir(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = sha256.Sum256(data)
	}
	return out
}

func TestMigrateCredRefUnresolved(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: Lost
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1", credentialRef: nope }
`,
		"credentials.yaml": "passwords: {}\n",
	})
	before := hashDir(t, dir)
	_, err := Run(dir, testKey, Sources{Keychain: fakeKeychain{}, Getenv: env(nil)})
	if err == nil || !strings.Contains(err.Error(), "Lost") {
		t.Fatalf("err = %v，应点名环境 Lost", err)
	}
	// 卡住的人要知道怎么过去：给别名的环境变量，或带着凭据文件跑 buoy migrate（review I7）。
	for _, hint := range []string{"BUOY_CRED_NOPE_USERNAME", "buoy migrate --creds"} {
		if !strings.Contains(err.Error(), hint) {
			t.Errorf("err = %v，应提到 %s", err, hint)
		}
	}
	after := hashDir(t, dir)
	if len(before) != len(after) {
		t.Fatalf("目录变了: %v → %v", before, after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s 被改了", k)
		}
	}
}

func TestMigrateCredRefResolves(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: Dev
    params: { account: dev-01 }
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1", credentialRef: "{{params.account}}" }
`,
	})
	src := Sources{Getenv: env(map[string]string{
		"BUOY_CRED_DEV_01_USERNAME": "bob", "BUOY_CRED_DEV_01_PASSWORD": "s3",
	})}
	if _, err := Run(dir, testKey, src); err != nil {
		t.Fatal(err)
	}
	p, pw := load(t, dir).cell(t, "", "e1")
	if p.Username != "bob" || pw != "s3" {
		t.Errorf("别名解析后 = %q/%q", p.Username, pw)
	}
}

func TestMigrateEnvVars(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: a1b2c3
    name: US Prod
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1", username: u }
`,
	})
	src := Sources{Keychain: fakeKeychain{"env/a1b2c3": {Password: "kc"}}, Getenv: env(nil)}
	rep, err := Run(dir, testKey, src)
	if err != nil {
		t.Fatal(err)
	}
	want := [2]string{"BUOY_PASSWORD_ENV_A1B2C3", "BUOY_PASSWORD_US_PROD"}
	if !slices.Contains(rep.EnvVars, want) {
		t.Errorf("EnvVars = %q，应含 %q", rep.EnvVars, want)
	}
	if _, pw := load(t, dir).cell(t, "", "a1b2c3"); pw != "kc" {
		t.Errorf("钥匙串里的密码没搬过来: %q", pw)
	}
	if _, ok := src.Keychain.(fakeKeychain)["env/a1b2c3"]; ok {
		t.Error("旧钥匙串条目没删")
	}
}

func TestMigrateMissingPassword(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: NoPw
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1", username: u }
`,
	})
	rep, err := Run(dir, testKey, Sources{Getenv: env(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.MissingPasswords) != 1 || !strings.Contains(rep.MissingPasswords[0], "NoPw") {
		t.Errorf("MissingPasswords = %q", rep.MissingPasswords)
	}
}

// 参数集在所有非受保护环境上落到同一个客户端：压缩成「所有环境」一层。
func TestMigrateSetCompressesToClient(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `environments:
  - id: e1
    name: A
    connect: { host: a.example.com, port: 1883, protocol: "3.1.1" }
  - id: e2
    name: B
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1" }
  - id: e3
    name: P
    protected: true
    connect: { host: p.example.com, port: 1883, protocol: "3.1.1" }
`,
		"paramsets.yaml": `param_sets:
  - id: s
    name: S
    connect: { username: shared }
    connect_by_env:
      e3: { username: prod-user }
`,
		"credentials.yaml": "passwords:\n  set/s: pw\n  set/s/e3: pw3\n",
	})
	if _, err := Run(dir, testKey, Sources{Getenv: env(nil)}); err != nil {
		t.Fatal(err)
	}
	l := load(t, dir)
	s := l.sets[0]
	if s.Client == "" || len(s.ClientsByEnv) != 1 || s.ClientsByEnv["e3"] == "" {
		t.Errorf("参数集 = client %q byEnv %v", s.Client, s.ClientsByEnv)
	}
	for _, e := range []string{"e1", "e2"} {
		if p, pw := l.cell(t, "s", e); p.Username != "shared" || pw != "pw" {
			t.Errorf("%s: %q/%q", e, p.Username, pw)
		}
	}
	if p, pw := l.cell(t, "s", "e3"); p.Username != "prod-user" || pw != "pw3" {
		t.Errorf("e3: %q/%q", p.Username, pw)
	}
}

func TestMigrateIdempotent(t *testing.T) {
	dir := workspace(t, map[string]string{
		"environments.yaml": `defaultTimeoutMs: 4000
environments:
  - id: e1
    name: A
    connect: { host: b.example.com, port: 1883, protocol: "3.1.1" }
`,
		"credentials.yaml": "passwords: {}\n",
	})
	if !Needed(dir) {
		t.Fatal("旧目录应当需要转换")
	}
	if _, err := Run(dir, testKey, Sources{Getenv: env(nil)}); err != nil {
		t.Fatal(err)
	}
	if Needed(dir) {
		t.Fatal("转换后仍说需要转换")
	}
	if _, err := os.Stat(filepath.Join(dir, "environments.yaml.pre-2026-12.bak")); err != nil {
		t.Errorf("旧文件没留备份: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "credentials.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("credentials.yaml 应已删除: %v", err)
	}
	if l := load(t, dir); l.cfg.DefaultTimeoutMS != 4000 {
		t.Errorf("工作区设置丢了: %d", l.cfg.DefaultTimeoutMS)
	}
	_, err := Run(dir, testKey, Sources{Getenv: env(nil)})
	if err == nil || !strings.Contains(err.Error(), "不需要转换") {
		t.Errorf("再转一次 err = %v", err)
	}
}

func TestReportText(t *testing.T) {
	r := Report{Endpoints: 2, Clients: 3, MissingPasswords: []string{"客户端 X"},
		EnvVars: [][2]string{{"BUOY_PASSWORD_ENV_A", "BUOY_PASSWORD_X"}}}
	s := r.Text()
	for _, want := range []string{"2", "3", "客户端 X", "BUOY_PASSWORD_ENV_A", "BUOY_PASSWORD_X"} {
		if !strings.Contains(s, want) {
			t.Errorf("报告缺 %q:\n%s", want, s)
		}
	}
}
