package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// psCase builds a CaseRun for one grid cell (target, case, paramSet).
// conn 为 false 表示这一格连接层就失败了，步骤不参与归因。
func psCase(targetID, caseID, paramSetID string, labels map[string]string, conn bool, steps ...engine.StepRun) engine.CaseRun {
	cr := engine.CaseRun{
		TargetID:     targetID,
		TargetLabels: labels,
		CaseID:       caseID,
		ParamSetID:   paramSetID,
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
	if !conn {
		cr.Connection = engine.ConnResult{
			TargetID: targetID,
			Status:   engine.Error,
			Error:    "connection refused",
		}
		cr.Status = engine.Error
	}
	for _, s := range steps {
		if s.Status == engine.Fail {
			cr.Status = engine.Fail
		}
	}
	return cr
}

func psFailStep(name, msg string) engine.StepRun {
	return engine.StepRun{
		Name:   name,
		Status: engine.Fail,
		Assertions: []assert.Result{
			// msg 同时进 Actual 和 Message：Markdown 渲染的是 Expected/Actual
			// 那一支，Attribute 的结论取的是 Message，两处都要能认出是哪一格。
			{Passed: false, Expected: "ttl == 300", Actual: msg, Message: msg},
		},
	}
}

func psPassStep(name string) engine.StepRun {
	return engine.StepRun{
		Name:       name,
		Status:     engine.Pass,
		Assertions: []assert.Result{{Passed: true, Message: "ok"}},
	}
}

func psReport(cases ...engine.CaseRun) engine.RunReport {
	return engine.RunReport{
		StartedAt: time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC),
		Elapsed:   time.Second,
		Cases:     cases,
	}
}

