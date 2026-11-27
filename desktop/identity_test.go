package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/paramset"
)

// fakeKeychain is a keychain kept in memory.
type fakeKeychain map[string]creds.Credential

func (k fakeKeychain) Resolve(a string) (creds.Credential, error) {
	c, ok := k[a]
	if !ok {
		return creds.Credential{}, creds.ErrMiss
	}
	return c, nil
}
func (k fakeKeychain) Set(a string, c creds.Credential) error { k[a] = c; return nil }
func (k fakeKeychain) Delete(a string) error                  { delete(k, a); return nil }

// withKeychain gives a an API whose keychain is kept in memory.
func withKeychain(a *app) fakeKeychain {
	kc := fakeKeychain{}
	a.api = &API{keychain: kc}
	return kc
}

// fileHas reports whether credentials.yaml mentions s.
func fileHas(t *testing.T, a *app, s string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(a.lib.Dir, config.CredentialsFile))
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(data), s)
}

func storedPassword(t *testing.T, a *app, key string) string {
	t.Helper()
	pw, err := a.passwords().Get(key)
	if err != nil {
		return ""
	}
	return pw
}

// 环境表单里是用户名和密码，不再是凭据别名；密码存进 credentials.yaml，
// 不进 environments.yaml。
func TestEnvFormSavesUsernameAndPassword(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s"})
	withKeychain(a)
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	if tt.HasText(msgEnvCred()) {
		t.Error("没有旧别名的环境不该再显示「凭据别名」")
	}
	a.envEdit.draft.username = "ops"
	a.envEdit.draft.password = "pw1"
	tt.Frame()
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u := loadEnvs(t, a)[0].Connect.Username; u != "ops" {
		t.Fatalf("用户名应存进环境，得到 %q", u)
	}
	if got := storedPassword(t, a, "env/alpha"); got != "pw1" {
		t.Fatalf("密码应存在 env/alpha，得到 %q", got)
	}
	data, _ := os.ReadFile(filepath.Join(a.lib.Dir, config.EnvironmentsFile))
	if strings.Contains(string(data), "pw1") {
		t.Error("environments.yaml 里不该有密码")
	}
	if a.envEdit.draft.password != "" {
		t.Error("存过之后输入框不该还留着明文")
	}

	// 清掉用户名：那一层的密码一起删。
	a.envEdit.draft.username = ""
	tt.Frame()
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := storedPassword(t, a, "env/alpha"); got != "" {
		t.Errorf("清掉用户名后密码应删掉，还剩 %q", got)
	}
}

