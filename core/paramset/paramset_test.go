package paramset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/suite"
)

func TestForMergesEnvOverShared(t *testing.T) {
	s := Set{Params: map[string]string{"fw": "2.1", "sn": "X"},
		Environments: map[string]map[string]string{"us": {"sn": "SN123"}}}
	if got := s.For("us"); got["fw"] != "2.1" || got["sn"] != "SN123" || len(got) != 2 {
		t.Errorf("For(us) = %v", got)
	}
	if got := s.For("eu"); got["fw"] != "2.1" || got["sn"] != "X" || len(got) != 2 {
		t.Errorf("For(eu) = %v", got)
	}
	if s.Params["sn"] != "X" {
		t.Error("For 改写了 Params")
	}
}

func TestAppliesEmptyMeansAll(t *testing.T) {
	if !(Set{}).Applies("anything") {
		t.Error("没写 environments 的参数集应当适用全部环境")
	}
}

func TestAppliesListed(t *testing.T) {
	s := Set{Environments: map[string]map[string]string{"us": {}}}
	if !s.Applies("us") || s.Applies("eu") {
		t.Errorf("Applies(us)=%v Applies(eu)=%v", s.Applies("us"), s.Applies("eu"))
	}
}

func TestLoadEnvironmentsLayer(t *testing.T) {
	dir := t.TempDir()
	writeSets(t, dir, `param_sets:
  - id: fw21
    name: 固件 2.1
    params: {fw: "2.1"}
    environments:
      us-staging: {sn: SN123, account: dev-us-01}
`)
	sets, warnings, err := Load(dir)
	if err != nil || len(warnings) != 0 || len(sets) != 1 {
		t.Fatalf("sets=%v warnings=%v err=%v", sets, warnings, err)
	}
	if got := sets[0].For("us-staging"); got["sn"] != "SN123" || got["fw"] != "2.1" {
		t.Errorf("For = %v", got)
	}
}

func TestLoadDuplicateIDWarns(t *testing.T) {
	dir := t.TempDir()
	writeSets(t, dir, "param_sets:\n  - id: a\n  - id: a\n  - name: 无 id\n")
	sets, warnings, _ := Load(dir)
	if len(sets) != 1 {
		t.Errorf("want 1 set, got %d", len(sets))
	}
	if len(warnings) != 2 {
		t.Errorf("want 2 warnings (重复、缺 id), got %v", warnings)
	}
}

func TestCheckUnknownKey(t *testing.T) {
	cases := []suite.Case{{ID: "c1", Inputs: []suite.Input{{Name: "sn"}}}}
	sets := []Set{{ID: "s1", Params: map[string]string{"SN": "x"}}}
	w := CheckKeys(sets, nil, cases)
	if len(w) != 1 || !strings.Contains(w[0], "SN") || !strings.Contains(w[0], "s1") {
		t.Errorf("warnings = %v", w)
	}
}

func TestCheckKeyUsedOnlyByConnect(t *testing.T) {
	envs := []config.Environment{{ID: "us", Connect: config.ConnectParams{CredentialRef: "{{params.account}}"}}}
	sets := []Set{{ID: "s1", Environments: map[string]map[string]string{"us": {"account": "a"}}}}
	if w := CheckKeys(sets, envs, nil); len(w) != 0 {
		t.Errorf("warnings = %v", w)
	}
}

func TestCheckKeyUsedOnlyInCaseTemplate(t *testing.T) {
	cases := []suite.Case{{ID: "c1", Steps: []suite.Step{{Publish: suite.Publish{Topic: "{{params.topicPrefix}}/x"}}}}}
	sets := []Set{{ID: "s1", Params: map[string]string{"topicPrefix": "cn"}}}
	if w := CheckKeys(sets, nil, cases); len(w) != 0 {
		t.Errorf("warnings = %v", w)
	}
}

func TestCheckUnknownEnv(t *testing.T) {
	envs := []config.Environment{{ID: "us"}}
	sets := []Set{{ID: "s1", Environments: map[string]map[string]string{"us": {}, "nope": {}}}}
	w := Check(sets, envs)
	if len(w) != 1 || !strings.Contains(w[0], "nope") {
		t.Errorf("warnings = %v", w)
	}
}

