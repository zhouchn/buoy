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
		TargetID: targetID,
		CaseID:   caseID,
		Connection: engine.ConnResult{
			TargetID:   targetID,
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
		TargetID: targetID,
		CaseID:   caseID,
		Connection: engine.ConnResult{
			TargetID:   targetID,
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
		TargetID: targetID,
		CaseID:   caseID,
		Connection: engine.ConnResult{
			TargetID:  targetID,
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
		TargetID: targetID,
		CaseID:   caseID,
		Status:   engine.Blocked,
		Note:     "目标受保护，需要 --unlock 参数",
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
// 3 目标同一步：2 通过、1 失败 → 一条 Divergence，
// FailedTargets 只含那一个，Summary 同时提到失败目标与"其他目标正常"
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

	// Summary 必须同时提到失败目标和其他目标正常
	if d.Summary == "" {
		t.Fatal("Summary 不能为空")
	}
	t.Logf("Summary: %s", d.Summary)

	// 检查 Summary 包含失败目标
	if !containsAll(d.Summary, "eu-prod") {
		t.Errorf("Summary 应提及失败目标 eu-prod: %s", d.Summary)
	}
}

// ---------------------------------------------------------------------------
// TestAttributeSkipsUniformFailure
// 全部目标同一步都失败 → 不算差异，返回空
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
// Blocked 目标不参与归因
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
			t.Error("Blocked 目标 us-prod 不应出现在 FailedTargets")
		}
	}
	for _, tgt := range d.PassedTargets {
		if tgt == "us-prod" {
			t.Error("Blocked 目标 us-prod 不应出现在 PassedTargets")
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
// 连接层失败参与归因：只有部分目标连不上 → 产出 Divergence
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
// 所有目标连接都失败 → 不算差异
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
// 字段齐全、目标顺序稳定、可被 json.Unmarshal 读回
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

	// 验证目标顺序稳定：cases 中的 target_id 顺序与输入一致
	casesRaw, ok := parsed["cases"].([]any)
	if !ok {
		t.Fatal("cases 不是数组")
	}
	expectedOrder := []string{"cn-prod", "eu-prod", "us-prod"}
	for i, c := range casesRaw {
		m := c.(map[string]any)
		tid := m["target_id"].(string)
		if tid != expectedOrder[i] {
			t.Errorf("cases[%d].target_id = %q, want %q", i, tid, expectedOrder[i])
		}
	}

	t.Logf("JSON output:\n%s", buf1.String())
}

// ---------------------------------------------------------------------------
// TestSummarySingleFailureHasConclusion
// 单个失败目标：结论子句（→ 仅 X 不一致）存在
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

	t.Logf("单目标 Summary: %s", d.Summary)

	if !strings.Contains(d.Summary, "→ 仅 eu-prod 不一致") {
		t.Errorf("单失败目标的 Summary 应包含结论子句，实际: %s", d.Summary)
	}
}