// 受保护环境的密码只进钥匙串。
func TestProtectedEnvPasswordGoesToKeychainOnly(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s"})
	kc := withKeychain(a)
	a.requestDrawer("gamma")
	tt := ui.NewTester(a.view, 1300, 900)
	a.envEdit.draft.username = "prod-ops"
	a.envEdit.draft.password = "secret"
	tt.Frame()
	if err := tt.Click(msgSaveEnv()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if kc["env/gamma"].Password != "secret" {
		t.Fatalf("应写进钥匙串, got %+v", kc)
	}
	if fileHas(t, a, "secret") {
		t.Error("受保护环境的密码不该进 credentials.yaml")
	}
}

// 身份三行每个参数集都有，没有用例引用参数时也在；什么都没给时写清会怎样。
func TestIdentityRowsAlwaysShown(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	withKeychain(a)
	a.lib.Cfg.Environments[2].Connect.ClientID = ""
	a.lib.Cfg.Environments[2].Connect.CredentialRef = ""
	tt := ui.NewTester(a.view, 1400, 800)
	for _, s := range []string{msgIdentityLabel(paramset.ClientIDField), msgIdentityLabel(paramset.UsernameField),
		msgPasswordLabel(), msgAutoClientIDCell(), msgAnonymousCell()} {
		if !tt.HasText(s) {
			t.Errorf("缺少 %q; texts %q", s, tt.Texts())
		}
	}
}

// 用户名填在「所有环境」那一格；密码跟着它，存在 set/<id>，不进 paramsets.yaml。
func TestSharedUsernameAndItsPassword(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	withKeychain(a)
	a.lib.Cfg.Environments[2].Connect.ClientID = ""
	a.lib.Cfg.Environments[2].Connect.CredentialRef = ""
	tt := ui.NewTester(a.view, 1400, 800)
	if err := tt.Click(msgEditIdentity(paramset.UsernameField, "")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("qa")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := loadSets(t, a)[0].Connect.Username; got != "qa" {
		t.Fatalf("用户名应存成所有环境的 qa，得到 %q", got)
	}
	if !tt.HasText(msgPasswordUnsetCell()) {
		t.Fatalf("有用户名没密码应写「%s」; texts %q", msgPasswordUnsetCell(), tt.Texts())
	}
	if err := tt.Click(msgEditPassword("")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("pw1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := storedPassword(t, a, "set/s"); got != "pw1" {
		t.Fatalf("密码应存在 set/s，得到 %q", got)
	}
	if !tt.HasText(msgPasswordSetCell()) {
		t.Errorf("存了应显示「%s」; texts %q", msgPasswordSetCell(), tt.Texts())
	}
	data, _ := os.ReadFile(filepath.Join(a.lib.Dir, "paramsets.yaml"))
	if strings.Contains(string(data), "pw1") {
		t.Error("paramsets.yaml 里不该有密码")
	}
	// 受保护的 gamma 不吃「所有环境」那一层：横跨的一格要说出来。
	if !tt.HasText(msgProtectedSkipsShared([]string{envHeaderLabel(a.lib.Cfg.Environments[2])})) {
		t.Errorf("应标出受保护环境不用这一格; texts %q", tt.Texts())
	}

	// 清掉用户名：那一层的密码一起删。
	if err := tt.Click(msgEditIdentity(paramset.UsernameField, "")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	replaceText(tt, "")
	if got := storedPassword(t, a, "set/s"); got != "" {
		t.Errorf("清掉用户名后 set/s 的密码应删掉，还剩 %q", got)
	}
}

// 按环境给的用户名盖过所有环境那一层；没按环境给的格子淡显「所有环境」的值。
// 按环境那一格的密码存在 set/<id>/<env>。
func TestPerEnvUsernameAndPassword(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Connect: paramset.Identity{Username: "qa"},
		ConnectByEnv: map[string]paramset.Identity{"alpha": {Username: "dev-a"}}})
	withKeychain(a)
	tt := ui.NewTester(a.view, 1400, 800)
	if !tt.HasText("dev-a") || !tt.HasText("qa") {
		t.Fatalf("alpha 写 dev-a，beta 淡显 qa; texts %q", tt.Texts())
	}
	if err := tt.Click(msgEditPassword("alpha")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("pa")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := storedPassword(t, a, "set/s/alpha"); got != "pa" {
		t.Fatalf("alpha 的密码应存在 set/s/alpha，得到 %q", got)
	}
}

// 用户名是环境给的：密码在「环境」页设置，这里只读。
func TestEnvLayerPasswordIsReadOnlyHere(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	withKeychain(a)
	for i := range a.lib.Cfg.Environments {
		a.lib.Cfg.Environments[i].Connect.Username = "ops-" + a.lib.Cfg.Environments[i].ID
		a.lib.Cfg.Environments[i].Connect.CredentialRef = ""
	}
	tt := ui.NewTester(a.view, 1400, 800)
	if _, ok := tt.Find(msgEditPassword("alpha")); ok {
		t.Error("环境给的用户名，密码不该在参数集表格里改")
	}
	if !tt.HasText("ops-alpha") {
		t.Errorf("应淡显环境给的用户名; texts %q", tt.Texts())
	}
}

// 复制参数集带上它的密码；删除参数集，它的密码一起删。
func TestCopyAndDeleteSetCarryPasswords(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Name: "固件", Connect: paramset.Identity{Username: "qa"}})
	withKeychain(a)
	if err := a.setPassword("set/s", "pw", false); err != nil {
		t.Fatal(err)
	}
	a.copyParamSet(a.lib.ParamSets[0])
	cp := a.lib.ParamSets[1]
	if got := storedPassword(t, a, paramset.SetPasswordKey(cp.ID)); got != "pw" {
		t.Fatalf("副本应带上密码，得到 %q", got)
	}
	a.deleteParamSet("s")
	if got := storedPassword(t, a, "set/s"); got != "" {
		t.Errorf("删掉参数集后密码应删掉，还剩 %q", got)
	}
}

// 「按环境分开」把所有环境的用户名抄到每个不受保护的环境，密码跟着抄；
// 「合并」反过来，各环境的值和密码都一样才合。
func TestSwitchUsernameMovesPassword(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Connect: paramset.Identity{Username: "qa"}})
	withKeychain(a)
	if err := a.setPassword("set/s", "pw", false); err != nil {
		t.Fatal(err)
	}
	envs := a.tableEnvs()
	a.switchIdentity(a.lib.ParamSets[0], paramset.UsernameField, false, envs)
	got := a.lib.ParamSets[0]
	if got.Connect.Username != "" || got.ConnectByEnv["alpha"].Username != "qa" || got.ConnectByEnv["beta"].Username != "qa" {
		t.Fatalf("分开后应是按环境的 qa, got %+v", got)
	}
	if _, ok := got.ConnectByEnv["gamma"]; ok {
		t.Error("受保护的 gamma 不该被抄进去")
	}
	if storedPassword(t, a, "set/s/alpha") != "pw" || storedPassword(t, a, "set/s") != "" {
		t.Fatal("密码应跟着搬到各环境那一层")
	}

	a.switchIdentity(a.lib.ParamSets[0], paramset.UsernameField, true, envs)
	got = a.lib.ParamSets[0]
	if got.Connect.Username != "qa" || got.ConnectByEnv != nil {
		t.Fatalf("合并后应回到所有环境的 qa, got %+v", got)
	}
	if storedPassword(t, a, "set/s") != "pw" || storedPassword(t, a, "set/s/alpha") != "" {
		t.Fatal("密码应跟着合回所有环境那一层")
	}

	// 密码不一样：不合，说明原因。
	a.switchIdentity(a.lib.ParamSets[0], paramset.UsernameField, false, envs)
	_ = a.setPassword("set/s/beta", "other", false)
	a.switchIdentity(a.lib.ParamSets[0], paramset.UsernameField, true, envs)
	if a.paramSets.saveErr != msgPasswordsDiffer() || a.lib.ParamSets[0].Connect.Username != "" {
		t.Errorf("密码不一样不该合并; err=%q set=%+v", a.paramSets.saveErr, a.lib.ParamSets[0])
	}
}

