package plan

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "plans.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEmptyListsMeanAll(t *testing.T) {
	p := Plan{ID: "x"}
	if !p.IncludesCase("anything") || !p.IncludesEnv("anything") {
		t.Error("空列表应当表示全部")
	}
}

func TestListedIDsAreTheOnlyOnesIncluded(t *testing.T) {
	p := Plan{ID: "smoke", Cases: []string{"c1"}, Envs: []string{"eu"}}
	if !p.IncludesCase("c1") || p.IncludesCase("c2") {
		t.Errorf("cases 过滤不对")
	}
	if !p.IncludesEnv("eu") || p.IncludesEnv("us") {
		t.Errorf("targets 过滤不对")
	}
}

func TestAllHasEmptyID(t *testing.T) {
	// 「选中的计划」字段的零值必须选中「全部」。
	if All().ID != "" {
		t.Errorf("All().ID = %q, want empty", All().ID)
	}
}

func TestLoadMissingFile(t *testing.T) {
	plans, _, warnings, err := Load(t.TempDir())
	if err != nil || len(plans) != 0 || len(warnings) != 0 {
		t.Errorf("got %v, %v", plans, warnings)
	}
}

func TestLoadReadsPlans(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, `
plans:
  - id: smoke
    name: 冒烟
    cases: [c1]
    environments: [alpha]
  - id: full
    name: 全量
`)
	plans, _, warnings, err := Load(dir)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("err %v warnings %v", err, warnings)
	}
	if len(plans) != 2 || plans[0].ID != "smoke" || plans[1].ID != "full" {
		t.Fatalf("plans %+v", plans)
	}
	if plans[0].Label() != "冒烟" || len(plans[1].Cases) != 0 {
		t.Errorf("plans %+v", plans)
	}
}

func TestLoadBadYAMLIsAnError(t *testing.T) {
	dir := t.TempDir()
	path := write(t, dir, "plans: [ {{{\n")
	plans, _, warnings, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), path) || len(plans) != 0 || len(warnings) != 0 {
		t.Errorf("plans %v warnings %v err %v", plans, warnings, err)
	}
}

func TestLoadDropsMissingAndDuplicateIDs(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, `
plans:
  - name: 没有 id
  - id: a
  - id: a
    name: 第二个 a
`)
	plans, _, warnings, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].Name != "" {
		t.Errorf("plans %+v", plans)
	}
	if len(warnings) != 2 {
		t.Errorf("warnings %v", warnings)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	in := []Plan{{ID: "smoke", Name: "冒烟", Cases: []string{"c1"}, Envs: []string{"alpha"}}, {ID: "full", Name: "全量"}}
	written, err := Save(dir, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, source, warnings, err := Load(dir)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("err %v warnings %v", err, warnings)
	}
	if string(source) != string(written) {
		t.Errorf("Save 给的 source 和文件不一致")
	}
	if !reflect.DeepEqual(out, in) {
		t.Errorf("got %+v, want %+v", out, in)
	}
}

func TestNewIDSkipsTaken(t *testing.T) {
	if got := NewID([]Plan{{ID: "plan-2"}, {ID: "x"}}); got != "plan-3" {
		t.Errorf("NewID = %q, want plan-3", got)
	}
	if got := NewID(nil); got != "plan-1" {
		t.Errorf("NewID(nil) = %q, want plan-1", got)
	}
}