// ---------------------------------------------------------------------------
// TestSummaryMultipleFailuresNoConclusion
// 多个失败目标：不应有结论子句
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

	t.Logf("多目标 Summary: %s", d.Summary)

	if strings.Contains(d.Summary, "→") {
		t.Errorf("多失败目标的 Summary 不应包含结论子句，实际: %s", d.Summary)
	}

	// 仍应包含失败和正常目标信息
	if !strings.Contains(d.Summary, "cn-prod") {
		t.Errorf("Summary 应包含正常目标 cn-prod: %s", d.Summary)
	}
	if !strings.Contains(d.Summary, "eu-prod") {
		t.Errorf("Summary 应包含失败目标 eu-prod: %s", d.Summary)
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
// C3 第二部分: labels 必须走到输出里
// ---------------------------------------------------------------------------

func labeledCase(cr engine.CaseRun, region, env string) engine.CaseRun {
	cr.TargetLabels = map[string]string{"region": region, "env": env}
	return cr
}

// 归因结论里应当出现「欧洲 线上」这样的人话，而不是只有 tgt-b 这种不透明 ID。
func TestDivergenceSummaryNamesRegionAndEnv(t *testing.T) {
	rep := makeReport(
		labeledCase(passCase("tgt-a", "case-ttl", passStep("check-ttl")), "中国", "线上"),
		labeledCase(failCase("tgt-b", "case-ttl", failStep("check-ttl", "ttl 期望 300，实际 600")), "欧洲", "线上"),
	)

	divs := Attribute(rep)
	if len(divs) != 1 {
		t.Fatalf("期望 1 条差异，得到 %d 条", len(divs))
	}
	d := divs[0]
	if !strings.Contains(d.Summary, "欧洲") || !strings.Contains(d.Summary, "线上") {
		t.Errorf("结论里没有区域/环境: %q", d.Summary)
	}
	if !strings.Contains(d.Summary, "中国") {
		t.Errorf("结论里没有对照目标的区域: %q", d.Summary)
	}
	// ID 仍然是稳定的机器键。
	if len(d.FailedTargets) != 1 || d.FailedTargets[0] != "tgt-b" {
		t.Errorf("FailedTargets = %v，期望 [tgt-b]", d.FailedTargets)
	}
}

// JSON 报告里每条用例结果都应带上该目标的 labels。
func TestWriteJSONCarriesLabels(t *testing.T) {
	rep := makeReport(
		labeledCase(passCase("tgt-a", "case-ttl", passStep("check-ttl")), "中国", "线上"),
	)

	var buf bytes.Buffer
	if err := WriteJSON(&buf, rep, Attribute(rep)); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var got struct {
		Cases []struct {
			TargetID string            `json:"target_id"`
			Labels   map[string]string `json:"labels"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("解析 JSON 失败: %v", err)
	}
	if len(got.Cases) != 1 || got.Cases[0].Labels["region"] != "中国" {
		t.Errorf("JSON 报告里没有带上 labels: %s", buf.String())
	}
}

// 一个连不上的目标，跑 N 条用例不应产出 N 条一模一样的连接层差异。
func TestConnectionDivergenceCollapsedToOne(t *testing.T) {
	rep := makeReport(
		passCase("tgt-a", "case-1", passStep("s")),
		passCase("tgt-a", "case-2", passStep("s")),
		passCase("tgt-a", "case-3", passStep("s")),
		connFailCase("tgt-b", "case-1", "TLS 握手超时"),
		connFailCase("tgt-b", "case-2", "TLS 握手超时"),
		connFailCase("tgt-b", "case-3", "TLS 握手超时"),
	)

	var conn []Divergence
	for _, d := range Attribute(rep) {
		if d.StepName == "" {
			conn = append(conn, d)
		}
	}
	if len(conn) != 1 {
		t.Fatalf("期望 1 条连接层差异，得到 %d 条: %+v", len(conn), conn)
	}
}

// 同名步骤（或都没命名）不能被归成同一个归因点。
func TestAttributeGroupsByStepIndexNotOnlyName(t *testing.T) {
	rep := makeReport(
		passCase("tgt-a", "case-1", passStep(""), passStep("")),
		// tgt-b 第一步通过、第二步失败：只应产出第二步的一条差异。
		engine.CaseRun{
			TargetID:   "tgt-b",
			CaseID:     "case-1",
			Connection: engine.ConnResult{TargetID: "tgt-b", Connected: true, Subscribed: true, Status: engine.Pass},
			Steps:      []engine.StepRun{passStep(""), failStep("", "ttl 期望 300，实际 600")},
			Status:     engine.Fail,
		},
	)

	var stepDivs []Divergence
	for _, d := range Attribute(rep) {
		if d.CaseID == "case-1" && d.StepName == "" && len(d.FailedTargets) > 0 {
			// 连接层那条的 FailedTargets 为空（两边都连上了），不会走到这里。
			stepDivs = append(stepDivs, d)
		}
	}
	if len(stepDivs) != 1 {
		t.Fatalf("期望 1 条步骤差异，得到 %d 条: %+v", len(stepDivs), stepDivs)
	}
	if len(stepDivs[0].FailedTargets) != 1 || stepDivs[0].FailedTargets[0] != "tgt-b" {
		t.Errorf("FailedTargets = %v，期望 [tgt-b]", stepDivs[0].FailedTargets)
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