func TestCheckNoApplicableEnv(t *testing.T) {
	envs := []config.Environment{{ID: "us"}}
	sets := []Set{{ID: "s1", Environments: map[string]map[string]string{"nope": {}}}}
	w := Check(sets, envs)
	found := false
	for _, s := range w {
		if strings.Contains(s, "s1") && strings.Contains(s, "什么都不会跑") {
			found = true
		}
	}
	if !found {
		t.Errorf("应当警告参数集一个环境也不适用: %v", w)
	}
}

func writeSets(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "paramsets.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMissingFileIsNotAnError(t *testing.T) {
	dir := t.TempDir()
	sets, warnings, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sets) != 0 {
		t.Errorf("want 0 sets, got %d", len(sets))
	}
	if len(warnings) != 0 {
		t.Errorf("want 0 warnings, got %v", warnings)
	}
}

// A malformed file is an error, not a warning: running with no sets in its
// place, or saving over it, would lose every set the user had.
func TestLoadBadYAMLIsAnError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "paramsets.yaml")
	if err := os.WriteFile(path, []byte(":\t:\nbad yaml {{{\n"), 0644); err != nil {
		t.Fatal(err)
	}
	sets, _, err := Load(dir)
	if err == nil {
		t.Fatal("want an error")
	}
	if len(sets) != 0 {
		t.Errorf("want 0 sets, got %d", len(sets))
	}
	if !contains(err.Error(), path) {
		t.Errorf("error should mention file path %s, got %v", path, err)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		findSubstring(s, substr))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// Needs 是「这个库会读哪些参数」的唯一答案：声明的 input、步骤模板里直接读的
// {{params.x}}、环境连接读的，三处都算。
func TestNeedsCoversInputsStepTemplatesAndConnect(t *testing.T) {
	cases := []suite.Case{
		{ID: "c1", Inputs: []suite.Input{{Name: "fw", Default: "2.0", Label: "固件"}, {Name: "sn", Required: true}},
			Steps: []suite.Step{{Publish: suite.Publish{Topic: "{{params.topicPrefix}}/{{params.sn}}"}}}},
		{ID: "c2", Steps: []suite.Step{{Publish: suite.Publish{Payload: "{{params.topicPrefix.x}}"}}}},
	}
	envs := []config.Environment{{ID: "us", Connect: config.ConnectParams{CredentialRef: "{{params.account}}"}}}
	n := Needs(envs, cases, Set{})

	if len(n) != 4 {
		t.Fatalf("want fw sn topicPrefix account, got %v", n)
	}
	if n["fw"].Default != "2.0" || n["fw"].About != "固件" || n["fw"].Required {
		t.Errorf("fw = %+v", n["fw"])
	}
	// sn 被 c1 声明过：c1 的步骤读它不算「没声明就读」。
	if !n["sn"].Required || len(n["sn"].Undeclared) != 0 {
		t.Errorf("sn = %+v", n["sn"])
	}
	if got := n["topicPrefix"].Undeclared; len(got) != 2 || got[0] != "c1" || got[1] != "c2" {
		t.Errorf("topicPrefix 应被 c1、c2 没声明就读, got %v", got)
	}
	if !n["account"].Connects["us"] {
		t.Errorf("account = %+v", n["account"])
	}
}

// 一个只有环境 params 给、没有用例或连接读的键，参数集再给它也没人用。
func TestCheckKeyGivenOnlyByEnvParamsIsUnused(t *testing.T) {
	envs := []config.Environment{{ID: "us", Params: map[string]string{"region": "n"}}}
	cases := []suite.Case{{ID: "c1"}}
	sets := []Set{{ID: "s1", Params: map[string]string{"region": "s"}}}
	if w := CheckKeys(sets, envs, cases); len(w) != 1 {
		t.Errorf("warnings = %v", w)
	}
}

func TestNeedsCoversWillTemplates(t *testing.T) {
	env := config.Environment{ID: "e1", Connect: config.ConnectParams{Host: "h", Port: 1, Protocol: "5",
		Will: &config.WillParams{Topic: "d/{{params.region}}", Payload: "{{params.sn}}"}}}
	n := Needs([]config.Environment{env}, nil, Set{ID: "s"})
	if !n["sn"].Connects["e1"] || !n["region"].Connects["e1"] {
		t.Errorf("遗嘱里引用的参数应算连接需要: %+v", n)
	}
}
