package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/report"
)

// ---------------------------------------------------------------------------
// Helpers local to this file
// ---------------------------------------------------------------------------

// testTheme returns the theme a frame would hand the view. Colors are only
// obtainable from a live Context, so a one-frame tester is the shortest way
// to get one for a pure-function test.
func testTheme(t *testing.T) ui.Theme {
	t.Helper()
	var theme ui.Theme
	ui.NewTester(func(c *ui.Context) { theme = *c.Theme() }, 200, 100)
	return theme
}

// detailTester renders just the detail panel for one segment, so that the
// assertions are about the panel and not about whether the matrix above it
// left enough room.
func detailTester(a *app, k cellKey, stepIndex int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.detailView(c, k, stepIndex)
	}, 1000, 800)
}

// ---------------------------------------------------------------------------
// 本任务范围
// ---------------------------------------------------------------------------

// TestFailedAssertionFieldIsHighlighted：JSON 视图里断言失败的字段必须被高亮。
//
// 这是详情面板存在的理由之一：一份三十行的报文里，开发要找的是「哪个字段不
// 对」。只把断言结论印在旁边，等于把对照工作留给人做。通过的断言不得高亮——
// 到处都是红色等于没有红色。
func TestFailedAssertionFieldIsHighlighted(t *testing.T) {
	theme := testTheme(t)
	step := engine.StepRun{
		Name:   "上报",
		Status: engine.Fail,
		Received: &message.Message{
			Topic: "data/pong",
			Raw:   []byte(`{"ok":true,"ttl":600}`),
			Body:  map[string]any{"ok": true, "ttl": float64(600)},
		},
		Assertions: []assert.Result{
			{
				Assertion: assert.Assertion{Path: "body.ttl", Kind: assert.Equals},
				Passed:    false,
				Expected:  "300",
				Actual:    "600",
				Message:   "ttl 期望 300，实际 600",
			},
			{
				Assertion: assert.Assertion{Path: "body.ok", Kind: assert.Exists},
				Passed:    true,
				Message:   "ok 存在",
			},
		},
	}

	hl := failedFieldColor(theme)
	spans := jsonSpans(step.Received.Body, failedFields(step), hl)
	if len(spans) == 0 {
		t.Fatal("jsonSpans returned nothing for a decodable body")
	}

	var ttlHighlighted, okHighlighted bool
	for _, s := range spans {
		switch {
		case strings.Contains(s.Text, `"ttl"`):
			if s.Background == hl {
				ttlHighlighted = true
			}
		case strings.Contains(s.Text, `"ok"`):
			if s.Background == hl {
				okHighlighted = true
			}
		}
	}
	if !ttlHighlighted {
		t.Errorf("断言失败的字段 ttl 没有被高亮；spans: %+v", spans)
	}
	if okHighlighted {
		t.Error("通过的断言字段 ok 被高亮了：到处都是红色等于没有红色")
	}

	// 面板本身要把失败的那一条结论写出来。
	a := detailApp(cellKey{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}, step)
	tt := detailTester(a, cellKey{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}, 0)
	if !tt.HasText("ttl 期望 300，实际 600") {
		t.Errorf("面板没有显示失败断言的结论；texts: %q", tt.Texts())
	}
	if !tt.HasText(msgDetailAssertions()) {
		t.Errorf("面板缺少「%s」一栏；texts: %q", msgDetailAssertions(), tt.Texts())
	}
	if !tt.HasText(msgDetailSent()) || !tt.HasText(msgDetailReceived()) {
		t.Errorf("面板缺少发出/收到报文栏；texts: %q", tt.Texts())
	}
}

// detailApp wraps one step into the single-cell app the detail panel reads.
func detailApp(k cellKey, step engine.StepRun) *app {
	return &app{
		runs: []engine.CaseRun{{
			TargetID:   k.TargetID,
			CaseID:     k.CaseID,
			ParamSetID: k.ParamSetID,
			Connection: engine.ConnResult{Status: engine.Pass, Connected: true, Elapsed: 50 * time.Millisecond},
			Steps:      []engine.StepRun{step},
			Status:     step.Status,
			Elapsed:    200 * time.Millisecond,
		}},
	}
}

