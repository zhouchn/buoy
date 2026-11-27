package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadEnvironments(t *testing.T) {
	c, err := Load("testdata/environments.yaml")
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}
	if len(c.Environments) != 2 {
		t.Fatalf("expected 2 environments, got %d", len(c.Environments))
	}
	if c.DefaultTimeoutMS != 5000 {
		t.Errorf("expected DefaultTimeoutMS 5000, got %d", c.DefaultTimeoutMS)
	}
	if c.ClientIDPrefix != "buoy-test" {
		t.Errorf("expected ClientIDPrefix %q, got %q", "buoy-test", c.ClientIDPrefix)
	}

	a := c.Environments[0]
	if a.ID != "tgt-a" {
		t.Errorf("first env ID = %q, want tgt-a", a.ID)
	}
	if a.Labels["region"] == "" || a.Labels["env"] == "" {
		t.Error("tgt-a: region/env labels must not be empty")
	}
	want := ConnectParams{
		Host: "broker-a.example.com", Port: 1883, Protocol: "5",
		ClientID: "{{params.sn}}-buoy", CredentialRef: "{{params.account}}",
	}
	if a.Connect != want {
		t.Errorf("tgt-a.Connect = %+v, want %+v", a.Connect, want)
	}
	if a.Params["topicPrefix"] != "cn" || a.Params["expected_ttl"] != "300" {
		t.Errorf("tgt-a.Params = %v", a.Params)
	}
	if a.Protected || a.TimeoutMS != nil {
		t.Errorf("tgt-a: protected=%v timeout=%v", a.Protected, a.TimeoutMS)
	}

	b := c.Environments[1]
	if b.ID != "tgt-b" || !b.Protected {
		t.Errorf("tgt-b: id=%q protected=%v", b.ID, b.Protected)
	}
	if b.TimeoutMS == nil || *b.TimeoutMS != 9000 {
		t.Errorf("tgt-b: expected TimeoutMS=9000, got %v", b.TimeoutMS)
	}
	if b.Connect.CredentialRef != "cred-b" || !b.Connect.Secure() || b.Connect.Port != 8883 {
		t.Errorf("tgt-b.Connect = %+v", b.Connect)
	}
}

func TestLoadLegacyTargetsFile(t *testing.T) {
	_, err := LoadDir("testdata/legacy")
	if !errors.Is(err, ErrLegacyTargetsFile) {
		t.Fatalf("err = %v, want ErrLegacyTargetsFile", err)
	}
	for _, s := range []string{"targets.yaml", "environments.yaml"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("错误信息应当提到 %s: %s", s, err)
		}
	}
}

func TestLoadDirMissingIsEmpty(t *testing.T) {
	cfg, err := LoadDir(t.TempDir())
	if err != nil {
		t.Fatalf("LoadDir(empty) err = %v", err)
	}
	if len(cfg.Environments) != 0 {
		t.Errorf("expected no environments, got %d", len(cfg.Environments))
	}
}

func TestLoadDirReadsEnvironmentsFile(t *testing.T) {
	cfg, err := LoadDir("testdata")
	if err != nil {
		t.Fatalf("LoadDir err = %v", err)
	}
	if len(cfg.Environments) != 2 {
		t.Errorf("expected 2 environments, got %d", len(cfg.Environments))
	}
}

func TestTimeoutOverride(t *testing.T) {
	c, err := Load("testdata/environments.yaml")
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}

	a, _ := c.Environment("tgt-a")
	def := 5 * time.Second
	if got := a.Timeout(def); got != def {
		t.Errorf("tgt-a.Timeout(%v) = %v, want %v", def, got, def)
	}

	b, _ := c.Environment("tgt-b")
	want := 9 * time.Second
	if got := b.Timeout(def); got != want {
		t.Errorf("tgt-b.Timeout(%v) = %v, want %v", def, got, want)
	}
}

func TestUnknownTargetID(t *testing.T) {
	c, err := Load("testdata/environments.yaml")
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}

	_, ok := c.Environment("nope")
	if ok {
		t.Error("expected ok=false for unknown target ID")
	}
}

func TestRejectsInvalidProtocol(t *testing.T) {
	_, err := Load("testdata/invalid_protocol.yaml")
	if err == nil {
		t.Fatal("expected error for invalid protocol, got nil")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "protocol") {
		t.Errorf("error should mention 'protocol', got: %s", errMsg)
	}
	if !strings.Contains(errMsg, "tgt-bad") {
		t.Errorf("error should mention target ID 'tgt-bad', got: %s", errMsg)
	}
}

// ---------------------------------------------------------------------------
// Minor: 环境 ID 的校验
// 空 ID 会一路流进 CaseRun.TargetID、报告排序键和归因结论，读出来是
// 「"" 失败，同一时刻 … 正常」；重复 ID 则让 --target dup 只跑第一个、
// --all 跑两个，报告还把两个不同的环境排到同一个键下。
// ---------------------------------------------------------------------------

