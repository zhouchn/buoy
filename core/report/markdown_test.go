package report

import (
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

func mdReport(started time.Time, cases ...engine.CaseRun) engine.RunReport {
	return engine.RunReport{
		StartedAt: started,
		Elapsed:   2 * time.Second,
		Cases:     cases,
	}
}

func makeCaseRun(targetID, caseID string, labels map[string]string, steps []engine.StepRun) engine.CaseRun {
	return engine.CaseRun{
		TargetID:     targetID,
		TargetLabels: labels,
		CaseID:       caseID,
		Connection: engine.ConnResult{
			TargetID:  targetID,
			Connected: true,
			Status:    engine.Pass,
		},
		Steps:  steps,
		Status: engine.Fail,
	}
}

func makeConnFailCase(targetID, caseID string, labels map[string]string, connErr string) engine.CaseRun {
	return engine.CaseRun{
		TargetID:     targetID,
		TargetLabels: labels,
		CaseID:       caseID,
		Connection: engine.ConnResult{
			TargetID: targetID,
			Status:   engine.Error,
			Error:    connErr,
		},
		Status: engine.Error,
	}
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestMarkdownBusinessFailure(t *testing.T) {
	started := time.Date(2026, 11, 2, 10, 30, 0, 0, time.UTC)
	labels := map[string]string{"region": "Alpha", "env": "staging"}

	steps := []engine.StepRun{
		{Name: "send-cmd", Status: engine.Pass},
		{
			Name: "verify-response",
			Sent: &message.Message{
				Topic: "devices/D100/cmd",
				Body:  map[string]any{"action": "reboot"},
				Raw:   []byte(`{"action":"reboot"}`),
			},
			Received: &message.Message{
				Topic: "devices/D100/ack",
				Body:  map[string]any{"status": "ok", "delay": 30},
				Raw:   []byte(`{"status":"ok","delay":30}`),
			},
			Assertions: []assert.Result{
				{Passed: true, Message: "status is ok"},
				{Passed: false, Expected: "delay == 10", Actual: "30", Message: "delay should be 10"},
			},
			Status: engine.Fail,
		},
	}

	cr := makeCaseRun("target-alpha", "reboot-test", labels, steps)
	rep := mdReport(started, cr)

	divs := []Divergence{{
		CaseID:        "reboot-test",
		StepIndex:     1,
		StepName:      "verify-response",
		FailedTargets: []string{"target-alpha"},
		PassedTargets: []string{"target-beta", "target-gamma"},
		Summary:       "Alpha/staging（target-alpha） 失败，同一时刻 Beta/staging · Gamma/staging 正常 → 仅 Alpha/staging（target-alpha） 不一致",
	}}

	sel := Selection{TargetID: "target-alpha", CaseID: "reboot-test", StepIndex: 1}
	md, ok := Markdown(rep, divs, sel)
	if !ok {
		t.Fatal("Markdown returned false, expected true")
	}

	// Environment line must contain labels (not TargetID) and timestamp.
	mustContain(t, md, "Alpha")
	mustContain(t, md, "staging")
	mustContain(t, md, "2026-11-02 10:30:00")

	// Case/step line.
	mustContain(t, md, "reboot-test")
	mustContain(t, md, "verify-response")

	// Sent message.
	mustContain(t, md, "devices/D100/cmd")

	// Received message.
	mustContain(t, md, "devices/D100/ack")

	// Assertion failure detail.
	mustContain(t, md, "delay == 10")
	mustContain(t, md, "30")

	// Divergence line present.
	mustContain(t, md, "Beta/staging")
}

func TestMarkdownIncludesDivergenceLine(t *testing.T) {
	started := time.Date(2026, 11, 2, 14, 0, 0, 0, time.UTC)

	failCase := makeCaseRun("tgt-x", "case-1",
		map[string]string{"region": "X-land"},
		[]engine.StepRun{{
			Name:   "step-a",
			Status: engine.Fail,
			Assertions: []assert.Result{
				{Passed: false, Message: "value mismatch"},
			},
		}},
	)

	passCase1 := makeCaseRun("tgt-y", "case-1",
		map[string]string{"region": "Y-land"},
		[]engine.StepRun{{Name: "step-a", Status: engine.Pass}},
	)
	passCase1.Status = engine.Pass

	passCase2 := makeCaseRun("tgt-z", "case-1",
		map[string]string{"region": "Z-land"},
		[]engine.StepRun{{Name: "step-a", Status: engine.Pass}},
	)
	passCase2.Status = engine.Pass

	rep := mdReport(started, failCase, passCase1, passCase2)

	divs := []Divergence{{
		CaseID:        "case-1",
		StepIndex:     0,
		StepName:      "step-a",
		FailedTargets: []string{"tgt-x"},
		PassedTargets: []string{"tgt-y", "tgt-z"},
		Summary:       "X-land（tgt-x） 失败，同一时刻 Y-land（tgt-y） · Z-land（tgt-z） 正常 → 仅 X-land（tgt-x） 不一致",
	}}

	sel := Selection{TargetID: "tgt-x", CaseID: "case-1", StepIndex: 0}
	md, ok := Markdown(rep, divs, sel)
	if !ok {
		t.Fatal("Markdown returned false")
	}

	mustContain(t, md, "仅")
	mustContain(t, md, "不一致")
}

func TestMarkdownOmitsDivergenceWhenAllFailed(t *testing.T) {
	started := time.Date(2026, 11, 2, 15, 0, 0, 0, time.UTC)

	mkFail := func(tid string) engine.CaseRun {
		return makeCaseRun(tid, "case-1",
			map[string]string{"region": tid},
			[]engine.StepRun{{
				Name:   "step-a",
				Status: engine.Fail,
				Assertions: []assert.Result{
					{Passed: false, Message: "all broken"},
				},
			}},
		)
	}

	rep := mdReport(started, mkFail("tgt-a"), mkFail("tgt-b"), mkFail("tgt-c"))

	// No divergences: all targets failed uniformly.
	var divs []Divergence

	sel := Selection{TargetID: "tgt-a", CaseID: "case-1", StepIndex: 0}
	md, ok := Markdown(rep, divs, sel)
	if !ok {
		t.Fatal("Markdown returned false")
	}

	// The cross-target conclusion line must NOT appear.
	if strings.Contains(md, msgCrossTarget()) {
		t.Errorf("divergence line present when all targets failed:\n%s", md)
	}
}

func TestMarkdownConnectionFailure(t *testing.T) {
	started := time.Date(2026, 11, 2, 16, 0, 0, 0, time.UTC)
	labels := map[string]string{"region": "North", "env": "prod"}

	cr := makeConnFailCase("tgt-north", "case-conn", labels, "dial tcp: connection refused")
	rep := mdReport(started, cr)

	divs := []Divergence{{
		CaseID:        "",
		StepIndex:     -1,
		StepName:      "",
		FailedTargets: []string{"tgt-north"},
		PassedTargets: []string{"tgt-south"},
		Summary:       "North/prod（tgt-north） 连接失败，同一时刻 South/prod（tgt-south） 连接正常 → 仅 North/prod（tgt-north） 不一致",
	}}

	sel := Selection{TargetID: "tgt-north", CaseID: "case-conn", StepIndex: -1}
	md, ok := Markdown(rep, divs, sel)
	if !ok {
		t.Fatal("Markdown returned false")
	}

	// Connection error present.
	mustContain(t, md, "connection refused")

	// No step/message sections.
	if strings.Contains(md, msgSent()) {
		t.Errorf("sent line present in connection failure report:\n%s", md)
	}
	if strings.Contains(md, msgReceived()) {
		t.Errorf("received line present in connection failure report:\n%s", md)
	}

	// Divergence line still present.
	mustContain(t, md, "不一致")
}

func TestMarkdownNoReceivedMessage(t *testing.T) {
	started := time.Date(2026, 11, 2, 17, 0, 0, 0, time.UTC)

	steps := []engine.StepRun{{
		Name: "wait-reply",
		Sent: &message.Message{
			Topic: "devices/D200/ping",
			Body:  map[string]any{"seq": 1},
		},
		Received: nil, // timeout, no response
		Assertions: []assert.Result{
			{Passed: false, Message: "未收到响应消息"},
		},
		Status: engine.Timeout,
	}}

	cr := makeCaseRun("tgt-timeout", "ping-test",
		map[string]string{"region": "East"},
		steps,
	)
	cr.Status = engine.Timeout
	rep := mdReport(started, cr)

	sel := Selection{TargetID: "tgt-timeout", CaseID: "ping-test", StepIndex: 0}
	md, ok := Markdown(rep, nil, sel)
	if !ok {
		t.Fatal("Markdown returned false")
	}

	// "收到" line must explicitly state no response.
	mustContain(t, md, msgNoResponse())
	// Must not have empty or missing received section.
	mustContain(t, md, msgReceived())
}

func TestMarkdownSelectionNotFound(t *testing.T) {
	started := time.Date(2026, 11, 2, 18, 0, 0, 0, time.UTC)
	rep := mdReport(started)

	// Empty report, nothing to select.
	sel := Selection{TargetID: "nonexistent", CaseID: "no-case", StepIndex: 0}
	md, ok := Markdown(rep, nil, sel)
	if ok {
		t.Errorf("expected false, got true with output:\n%s", md)
	}
	if md != "" {
		t.Errorf("expected empty string, got: %s", md)
	}

	// Also test out-of-range step index.
	cr := makeCaseRun("tgt-1", "case-1", nil, []engine.StepRun{
		{Name: "only-step", Status: engine.Pass},
	})
	rep2 := mdReport(started, cr)
	sel2 := Selection{TargetID: "tgt-1", CaseID: "case-1", StepIndex: 5}
	md2, ok2 := Markdown(rep2, nil, sel2)
	if ok2 {
		t.Errorf("expected false for out-of-range step, got true with:\n%s", md2)
	}
}

func TestMarkdownLabelsFallBackToTargetID(t *testing.T) {
	started := time.Date(2026, 11, 2, 19, 0, 0, 0, time.UTC)

	// No labels at all.
	cr := makeCaseRun("my-target-id", "case-fallback", nil, []engine.StepRun{{
		Name:   "check",
		Status: engine.Fail,
		Assertions: []assert.Result{
			{Passed: false, Message: "something wrong"},
		},
	}})
	rep := mdReport(started, cr)

	sel := Selection{TargetID: "my-target-id", CaseID: "case-fallback", StepIndex: 0}
	md, ok := Markdown(rep, nil, sel)
	if !ok {
		t.Fatal("Markdown returned false")
	}

	// Must contain TargetID as the environment identifier.
	mustContain(t, md, "my-target-id")

	// The env line must be "**环境**:my-target-id · <timestamp>", not an
	// empty-label shape like "**环境**: ·" or "**环境**: ".
	envPrefix := "**" + msgEnv() + "**:"
	lines := strings.Split(md, "\n")
	for _, line := range lines {
		if !strings.HasPrefix(line, envPrefix) {
			continue
		}
		after := strings.TrimPrefix(line, envPrefix)
		if after == "" || strings.HasPrefix(after, " ·") || strings.HasPrefix(after, " ") && !strings.ContainsAny(after[:1], "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") {
			t.Errorf("empty or blank label in env line: %q", line)
		}
		// The label portion (before " · <timestamp>") must equal the target ID.
		sepIdx := strings.Index(after, " · ")
		if sepIdx < 0 {
			t.Errorf("env line missing separator: %q", line)
		} else if after[:sepIdx] != "my-target-id" {
			t.Errorf("env label = %q, want %q", after[:sepIdx], "my-target-id")
		}
	}
}

func TestMarkdownDivergenceMatchesByStepIndex(t *testing.T) {
	// Two unnamed steps in the same case. Only step 1 (index 1) diverges.
	// The report for step 0 must NOT carry the divergence line;
	// the report for step 1 must carry it.
	started := time.Date(2026, 11, 2, 20, 0, 0, 0, time.UTC)

	steps := []engine.StepRun{
		{
			Name:   "",
			Status: engine.Fail,
			Assertions: []assert.Result{
				{Passed: false, Message: "step-0 broken"},
			},
		},
		{
			Name:   "",
			Status: engine.Fail,
			Assertions: []assert.Result{
				{Passed: false, Message: "step-1 broken"},
			},
		},
	}

	cr := makeCaseRun("tgt-q", "case-dup", map[string]string{"region": "Q-land"}, steps)
	rep := mdReport(started, cr)

	// Only step index 1 has a divergence.
	divs := []Divergence{{
		CaseID:        "case-dup",
		StepIndex:     1,
		StepName:      "",
		FailedTargets: []string{"tgt-q"},
		PassedTargets: []string{"tgt-r"},
		Summary:       "Q-land（tgt-q） 失败，同一时刻 R-land（tgt-r） 正常 → 仅 Q-land（tgt-q） 不一致",
	}}

	// Step 0: no divergence line.
	md0, ok := Markdown(rep, divs, Selection{TargetID: "tgt-q", CaseID: "case-dup", StepIndex: 0})
	if !ok {
		t.Fatal("Markdown returned false for step 0")
	}
	if strings.Contains(md0, msgCrossTarget()) {
		t.Errorf("step 0 should not carry divergence line:\n%s", md0)
	}

	// Step 1: divergence line present.
	md1, ok := Markdown(rep, divs, Selection{TargetID: "tgt-q", CaseID: "case-dup", StepIndex: 1})
	if !ok {
		t.Fatal("Markdown returned false for step 1")
	}
	mustContain(t, md1, msgCrossTarget())
	mustContain(t, md1, "不一致")
}

func TestMarkdownNegativeStepIndex(t *testing.T) {
	// StepIndex < -1 is invalid and must return ("", false), not panic.
	started := time.Date(2026, 11, 2, 21, 0, 0, 0, time.UTC)

	cr := makeCaseRun("tgt-neg", "case-neg", nil, []engine.StepRun{
		{Name: "step", Status: engine.Pass},
	})
	rep := mdReport(started, cr)

	md, ok := Markdown(rep, nil, Selection{TargetID: "tgt-neg", CaseID: "case-neg", StepIndex: -2})
	if ok {
		t.Errorf("expected false for StepIndex -2, got true with:\n%s", md)
	}
	if md != "" {
		t.Errorf("expected empty string for StepIndex -2, got: %s", md)
	}
}

// ---------------------------------------------------------------------------
// test helper
// ---------------------------------------------------------------------------

func mustContain(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Errorf("output missing %q:\n%s", needle, haystack)
	}
}

// ledger #26 的报告侧：连接失败的报告不能只有一个标题。
// 这是每一次连接失败用户都会粘进缺陷单的那一段。
func TestMarkdownConnFailureAlwaysStatesAReason(t *testing.T) {
	rep := engine.RunReport{
		StartedAt: time.Now(),
		Cases: []engine.CaseRun{
			{
				TargetID:     "t1",
				TargetLabels: map[string]string{"region": "北岸", "env": "预发"},
				CaseID:       "c1",
				Connection:   engine.ConnResult{TargetID: "t1", Status: engine.Error},
				Status:       engine.Error,
			},
			{
				TargetID:   "t2",
				CaseID:     "c1",
				Connection: engine.ConnResult{TargetID: "t2", Status: engine.Blocked},
				Status:     engine.Blocked,
				Note:       "目标 t2 受保护，用例 c1 未执行（需先解锁该目标）",
			},
		},
	}

	md, ok := Markdown(rep, nil, Selection{TargetID: "t1", CaseID: "c1", StepIndex: -1})
	if !ok {
		t.Fatal("Markdown 没有渲染出连接失败")
	}
	if !strings.Contains(md, msgNoReason()) {
		t.Errorf("Error 和 Note 都为空时报告没有给出任何说明:\n%s", md)
	}
	// 目标身份用统一的写法：区域/环境在前，ID 在括号里。
	if !strings.Contains(md, "北岸/预发（t1）") {
		t.Errorf("目标身份不是统一写法:\n%s", md)
	}

	md, ok = Markdown(rep, nil, Selection{TargetID: "t2", CaseID: "c1", StepIndex: -1})
	if !ok {
		t.Fatal("Markdown 没有渲染出被阻塞的目标")
	}
	if strings.Contains(md, msgConnFailed()) {
		t.Errorf("被保护未解锁的目标根本没拨号，不该说「连接失败」:\n%s", md)
	}
	if !strings.Contains(md, "受保护") {
		t.Errorf("被阻塞的说明（Note）没有进入报告:\n%s", md)
	}
}

// Detail 是技术细节的去处。它不上屏（只在折叠里），但缺陷单需要它。
func TestMarkdownConnFailureCarriesDetail(t *testing.T) {
	rep := engine.RunReport{
		StartedAt: time.Now(),
		Cases: []engine.CaseRun{{
			TargetID: "t1",
			CaseID:   "c1",
			Connection: engine.ConnResult{
				TargetID: "t1",
				Status:   engine.Error,
				Error:    "目标 t1 连接失败",
				Detail:   "dial tcp 127.0.0.1:1: connect: connection refused",
			},
			Status: engine.Error,
		}},
	}

	md, ok := Markdown(rep, nil, Selection{TargetID: "t1", CaseID: "c1", StepIndex: -1})
	if !ok {
		t.Fatal("Markdown 没有渲染出连接失败")
	}
	if !strings.Contains(md, "connection refused") {
		t.Errorf("Detail 没有进入可粘贴的报告:\n%s", md)
	}
}