// TestUndecodablePayloadFallsBackToRawView：解不开的报文不能把详情面板变成空白。
//
// 规格 §5.5：原始字节视图始终可看。编解码器认不出来的报文恰恰是最需要看字节的
// 那一种——「结构」栏无话可说时，面板必须自己落到十六进制上，而不是让用户先
// 对着一片空白猜，再自己去点一个标签页。
func TestUndecodablePayloadFallsBackToRawView(t *testing.T) {
	raw := []byte{0x00, 0xde, 0xad, 0xbe, 0xef}
	undecodable := &message.Message{Topic: "data/blob", Raw: raw} // Body 为 nil

	if got := defaultPayloadTab(undecodable); got != tabHex {
		t.Errorf("defaultPayloadTab = %d, want %d（十六进制）", got, tabHex)
	}
	decodable := &message.Message{Topic: "data/pong", Raw: []byte(`{"ttl":1}`), Body: map[string]any{"ttl": float64(1)}}
	if got := defaultPayloadTab(decodable); got != tabStructured {
		t.Errorf("可解码的报文 defaultPayloadTab = %d, want %d（结构）", got, tabStructured)
	}

	k := cellKey{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}
	a := detailApp(k, engine.StepRun{
		Name:     "上报",
		Status:   engine.Fail,
		Received: undecodable,
	})

	tt := detailTester(a, k, 0)
	if !tt.HasText("de ad be ef") {
		t.Errorf("面板没有显示原始字节；texts: %q", tt.Texts())
	}
}

// TestCopyMarkdownIncludesOtherEnvironmentsLine：复制走的报告必须带上
// 「同一时刻其他环境」那一行。
//
// 这是整个工具的差异化所在：别的工具只会告诉你欧洲挂了，这一行顺手告诉你同一
// 时刻其他环境是好的，把「可能是代码 bug」一句话缩小成「是那一套部署的配置
// 问题」。
//
// 报告里同一个 (目标, 用例) 出现在两个参数集下。选中的是 set-a 那一格，所以
// Selection.ParamSetID 必须是 "set-a"：传空串会一条都匹配不上，复制按钮交出
// 的是一句「所选位置不存在」。
func TestCopyMarkdownIncludesOtherEnvironmentsLine(t *testing.T) {
	rep := divergentReport()
	api := &API{}
	injectReport(t, api, &rep)

	k := cellKey{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}
	a := &app{
		ws:           matrixWorkspace(t),
		section:      "results",
		api:          api,
		runs:         rep.Cases,
		selectedCell: &k,
		selectedSeg:  &selectedSegment{Cell: k, StepIndex: 0},
	}

	tt := detailTester(a, k, 0)
	if err := tt.Click(msgCopyMarkdown()); err != nil {
		t.Fatalf("点不到「%s」: %v；texts: %q", msgCopyMarkdown(), err, tt.Texts())
	}

	md := tt.Clipboard()
	if md == "" {
		t.Fatal("剪贴板是空的：复制按钮什么都没交出去")
	}

	// 面板上那一行和粘进缺陷单的那一行必须是同一份判断、同一份措辞，所以这里
	// 拿 core 的标签与结论当基准。桌面侧再写一份文案，用户就会在界面上读到
	// 一句、在缺陷单里读到另一句。排版两边各自说了算。
	d := report.Match(api.divergences(), report.Selection{
		TargetID: k.TargetID, CaseID: k.CaseID, ParamSetID: k.ParamSetID, StepIndex: 0,
	})
	if d == nil {
		t.Fatal("前置条件不成立：这一格没有跨环境结论")
	}
	label, content := report.CrossTargetLabel(), report.CrossTargetLine(d)
	// 缺陷单里那一行是规格 §5.7 的形状：标签加粗。
	if want := "**" + label + "**:" + content; !strings.Contains(md, want) {
		t.Errorf("复制出的报告没有「%s」那一行:\n%s", want, md)
	}
	if !strings.Contains(md, "alpha") || !strings.Contains(md, "beta") {
		t.Errorf("跨环境结论没有同时点名失败与正常的环境:\n%s", md)
	}
	// 结论的前提是参数集；传空串会一条都匹配不上，复制按钮只能报「所选位置
	// 不存在」，那句话会留在面板上。
	if tt.HasText(msgSelectionNotFound()) {
		t.Errorf("Selection.ParamSetID 没有传真值：面板报了「%s」", msgSelectionNotFound())
	}

	// 面板自己也要把这一行摆出来——同一个标签、同一句结论，按界面自己的排版
	// 渲染（不带 Markdown 的星号）——并标明它成立的参数集。
	if want := label + "：" + content; !tt.HasText(want) {
		t.Errorf("面板显示的不是 core 那一句「%s」；texts: %q", want, tt.Texts())
	}
	if !tt.HasText("常规参数") && !tt.HasText("set-a") {
		t.Errorf("面板没有标明结论成立的参数集；texts: %q", tt.Texts())
	}
}

