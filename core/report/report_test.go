package report

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func passStep(name string) engine.StepRun {
	return engine.StepRun{
		Name:    name,
		Status:  engine.Pass,
		Elapsed: 50 * time.Millisecond,
		Assertions: []assert.Result{
			{Passed: true, Message: "ttl 等于 300"},
		},
	}
}

func failStep(name string, msg string) engine.StepRun {
	return engine.StepRun{
		Name:    name,
		Status:  engine.Fail,
		Elapsed: 60 * time.Millisecond,
		Assertions: []assert.Result{
			{Passed: false, Expected: "300", Actual: "600", Message: msg},
		},
	}
}

func skippedStep(name string) engine.StepRun {
	return engine.StepRun{
		Name:   name,
		Status: engine.Skipped,
	}
}

func passCase(targetID, caseID string, steps ...engine.StepRun) engine.CaseRun {
	return engine.CaseRun{
		EnvID:  targetID,
		CaseID: caseID,
		Connection: engine.ConnResult{
			EnvID:      targetID,
			Connected:  true,
			Subscribed: true,
			Status:     engine.Pass,
		},
		Steps:   steps,
		Status:  engine.Pass,
		Elapsed: 100 * time.Millisecond,
	}
}

func failCase(targetID, caseID string, steps ...engine.StepRun) engine.CaseRun {
	return engine.CaseRun{
		EnvID:  targetID,
		CaseID: caseID,
		Connection: engine.ConnResult{
			EnvID:      targetID,
			Connected:  true,
			Subscribed: true,
			Status:     engine.Pass,
		},
		Steps:   steps,
		Status:  engine.Fail,
		Elapsed: 100 * time.Millisecond,
	}
}

func connFailCase(targetID, caseID, errMsg string) engine.CaseRun {
	return engine.CaseRun{
		EnvID:  targetID,
		CaseID: caseID,
		Connection: engine.ConnResult{
			EnvID:     targetID,
			Connected: false,
			Status:    engine.Error,
			Error:     errMsg,
		},
		Steps:   nil,
		Status:  engine.Error,
		Elapsed: 100 * time.Millisecond,
	}
}

func blockedCase(targetID, caseID string) engine.CaseRun {
	return engine.CaseRun{
		EnvID:  targetID,
		CaseID: caseID,
		Status: engine.Blocked,
		Note:   "环境受保护，需要 --unlock 参数",
	}
}

func makeReport(cases ...engine.CaseRun) engine.RunReport {
	return engine.RunReport{
		StartedAt: time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC),
		Elapsed:   5 * time.Second,
		Cases:     cases,
		Summary:   engine.Summary{Total: len(cases)},
	}
}

// ---------------------------------------------------------------------------
// TestAttributeFindsLoneFailure
// 3 环境同一步：2 通过、1 失败 → 一条 Divergence，
// FailedTargets 只含那一个，Summary 同时提到失败环境与"其他环境正常"
// ---------------------------------------------------------------------------

