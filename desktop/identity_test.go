package main

import (
	"testing"

	"github.com/morn/buoy/core/creds"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/paramset"
)

// fakeKeychain is a keychain kept in memory: the login keychain API reads
// old passwords from during the one-time conversion.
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

// withAllClient adds to a's library a client 全通 allowed on every
// environment's endpoint, alpha, beta and the protected gamma.
func withAllClient(a *app) {
	a.lib.Cfg.Clients = append(a.lib.Cfg.Clients, config.Client{ID: "cl-all", Name: "全通", Protocol: "5",
		Endpoints: []string{"ep-alpha", "ep-beta", "ep-gamma"}})
}

// 客户端一行每个参数集都有，没有用例引用参数时也在；参数集没给时淡显环境
// 的默认客户端，环境也没给就写「匿名」。
func TestClientRowAlwaysShown(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	a.lib.Cfg.Environments[1].Client = "" // beta 匿名
	a.lib.ParamSets[0].ClientsByEnv = nil
	// 按环境点名一格，让每一列各画各的。
	a.lib.ParamSets[0] = a.lib.ParamSets[0].WithClient("alpha", "cl-v5")
	tt := ui.NewTester(a.view, 1400, 800)
	for _, s := range []string{msgClientRowLabel(), "cl-v5", msgAnonymousCell(), "cl-gamma", msgFromEnv()} {
		if !tt.HasText(s) {
			t.Errorf("缺少 %q; texts %q", s, tt.Texts())
		}
	}
}

// 「所有环境」那一格选一个客户端：存进参数集；受保护的 gamma 不吃这一层，
// 横跨的一格要说出来。
func TestSharedClientPickedAndProtectedSkips(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	withAllClient(a)
	tt := ui.NewTester(a.view, 1400, 800)
	if err := tt.Click(msgPickClient("")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("全通"); err != nil {
		t.Fatalf("下拉里应有允许连所有不受保护环境的客户端: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if got := loadSets(t, a)[0].Client; got != "cl-all" {
		t.Fatalf("应存成所有环境的 cl-all，得到 %q", got)
	}
	gamma, _ := a.lib.Cfg.Environment("gamma")
	if !tt.HasText(msgProtectedSkipsShared([]string{envHeaderLabel(a.lib.Cfg, gamma)})) {
		t.Errorf("应标出受保护环境不用这一格; texts %q", tt.Texts())
	}
	if p := paramset.Identify(a.lib.Cfg, gamma, a.lib.ParamSets[0]); p.ClientID != "cl-gamma" {
		t.Errorf("gamma 应仍用自己的默认客户端，得到 %+v", p)
	}
}

// 下拉只列允许这一列接入点的客户端。
func TestClientChoicesFollowAllowList(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s"})
	alpha, _ := a.lib.Cfg.Environment("alpha")
	beta, _ := a.lib.Cfg.Environment("beta")
	var ids []string
	for _, cl := range clientsFor(a.lib.Cfg, []config.Environment{alpha, beta}) {
		ids = append(ids, cl.ID)
	}
	if len(ids) != 0 {
		t.Errorf("cl-v5 只许 ep-alpha、cl-v311 只许 ep-beta：没有能同时连两列的，得到 %v", ids)
	}
	ids = nil
	for _, cl := range clientsFor(a.lib.Cfg, []config.Environment{alpha}) {
		ids = append(ids, cl.ID)
	}
	if len(ids) != 1 || ids[0] != "cl-v5" {
		t.Errorf("alpha 一列只该列 cl-v5，得到 %v", ids)
	}
}

// 「按环境分开」把所有环境的客户端抄到每个不受保护的环境；「合并」反过来，
// 各环境点名的客户端一样才合。
func TestSwitchClientSplitsAndMerges(t *testing.T) {
	a := paramSetApp(t, paramset.Set{ID: "s", Client: "cl-all"})
	withAllClient(a)
	envs := a.tableEnvs()
	a.switchClient(a.lib.ParamSets[0], false, envs)
	got := a.lib.ParamSets[0]
	if got.Client != "" || got.ClientsByEnv["alpha"] != "cl-all" || got.ClientsByEnv["beta"] != "cl-all" {
		t.Fatalf("分开后应是按环境的 cl-all, got %+v", got)
	}
	if _, ok := got.ClientsByEnv["gamma"]; ok {
		t.Error("受保护的 gamma 不该被抄进去")
	}

	a.switchClient(a.lib.ParamSets[0], true, envs)
	got = a.lib.ParamSets[0]
	if got.Client != "cl-all" || got.ClientsByEnv != nil {
		t.Fatalf("合并后应回到所有环境的 cl-all, got %+v", got)
	}

	// 各环境不一样：不合，说明原因。
	a.switchClient(a.lib.ParamSets[0], false, envs)
	a.saveSet(a.lib.ParamSets[0].WithClient("beta", "cl-v311"))
	a.switchClient(a.lib.ParamSets[0], true, envs)
	if a.paramSets.saveErr != msgClientsDiffer() || a.lib.ParamSets[0].Client != "" {
		t.Errorf("客户端不一样不该合并; err=%q set=%+v", a.paramSets.saveErr, a.lib.ParamSets[0])
	}
}