func TestRejectsEmptyTargetID(t *testing.T) {
	_, err := Load("testdata/empty_id.yaml")
	if err == nil {
		t.Fatal("空的环境 ID 应当被拒绝")
	}
	if !strings.Contains(err.Error(), "id") && !strings.Contains(err.Error(), "ID") {
		t.Errorf("错误信息应当点名 id 字段: %s", err)
	}
}

func TestRejectsDuplicateTargetID(t *testing.T) {
	_, err := Load("testdata/duplicate_id.yaml")
	if err == nil {
		t.Fatal("重复的环境 ID 应当被拒绝")
	}
	if !strings.Contains(err.Error(), "dup") {
		t.Errorf("错误信息应当点名重复的那个 ID: %s", err)
	}
}

// 用户看到的错误必须是中文（Global Constraints: 面向非研发）。
func TestConfigErrorsAreChinese(t *testing.T) {
	_, err := Load("testdata/invalid_protocol.yaml")
	if err == nil {
		t.Fatal("期望报错")
	}
	if !containsHan(err.Error()) {
		t.Errorf("配置错误应当是中文: %s", err)
	}
}

func containsHan(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

func TestLegacyTargetsMessageNamesOldSyntax(t *testing.T) {
	_, err := LoadDir("testdata/legacy")
	msg := err.Error()
	for _, s := range []string{"{{inputs.x}}", "{{env.x}}", "{{params.x}}", "testdata/legacy"} {
		if !strings.Contains(msg, s) {
			t.Errorf("错误信息应包含 %q: %s", s, msg)
		}
	}
	if strings.Count(msg, "已改名为") != 1 {
		t.Errorf("「已改名为」重复了: %s", msg)
	}
	if !filepath.IsAbs(strings.SplitN(msg, " ", 2)[0]) {
		t.Errorf("目录应当是绝对路径: %s", msg)
	}
}

// 界面上只认名字：两个环境同名，列头、报告、--env 都分不开它们。
func TestRejectsDuplicateEnvName(t *testing.T) {
	_, err := Load("testdata/duplicate_name.yaml")
	if err == nil {
		t.Fatal("同名的两个环境应当被拒绝")
	}
	if !strings.Contains(err.Error(), "美西预发") {
		t.Errorf("错误信息应当点名重复的名字: %s", err)
	}
}

// 没起名字的旧环境显示 id，不用迁移。
func TestDisplayNameFallsBackToID(t *testing.T) {
	if got := (Environment{ID: "pre"}).DisplayName(); got != "pre" {
		t.Errorf("没名字时应显示 id，得到 %q", got)
	}
	if got := (Environment{ID: "e1a2b3", Name: "美西预发"}).DisplayName(); got != "美西预发" {
		t.Errorf("有名字时应显示名字，得到 %q", got)
	}
}

// 用户（CLI 的 --env、--unlock）用 id 或名字都能找到环境；id 优先。
func TestLookupByIDOrName(t *testing.T) {
	cfg := &Config{Environments: []Environment{
		{ID: "e1a2b3", Name: "美西预发"},
		{ID: "pre"},
	}}
	for ref, want := range map[string]string{"e1a2b3": "e1a2b3", "美西预发": "e1a2b3", "pre": "pre"} {
		e, ok := cfg.Lookup(ref)
		if !ok || e.ID != want {
			t.Errorf("Lookup(%q) = %q %v，应为 %q", ref, e.ID, ok, want)
		}
	}
	if _, ok := cfg.Lookup("没有这个"); ok {
		t.Error("找不到的应返回 false")
	}
}

// 新环境的 id 是随机短串，不与已有的撞。
func TestNewEnvID(t *testing.T) {
	taken := map[string]bool{}
	for range 200 {
		id := NewEnvID(func(id string) bool { return taken[id] })
		if len(id) != 6 || taken[id] {
			t.Fatalf("应得到不重复的 6 位 id，得到 %q", id)
		}
		taken[id] = true
	}
}

// 没写 defaultTimeoutMs 的配置（桌面端新建的工作区就是这样）也要有一个能用
// 的等待时长：零值会让每个等待步骤还没等就超时。
func TestDefaultTimeoutFallsBack(t *testing.T) {
	if got := (&Config{}).DefaultTimeout(); got != DefaultStepTimeoutMS*time.Millisecond {
		t.Errorf("没写时应兜底为 %dms，得到 %v", DefaultStepTimeoutMS, got)
	}
	if got := (&Config{DefaultTimeoutMS: 800}).DefaultTimeout(); got != 800*time.Millisecond {
		t.Errorf("写了就用写的，得到 %v", got)
	}
}