// assertNoTargetOnBothSides 钉住本任务要修的那个 bug：一条结论里同一个目标
// 既在失败方又在通过方出现，说明不同参数集的结果被混进了同一个归因点。
func assertNoTargetOnBothSides(t *testing.T, divs []Divergence) {
	t.Helper()
	for _, d := range divs {
		failed := make(map[string]bool, len(d.FailedTargets))
		for _, id := range d.FailedTargets {
			failed[id] = true
		}
		for _, id := range d.PassedTargets {
			if failed[id] {
				t.Fatalf("target %q appears in both FailedTargets %v and PassedTargets %v (divergence %+v)",
					id, d.FailedTargets, d.PassedTargets, d)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestFindCaseDistinguishesParamSets: 同一 (target, case) 的两个参数集必须
// 定位到各自那一格。取第一条匹配会把参数集 b 的格子渲染成 a 的失败。
func TestFindCaseDistinguishesParamSets(t *testing.T) {
	labels := map[string]string{"region": "欧洲", "env": "线上"}
	rep := psReport(
		psCase("tgt-1", "c1", "set-a", labels, true, psFailStep("verify", "参数集A的断言失败")),
		psCase("tgt-1", "c1", "set-b", labels, true, psFailStep("verify", "参数集B的断言失败")),
	)

	mdB, ok := Markdown(rep, nil, Selection{
		TargetID: "tgt-1", CaseID: "c1", ParamSetID: "set-b", StepIndex: 0,
	})
	if !ok {
		t.Fatal("Markdown(set-b) returned false, want true")
	}
	if !strings.Contains(mdB, "参数集B的断言失败") {
		t.Fatalf("Markdown(set-b) missing set-b failure, got:\n%s", mdB)
	}
	if strings.Contains(mdB, "参数集A的断言失败") {
		t.Fatalf("Markdown(set-b) rendered set-a's failure, got:\n%s", mdB)
	}

	mdA, ok := Markdown(rep, nil, Selection{
		TargetID: "tgt-1", CaseID: "c1", ParamSetID: "set-a", StepIndex: 0,
	})
	if !ok {
		t.Fatal("Markdown(set-a) returned false, want true")
	}
	if !strings.Contains(mdA, "参数集A的断言失败") {
		t.Fatalf("Markdown(set-a) missing set-a failure, got:\n%s", mdA)
	}
	if strings.Contains(mdA, "参数集B的断言失败") {
		t.Fatalf("Markdown(set-a) rendered set-b's failure, got:\n%s", mdA)
	}

	// 不存在的参数集不能回退到任意一格。
	if _, ok := Markdown(rep, nil, Selection{
		TargetID: "tgt-1", CaseID: "c1", ParamSetID: "set-zzz", StepIndex: 0,
	}); ok {
		t.Fatal("Markdown(set-zzz) returned true, want false")
	}
}

// TestAttributeDoesNotTreatParamSetsAsTargetDivergence: 参数集 a 下全通过、
// 参数集 b 下全失败，不是环境差异，是参数差异。
func TestAttributeDoesNotTreatParamSetsAsTargetDivergence(t *testing.T) {
	eu := map[string]string{"region": "欧洲", "env": "线上"}
	us := map[string]string{"region": "美国", "env": "线上"}

	rep := psReport(
		psCase("tgt-eu", "c1", "set-a", eu, true, psPassStep("verify")),
		psCase("tgt-us", "c1", "set-a", us, true, psPassStep("verify")),
		psCase("tgt-eu", "c1", "set-b", eu, true, psFailStep("verify", "ttl 不对")),
		psCase("tgt-us", "c1", "set-b", us, true, psFailStep("verify", "ttl 不对")),
	)

	divs := Attribute(rep)
	assertNoTargetOnBothSides(t, divs)
	if len(divs) != 0 {
		t.Fatalf("Attribute returned %d divergences, want 0: %+v", len(divs), divs)
	}
}

// TestAttributeFindsDivergenceWithinOneParamSet: 差异在参数集内部成立。
func TestAttributeFindsDivergenceWithinOneParamSet(t *testing.T) {
	eu := map[string]string{"region": "欧洲", "env": "线上"}
	us := map[string]string{"region": "美国", "env": "线上"}
	cn := map[string]string{"region": "中国", "env": "线上"}

	rep := psReport(
		psCase("tgt-cn", "c1", "set-a", cn, true, psPassStep("verify")),
		psCase("tgt-eu", "c1", "set-a", eu, true, psPassStep("verify")),
		psCase("tgt-us", "c1", "set-a", us, true, psPassStep("verify")),
		psCase("tgt-cn", "c1", "set-b", cn, true, psPassStep("verify")),
		psCase("tgt-eu", "c1", "set-b", eu, true, psFailStep("verify", "ttl 是 600，期望 300")),
		psCase("tgt-us", "c1", "set-b", us, true, psPassStep("verify")),
	)

	divs := Attribute(rep)
	assertNoTargetOnBothSides(t, divs)
	if len(divs) != 1 {
		t.Fatalf("Attribute returned %d divergences, want 1: %+v", len(divs), divs)
	}
	d := divs[0]
	if d.ParamSetID != "set-b" {
		t.Fatalf("Divergence.ParamSetID = %q, want \"set-b\"", d.ParamSetID)
	}
	if len(d.FailedTargets) != 1 || d.FailedTargets[0] != "tgt-eu" {
		t.Fatalf("FailedTargets = %v, want [tgt-eu]", d.FailedTargets)
	}
	if strings.Join(d.PassedTargets, ",") != "tgt-cn,tgt-us" {
		t.Fatalf("PassedTargets = %v, want [tgt-cn tgt-us]", d.PassedTargets)
	}
	if !strings.Contains(d.Summary, "仅") {
		t.Fatalf("Summary missing 仅-x-不一致 conclusion: %q", d.Summary)
	}

	// 这条结论必须贴到参数集 b 那一格，不能贴到 a 那一格。
	mdB, ok := Markdown(rep, divs, Selection{
		TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-b", StepIndex: 0,
	})
	if !ok {
		t.Fatal("Markdown(set-b) returned false, want true")
	}
	if !strings.Contains(mdB, msgCrossTarget()) {
		t.Fatalf("Markdown(set-b) missing cross-target line:\n%s", mdB)
	}
	mdA, ok := Markdown(rep, divs, Selection{
		TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-a", StepIndex: 0,
	})
	if !ok {
		t.Fatal("Markdown(set-a) returned false, want true")
	}
	if strings.Contains(mdA, msgCrossTarget()) {
		t.Fatalf("Markdown(set-a) carries set-b's divergence conclusion:\n%s", mdA)
	}
}

// TestAttributeConnectionDivergenceIsPerParamSet: 连接层聚合键是
// (目标, 参数集) —— 一个参数集内部去重，但不跨参数集折叠。
func TestAttributeConnectionDivergenceIsPerParamSet(t *testing.T) {
	eu := map[string]string{"region": "欧洲", "env": "线上"}
	us := map[string]string{"region": "美国", "env": "线上"}

	rep := psReport(
		// set-a: 两个目标都连得上。
		psCase("tgt-eu", "c1", "set-a", eu, true, psPassStep("verify")),
		psCase("tgt-eu", "c2", "set-a", eu, true, psPassStep("verify")),
		psCase("tgt-us", "c1", "set-a", us, true, psPassStep("verify")),
		psCase("tgt-us", "c2", "set-a", us, true, psPassStep("verify")),
		// set-b: 欧洲连不上，美国正常；两条用例只应产出一条结论。
		psCase("tgt-eu", "c1", "set-b", eu, false),
		psCase("tgt-eu", "c2", "set-b", eu, false),
		psCase("tgt-us", "c1", "set-b", us, true, psPassStep("verify")),
		psCase("tgt-us", "c2", "set-b", us, true, psPassStep("verify")),
	)

	divs := Attribute(rep)
	assertNoTargetOnBothSides(t, divs)

	var conn []Divergence
	for _, d := range divs {
		if d.StepIndex == -1 {
			conn = append(conn, d)
		}
	}
	if len(conn) != 1 {
		t.Fatalf("got %d connection divergences, want 1: %+v", len(conn), conn)
	}
	if conn[0].ParamSetID != "set-b" {
		t.Fatalf("connection divergence ParamSetID = %q, want \"set-b\"", conn[0].ParamSetID)
	}
	if strings.Join(conn[0].FailedTargets, ",") != "tgt-eu" {
		t.Fatalf("FailedTargets = %v, want [tgt-eu]", conn[0].FailedTargets)
	}
	if strings.Join(conn[0].PassedTargets, ",") != "tgt-us" {
		t.Fatalf("PassedTargets = %v, want [tgt-us]", conn[0].PassedTargets)
	}
}

// TestJSONCaseRunCarriesParamSetID: Task 15 要靠 JSON 存档重建三维矩阵。
func TestJSONCaseRunCarriesParamSetID(t *testing.T) {
	labels := map[string]string{"region": "欧洲", "env": "线上"}
	rep := psReport(
		psCase("tgt-1", "c1", "set-b", labels, true, psFailStep("verify", "ttl 不对")),
		psCase("tgt-1", "c1", "set-a", labels, true, psPassStep("verify")),
	)

	var buf bytes.Buffer
	if err := WriteJSON(&buf, rep, Attribute(rep)); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	var got struct {
		Cases []struct {
			TargetID   string `json:"target_id"`
			CaseID     string `json:"case_id"`
			ParamSetID string `json:"param_set_id"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("Unmarshal: %v\n%s", err, buf.String())
	}
	if len(got.Cases) != 2 {
		t.Fatalf("got %d cases, want 2", len(got.Cases))
	}
	// 排序必须覆盖参数集，否则同一 (target, case) 的多格输出不确定。
	if got.Cases[0].ParamSetID != "set-a" || got.Cases[1].ParamSetID != "set-b" {
		t.Fatalf("param_set_id order = [%q %q], want [set-a set-b]",
			got.Cases[0].ParamSetID, got.Cases[1].ParamSetID)
	}
}

// TestJSONParamSetIDKeyAlwaysPresent: param_set_id 不许带 omitempty。
// 这是持久化格式，「字段缺席」和「字段为空串」不该是同一件事——存档的读者
// 必须能分辨「这是匿名参数集」和「这是一份还不知道参数集的旧存档」。
func TestJSONParamSetIDKeyAlwaysPresent(t *testing.T) {
	eu := map[string]string{"region": "欧洲", "env": "线上"}
	us := map[string]string{"region": "美国", "env": "线上"}

	// 匿名参数集（ParamSetID 为空串）+ 一条差异，同时覆盖 case 和 divergence。
	rep := psReport(
		psCase("tgt-eu", "c1", "", eu, true, psFailStep("verify", "ttl 不对")),
		psCase("tgt-us", "c1", "", us, true, psPassStep("verify")),
	)

	divs := Attribute(rep)
	if len(divs) != 1 {
		t.Fatalf("got %d divergences, want 1 (fixture broken)", len(divs))
	}

	var buf bytes.Buffer
	if err := WriteJSON(&buf, rep, divs); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	var raw struct {
		Cases       []map[string]json.RawMessage `json:"cases"`
		Divergences []map[string]json.RawMessage `json:"divergences"`
	}
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		t.Fatalf("Unmarshal: %v\n%s", err, buf.String())
	}

	for i, c := range raw.Cases {
		v, ok := c["param_set_id"]
		if !ok {
			t.Fatalf("cases[%d] has no param_set_id key (omitempty?):\n%s", i, buf.String())
		}
		if string(v) != `""` {
			t.Fatalf("cases[%d].param_set_id = %s, want \"\"", i, v)
		}
	}
	for i, d := range raw.Divergences {
		v, ok := d["param_set_id"]
		if !ok {
			t.Fatalf("divergences[%d] has no param_set_id key (omitempty?):\n%s", i, buf.String())
		}
		if string(v) != `""` {
			t.Fatalf("divergences[%d].param_set_id = %s, want \"\"", i, v)
		}
	}
}