func TestAttributeFindsLoneFailure(t *testing.T) {
	rep := makeReport(
		passCase("cn-prod", "case-ttl", passStep("check-ttl")),
		passCase("us-prod", "case-ttl", passStep("check-ttl")),
		failCase("eu-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
	)

	divs := Attribute(rep)

	if len(divs) != 1 {
		t.Fatalf("期望 1 条 Divergence，得到 %d", len(divs))
	}
	d := divs[0]

	if d.CaseID != "case-ttl" {
		t.Errorf("CaseID = %q, want %q", d.CaseID, "case-ttl")
	}
	if d.StepName != "check-ttl" {
		t.Errorf("StepName = %q, want %q", d.StepName, "check-ttl")
	}
	if len(d.FailedTargets) != 1 || d.FailedTargets[0] != "eu-prod" {
		t.Errorf("FailedTargets = %v, want [eu-prod]", d.FailedTargets)
	}
	if len(d.PassedTargets) != 2 {
		t.Errorf("PassedTargets = %v, want 2 entries", d.PassedTargets)
	}

	// Summary 必须同时提到失败环境和其他环境正常
	if d.Summary == "" {
		t.Fatal("Summary 不能为空")
	}
	t.Logf("Summary: %s", d.Summary)

	// 检查 Summary 包含失败环境
	if !containsAll(d.Summary, "eu-prod") {
		t.Errorf("Summary 应提及失败环境 eu-prod: %s", d.Summary)
	}
}

// ---------------------------------------------------------------------------
// TestAttributeSkipsUniformFailure
// 全部环境同一步都失败 → 不算差异，返回空
// ---------------------------------------------------------------------------

func TestAttributeSkipsUniformFailure(t *testing.T) {
	rep := makeReport(
		failCase("cn-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
		failCase("us-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
		failCase("eu-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
	)

	divs := Attribute(rep)

	if len(divs) != 0 {
		t.Fatalf("全军覆没不应产出 Divergence，得到 %d 条: %+v", len(divs), divs)
	}
}

// ---------------------------------------------------------------------------
// TestAttributeBlockedNotParticipating
// Blocked 环境不参与归因
// ---------------------------------------------------------------------------

func TestAttributeBlockedNotParticipating(t *testing.T) {
	rep := makeReport(
		passCase("cn-prod", "case-ttl", passStep("check-ttl")),
		blockedCase("us-prod", "case-ttl"),
		failCase("eu-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
	)

	divs := Attribute(rep)

	if len(divs) != 1 {
		t.Fatalf("期望 1 条 Divergence，得到 %d", len(divs))
	}
	d := divs[0]

	// us-prod (blocked) 不应出现在任何列表中
	for _, tgt := range d.FailedTargets {
		if tgt == "us-prod" {
			t.Error("Blocked 环境 us-prod 不应出现在 FailedTargets")
		}
	}
	for _, tgt := range d.PassedTargets {
		if tgt == "us-prod" {
			t.Error("Blocked 环境 us-prod 不应出现在 PassedTargets")
		}
	}
}

// ---------------------------------------------------------------------------
// TestAttributeSkippedStepNotParticipating
// Skipped 步骤不参与该步骤的归因
// ---------------------------------------------------------------------------

func TestAttributeSkippedStepNotParticipating(t *testing.T) {
	// cn-prod: step1 pass, step2 pass
	// eu-prod: step1 fail, step2 skipped (因 step1 失败)
	rep := makeReport(
		passCase("cn-prod", "case-x",
			passStep("step1"),
			passStep("step2"),
		),
		failCase("eu-prod", "case-x",
			failStep("step1", "断言失败"),
			skippedStep("step2"),
		),
	)

	divs := Attribute(rep)

	// step1 应该有 divergence（cn pass, eu fail）
	// step2 不应有 divergence（eu 的 step2 是 skipped，不参与）
	for _, d := range divs {
		if d.StepName == "step2" {
			t.Errorf("Skipped 步骤 step2 不应产出 Divergence")
		}
	}

	found := false
	for _, d := range divs {
		if d.StepName == "step1" {
			found = true
		}
	}
	if !found {
		t.Error("step1 应有 Divergence")
	}
}

// ---------------------------------------------------------------------------
// TestAttributeConnectionFailure
// 连接层失败参与归因：只有部分环境连不上 → 产出 Divergence
// ---------------------------------------------------------------------------

func TestAttributeConnectionFailure(t *testing.T) {
	rep := makeReport(
		passCase("cn-prod", "case-ttl", passStep("check-ttl")),
		passCase("us-prod", "case-ttl", passStep("check-ttl")),
		connFailCase("eu-prod", "case-ttl", "TLS 握手超时"),
	)

	divs := Attribute(rep)

	// 应有连接层的 divergence
	var connDiv *Divergence
	for i := range divs {
		if divs[i].StepName == "" {
			connDiv = &divs[i]
			break
		}
	}
	if connDiv == nil {
		t.Fatal("连接层失败应产出 Divergence（StepName 为空）")
	}
	if len(connDiv.FailedTargets) != 1 || connDiv.FailedTargets[0] != "eu-prod" {
		t.Errorf("FailedTargets = %v, want [eu-prod]", connDiv.FailedTargets)
	}
	t.Logf("连接层 Summary: %s", connDiv.Summary)
}

// ---------------------------------------------------------------------------
// TestAttributeConnectionUniformFailure
// 所有环境连接都失败 → 不算差异
// ---------------------------------------------------------------------------

func TestAttributeConnectionUniformFailure(t *testing.T) {
	rep := makeReport(
		connFailCase("cn-prod", "case-ttl", "TLS 握手超时"),
		connFailCase("us-prod", "case-ttl", "TLS 握手超时"),
		connFailCase("eu-prod", "case-ttl", "TLS 握手超时"),
	)

	divs := Attribute(rep)

	if len(divs) != 0 {
		t.Fatalf("全部连接失败不应产出 Divergence，得到 %d 条", len(divs))
	}
}

// ---------------------------------------------------------------------------
// TestWriteJSONIsStable
// 字段齐全、环境顺序稳定、可被 json.Unmarshal 读回
// ---------------------------------------------------------------------------

func TestWriteJSONIsStable(t *testing.T) {
	rep := makeReport(
		passCase("cn-prod", "case-ttl", passStep("check-ttl")),
		failCase("eu-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
		passCase("us-prod", "case-ttl", passStep("check-ttl")),
	)
	divs := Attribute(rep)

	// 写两次，验证输出稳定
	var buf1, buf2 bytes.Buffer
	if err := WriteJSON(&buf1, rep, divs); err != nil {
		t.Fatalf("WriteJSON 第一次失败: %v", err)
	}
	if err := WriteJSON(&buf2, rep, divs); err != nil {
		t.Fatalf("WriteJSON 第二次失败: %v", err)
	}

	if buf1.String() != buf2.String() {
		t.Error("两次 WriteJSON 输出不一致")
	}

	// 可以 Unmarshal 回来
	var parsed map[string]any
	if err := json.Unmarshal(buf1.Bytes(), &parsed); err != nil {
		t.Fatalf("JSON 无法解析: %v", err)
	}

	// 检查顶层字段存在
	for _, key := range []string{"started_at", "elapsed_ms", "cases", "summary", "divergences"} {
		if _, ok := parsed[key]; !ok {
			t.Errorf("JSON 缺少字段 %q", key)
		}
	}

	// 验证环境顺序稳定：cases 中的 env_id 顺序与输入一致
	casesRaw, ok := parsed["cases"].([]any)
	if !ok {
		t.Fatal("cases 不是数组")
	}
	expectedOrder := []string{"cn-prod", "eu-prod", "us-prod"}
	for i, c := range casesRaw {
		m := c.(map[string]any)
		tid := m["env_id"].(string)
		if tid != expectedOrder[i] {
			t.Errorf("cases[%d].env_id = %q, want %q", i, tid, expectedOrder[i])
		}
	}

	t.Logf("JSON output:\n%s", buf1.String())
}

// ---------------------------------------------------------------------------
// TestSummarySingleFailureHasConclusion
// 单个失败环境：结论子句（→ 仅 X 不一致）存在
// ---------------------------------------------------------------------------

func TestSummarySingleFailureHasConclusion(t *testing.T) {
	rep := makeReport(
		passCase("cn-prod", "case-ttl", passStep("check-ttl")),
		passCase("us-prod", "case-ttl", passStep("check-ttl")),
		failCase("eu-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
	)

	divs := Attribute(rep)
	if len(divs) == 0 {
		t.Fatal("期望至少 1 条 Divergence")
	}

	// 找到 step-level divergence
	var d *Divergence
	for i := range divs {
		if divs[i].StepName == "check-ttl" {
			d = &divs[i]
			break
		}
	}
	if d == nil {
		t.Fatal("未找到 check-ttl 的 Divergence")
	}

	t.Logf("单环境 Summary: %s", d.Summary)

	if !strings.Contains(d.Summary, "→ 仅 eu-prod 不一致") {
		t.Errorf("单失败环境的 Summary 应包含结论子句，实际: %s", d.Summary)
	}
}

// ---------------------------------------------------------------------------
// TestSummaryMultipleFailuresNoConclusion
// 多个失败环境：不应有结论子句
// ---------------------------------------------------------------------------

func TestSummaryMultipleFailuresNoConclusion(t *testing.T) {
	rep := makeReport(
		passCase("cn-prod", "case-ttl", passStep("check-ttl")),
		failCase("eu-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
		failCase("jp-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
		failCase("kr-prod", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")),
	)

	divs := Attribute(rep)
	if len(divs) == 0 {
		t.Fatal("期望至少 1 条 Divergence")
	}

	var d *Divergence
	for i := range divs {
		if divs[i].StepName == "check-ttl" {
			d = &divs[i]
			break
		}
	}
	if d == nil {
		t.Fatal("未找到 check-ttl 的 Divergence")
	}

	t.Logf("多环境 Summary: %s", d.Summary)

	if strings.Contains(d.Summary, "→") {
		t.Errorf("多失败环境的 Summary 不应包含结论子句，实际: %s", d.Summary)
	}

	// 仍应包含失败和正常环境信息
	if !strings.Contains(d.Summary, "cn-prod") {
		t.Errorf("Summary 应包含正常环境 cn-prod: %s", d.Summary)
	}
	if !strings.Contains(d.Summary, "eu-prod") {
		t.Errorf("Summary 应包含失败环境 eu-prod: %s", d.Summary)
	}
}

// ---------------------------------------------------------------------------
// containsAll checks that s contains all substrings.
// ---------------------------------------------------------------------------

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// C3 第二部分: 环境的名字必须走到输出里
// ---------------------------------------------------------------------------

func namedCase(cr engine.CaseRun, name string) engine.CaseRun {
	cr.EnvName = name
	return cr
}

// 归因结论里应当出现「欧洲线上」这样的名字，而不是 tgt-b 这种不透明 ID。
func TestDivergenceSummaryNamesTheEnvironments(t *testing.T) {
	rep := makeReport(
		namedCase(passCase("tgt-a", "case-ttl", passStep("check-ttl")), "中国线上"),
		namedCase(failCase("tgt-b", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")), "欧洲线上"),
	)

	divs := Attribute(rep)
	if len(divs) != 1 {
		t.Fatalf("期望 1 条差异，得到 %d 条", len(divs))
	}
	d := divs[0]
	if !strings.Contains(d.Summary, "欧洲线上") || !strings.Contains(d.Summary, "中国线上") {
		t.Errorf("结论里应写两个环境的名字: %q", d.Summary)
	}
	if strings.Contains(d.Summary, "tgt-") {
		t.Errorf("结论里不该出现内部 id: %q", d.Summary)
	}
	// ID 仍然是稳定的机器键。
	if len(d.FailedTargets) != 1 || d.FailedTargets[0] != "tgt-b" {
		t.Errorf("FailedTargets = %v，期望 [tgt-b]", d.FailedTargets)
	}
}

// JSON 报告里每条用例结果都应带上该环境的名字和 labels：名字给人看，
// labels（区域、阶段）给分组。
func TestWriteJSONCarriesNameAndLabels(t *testing.T) {
	cr := namedCase(passCase("tgt-a", "case-ttl", passStep("check-ttl")), "中国线上")
	cr.EnvLabels = map[string]string{"region": "中国", "env": "线上"}
	rep := makeReport(cr)

	var buf bytes.Buffer
	if err := WriteJSON(&buf, rep, Attribute(rep)); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var got struct {
		Cases []struct {
			EnvID   string            `json:"env_id"`
			EnvName string            `json:"env_name"`
			Labels  map[string]string `json:"labels"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("解析 JSON 失败: %v", err)
	}
	if len(got.Cases) != 1 {
		t.Fatalf("期望 1 条用例结果，得到 %d", len(got.Cases))
	}
	c := got.Cases[0]
	if c.EnvID != "tgt-a" || c.EnvName != "中国线上" || c.Labels["region"] != "中国" || c.Labels["env"] != "线上" {
		t.Errorf("JSON 报告应带上 id、名字和 labels: %s", buf.String())
	}
}

// ---------------------------------------------------------------------------
// I4: 失败时必须能看到响应原文。验证器会跳过解不开的消息，Body 为空的那一刻
// 恰恰是最需要原始字节的时候，而报告以前只带 topic / body / properties。
// ---------------------------------------------------------------------------

func TestWriteJSONCarriesRawPayload(t *testing.T) {
	cr := failCase("tgt-a", "case-1", failStep("s1", "ttl 期望 300，实际 600"))
	cr.Steps[0].Received = &message.Message{
		Topic: "data/SN1/status",
		Raw:   []byte(`{"ttl":600}`), // 合法 UTF-8 → 文本形式
	}
	cr.Steps[0].Sent = &message.Message{
		Topic: "cmd/SN1/report",
		Raw:   []byte{0x00, 0xff, 0xfe}, // 非 UTF-8 → base64
	}

	var buf bytes.Buffer
	if err := WriteJSON(&buf, makeReport(cr), nil); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var got struct {
		Cases []struct {
			Steps []struct {
				Sent struct {
					Raw         string `json:"raw"`
					RawEncoding string `json:"raw_encoding"`
				} `json:"sent"`
				Received struct {
					Raw         string `json:"raw"`
					RawEncoding string `json:"raw_encoding"`
				} `json:"received"`
			} `json:"steps"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("解析 JSON 失败: %v", err)
	}
	step := got.Cases[0].Steps[0]
	if step.Received.RawEncoding != "text" || step.Received.Raw != `{"ttl":600}` {
		t.Errorf("收到的消息原文丢了: %+v", step.Received)
	}
	if step.Sent.RawEncoding != "base64" || step.Sent.Raw != base64.StdEncoding.EncodeToString([]byte{0x00, 0xff, 0xfe}) {
		t.Errorf("二进制原文应当是 base64 并标明编码: %+v", step.Sent)
	}
}