// staticCreds resolves aliases from a map: the old credential store.
type staticCreds map[string]creds.Credential

func (s staticCreds) Resolve(a string) (creds.Credential, error) {
	c, ok := s[a]
	if !ok {
		return creds.Credential{}, &creds.NotFoundError{Alias: a}
	}
	return c, nil
}

// 旧的凭据别名一键迁移：解析出用户名和密码，写进对应的层，删掉别名。
func TestMigrateLegacyCredential(t *testing.T) {
	a := envApp(t, paramset.Set{ID: "s", Params: map[string]string{"account": "dev"}})
	kc := withKeychain(a)
	a.api.creds = staticCreds{"dev": {Username: "u", Password: "p"}}
	cfg := a.lib.Cfg.Clone()
	cfg.Environments[0].Connect.CredentialRef = "{{params.account}}"
	if err := a.saveEnvs(cfg); err != nil {
		t.Fatal(err)
	}
	_ = kc
	a.requestDrawer("alpha")
	tt := ui.NewTester(a.view, 1300, 900)
	if !tt.HasText(msgEnvCred()) {
		t.Fatalf("有旧别名时应显示它; texts %q", tt.Texts())
	}
	if err := tt.Click(msgMigrateCred()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.envEdit.err != "" {
		t.Fatalf("迁移失败: %s", a.envEdit.err)
	}
	e := loadEnvs(t, a)[0]
	if e.Connect.CredentialRef != "" || e.Connect.Username != "u" {
		t.Fatalf("应换成用户名 u、删掉别名，得到 %+v", e.Connect)
	}
	if got := storedPassword(t, a, "env/alpha"); got != "p" {
		t.Errorf("密码应存在 env/alpha，得到 %q", got)
	}
	if tt.HasText(msgEnvCred()) {
		t.Error("迁移后不该再显示凭据别名")
	}
}

// 环境给的用户名，密码那一格只读；悬停说去哪里改——「环境」页已经没有了，
// 改密码在环境抽屉里。
func TestPasswordHintPointsAtDrawer(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	withKeychain(a)
	for i := range a.lib.Cfg.Environments {
		a.lib.Cfg.Environments[i].Connect.Username = "ops-" + a.lib.Cfg.Environments[i].ID
		a.lib.Cfg.Environments[i].Connect.CredentialRef = ""
	}
	tt := ui.NewTester(a.view, 1400, 800)
	r, ok := tt.Find("•••• 已设置")
	if !ok {
		r, ok = tt.Find(msgPasswordUnsetCell())
	}
	if !ok {
		t.Fatalf("找不到密码格; texts %q", tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(2 * time.Second)
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.Contains(s, "「环境」页") {
			t.Errorf("提示还指向已删的「环境」页: %q", s)
		}
	}
	if !tt.HasText(msgPasswordInDrawer()) {
		t.Errorf("悬停应说密码在抽屉里设置; texts %q", tt.Texts())
	}
}