// divergentReport is a report where alpha fails and beta passes the same step
// under 参数集 set-a, while both pass under set-b. 只有带上 ParamSetID 的
// Selection 才在里面定位得到东西。
func divergentReport() engine.RunReport {
	mk := func(targetID, region, paramSetID string, st engine.Status, ttl float64, assertions []assert.Result) engine.CaseRun {
		return engine.CaseRun{
			TargetID:     targetID,
			TargetLabels: map[string]string{"region": region},
			CaseID:       "c1",
			ParamSetID:   paramSetID,
			Connection: engine.ConnResult{
				TargetID: targetID, Connected: true, Subscribed: true,
				Status: engine.Pass, Elapsed: 90 * time.Millisecond,
			},
			Steps: []engine.StepRun{{
				Name:    "上报",
				Status:  st,
				Elapsed: 150 * time.Millisecond,
				Sent: &message.Message{
					Topic: "t/1", Raw: []byte(`{"freq":440}`),
					Body: map[string]any{"freq": float64(440)},
				},
				Received: &message.Message{
					Topic: "t/1/reply", Raw: []byte(`{"ttl":600}`),
					Body: map[string]any{"ttl": ttl},
				},
				Assertions: assertions,
			}},
			Status:  st,
			Elapsed: 240 * time.Millisecond,
		}
	}
	failed := []assert.Result{{
		Assertion: assert.Assertion{Path: "body.ttl", Kind: assert.Equals},
		Passed:    false, Expected: "300", Actual: "600",
		Message: "ttl 期望 300，实际 600",
	}}
	passed := []assert.Result{{
		Assertion: assert.Assertion{Path: "body.ttl", Kind: assert.Equals},
		Passed:    true, Message: "ttl 等于 300",
	}}

	return engine.RunReport{
		StartedAt: time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC),
		Elapsed:   2 * time.Second,
		Cases: []engine.CaseRun{
			mk("alpha", "欧洲", "set-a", engine.Fail, 600, failed),
			mk("beta", "亚洲", "set-a", engine.Pass, 300, passed),
			mk("alpha", "欧洲", "set-b", engine.Pass, 300, passed),
			mk("beta", "亚洲", "set-b", engine.Pass, 300, passed),
		},
		Summary: engine.Summary{Total: 4, Passed: 3, Failed: 1},
	}
}

// TestDetailPanelVocabularyHasNoProtocolJargon：面板自己的标签文字里不出现
// 协议词汇。报文内容里的字段名是数据，不受这一条约束。
func TestDetailPanelVocabularyHasNoProtocolJargon(t *testing.T) {
	k := cellKey{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}
	a := detailApp(k, engine.StepRun{
		Name:     "上报",
		Status:   engine.Fail,
		Sent:     &message.Message{Topic: "t/1", Raw: []byte(`{}`), Body: map[string]any{}},
		Received: &message.Message{Topic: "t/1/reply", Raw: []byte(`{}`), Body: map[string]any{}},
	})
	tt := detailTester(a, k, 0)

	jargon := []string{"QoS", "qos", "retain", "Retain", "correlation", "Correlation"}
	for _, text := range tt.Texts() {
		for _, j := range jargon {
			if strings.Contains(text, j) {
				t.Errorf("面板文案 %q 含有协议词汇 %q", text, j)
			}
		}
	}
}

// TestConnectionSegmentDetailShowsItsReason：点连接段（StepIndex == -1）时，
// 面板给出的是连接层的结论，而不是一个空的三栏。连接失败的格子没有任何业务
// 步骤，而它恰恰是用户最需要点进来的那一种。
func TestConnectionSegmentDetailShowsItsReason(t *testing.T) {
	k := cellKey{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}
	a := &app{
		runs: []engine.CaseRun{{
			TargetID: "alpha", CaseID: "c1", ParamSetID: "set-a",
			Connection: engine.ConnResult{
				Status: engine.Error,
				Error:  "连不上这个环境的服务器",
				Detail: "dial tcp 10.0.0.1:1883: i/o timeout",
			},
			Status: engine.Error,
		}},
	}
	tt := detailTester(a, k, -1)
	if !tt.HasText("连不上这个环境的服务器") {
		t.Errorf("连接段详情没有给出失败原因；texts: %q", tt.Texts())
	}
}

// TestDetailPanelAppearsBelowTheLane：下钻链路要接得上——矩阵点一格出泳道，
// 泳道点一段出详情。面板实现得再对，没接进 results 也等于不存在。
func TestDetailPanelAppearsBelowTheLane(t *testing.T) {
	rep := divergentReport()
	k := cellKey{CaseID: "c1", ParamSetID: "set-a", TargetID: "alpha"}
	a := &app{
		ws:           matrixWorkspace(t),
		section:      "results",
		runs:         rep.Cases,
		selectedCell: &k,
	}

	tt := ui.NewTester(a.view, 1400, 1000)
	if tt.HasText(msgDetailAssertions()) {
		t.Fatal("还没点泳道就出了详情面板")
	}

	a.selectedSeg = &selectedSegment{Cell: k, StepIndex: 0}
	tt.Frame()
	if !tt.HasText(msgDetailAssertions()) {
		t.Errorf("点了泳道段却没有详情面板；texts: %q", tt.Texts())
	}
}
