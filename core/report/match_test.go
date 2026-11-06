package report

import (
	"strings"
	"testing"

	"github.com/morn/buoy/core/engine"
)

// ---------------------------------------------------------------------------
// Match / CrossTargetLine：差异结论的查询与渲染，导出给所有消费方
//
// 这一行是整个工具差异化最浓缩的体现：别的工具只告诉你欧洲挂了，这一行顺手
// 告诉你同一时刻其他环境是好的。它此前只存在于 Markdown 字符串里，桌面面板
// 于是重写了一份判定和一份文案——面板上写的和粘进缺陷单的是两条独立代码路径。
// 理由同 TargetDisplay：一个结论只允许有一种写法。
// ---------------------------------------------------------------------------

func matchFixture() (engine.RunReport, []Divergence) {
	eu := map[string]string{"region": "欧洲", "env": "线上"}
	us := map[string]string{"region": "美国", "env": "线上"}
	rep := psReport(
		psCase("tgt-eu", "c1", "set-a", eu, true, psFailStep("verify", "ttl 不对")),
		psCase("tgt-us", "c1", "set-a", us, true, psPassStep("verify")),
		psCase("tgt-eu", "c1", "set-b", eu, true, psPassStep("verify")),
		psCase("tgt-us", "c1", "set-b", us, true, psPassStep("verify")),
	)
	return rep, Attribute(rep)
}

// TestMatchFindsDivergenceForSelection：Match 把一个格子映射到适用于它的那条
// 结论上，并且只映射到失败方的那些格子——通过的那一格没有「其他环境正常」
// 可说，硬给它贴一句会把人引到错误的方向上。
func TestMatchFindsDivergenceForSelection(t *testing.T) {
	_, divs := matchFixture()
	if len(divs) != 1 {
		t.Fatalf("前置条件不成立：期望 1 条差异，实际 %d 条 %+v", len(divs), divs)
	}

	d := Match(divs, Selection{
		TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-a", StepIndex: 0,
	})
	if d == nil {
		t.Fatal("Match 没有为失败的那一格找到差异结论")
	}
	if d.CaseID != "c1" || d.StepIndex != 0 {
		t.Errorf("Match 返回了别的归因点: %+v", d)
	}

	// 通过的那一格不该匹配到任何结论。
	if got := Match(divs, Selection{
		TargetID: "tgt-us", CaseID: "c1", ParamSetID: "set-a", StepIndex: 0,
	}); got != nil {
		t.Errorf("Match 给通过的格子也贴了结论: %+v", got)
	}

	// 别的用例、别的步骤同理。
	if got := Match(divs, Selection{
		TargetID: "tgt-eu", CaseID: "c2", ParamSetID: "set-a", StepIndex: 0,
	}); got != nil {
		t.Errorf("Match 跨用例匹配到了结论: %+v", got)
	}
	if got := Match(divs, Selection{
		TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-a", StepIndex: 1,
	}); got != nil {
		t.Errorf("Match 跨步骤匹配到了结论: %+v", got)
	}
}

// TestMatchRespectsParamSetID：结论只在它成立的那个参数集里成立。
// 同一个 (目标, 用例, 步骤) 在 set-b 下四个环境全通过，那一格不该拿到 set-a
// 的结论——否则用户会看到一句「同一时刻其他环境正常」贴在一个根本没出问题的
// 格子上。
func TestMatchRespectsParamSetID(t *testing.T) {
	_, divs := matchFixture()

	if got := Match(divs, Selection{
		TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-b", StepIndex: 0,
	}); got != nil {
		t.Errorf("Match 把 set-a 的结论贴到了 set-b 的格子上: %+v", got)
	}
	if got := Match(divs, Selection{
		TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "", StepIndex: 0,
	}); got != nil {
		t.Errorf("Match 用空参数集匹配到了 set-a 的结论（空串不是通配符）: %+v", got)
	}

	d := Match(divs, Selection{
		TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-a", StepIndex: 0,
	})
	if d == nil || d.ParamSetID != "set-a" {
		t.Fatalf("Match 没有返回 set-a 的结论: %+v", d)
	}
}

// TestCrossTargetLineIsIdenticalInPanelAndMarkdown：面板与 Markdown 共用同一份
// 判断与同一份措辞——但各自排版。
//
// 这是本任务的证据核心，钉的是两件事：
//
//  1. 结论内容（以及引出它的标签）在两边逐字相同。它们只允许有一份：措辞一旦
//     分叉，用户会在面板上读到一句话、在缺陷单里读到另一句，而这正是这个产品
//     唯一不可替代的那一行。所以断言的不是「两边都含某个标题串」，而是 Markdown
//     里那一行逐字包含 CrossTargetLine 交出的内容。
//  2. Markdown 那一行仍是规格 §5.7 的形状：标签加粗。加粗不是装饰，是让贴进
//     缺陷单的人一眼看到结论。共用内容不等于把排版也锁成同一串字节——真锁死了，
//     这一行就会丢掉字重。
func TestCrossTargetLineIsIdenticalInPanelAndMarkdown(t *testing.T) {
	rep, divs := matchFixture()
	sel := Selection{TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-a", StepIndex: 0}

	d := Match(divs, sel)
	if d == nil {
		t.Fatal("前置条件不成立：Match 没有找到结论")
	}

	// 面板和 Markdown 拿到的是这两样东西，一个字都不多。
	label, content := CrossTargetLabel(), CrossTargetLine(d)
	if label == "" || content == "" {
		t.Fatalf("CrossTargetLabel/CrossTargetLine 交出了空串：label=%q content=%q", label, content)
	}
	if content != d.Summary {
		t.Errorf("CrossTargetLine = %q，应当就是这条结论本身 %q", content, d.Summary)
	}

	md, ok := Markdown(rep, divs, sel)
	if !ok {
		t.Fatal("Markdown 没有渲染出这一格")
	}

	// 1) 内容与标签逐字相同：面板渲染的那两样东西原样出现在 Markdown 里。
	if !strings.Contains(md, content) {
		t.Errorf("Markdown 里的结论与 CrossTargetLine 不是同一份措辞。\n"+
			"CrossTargetLine: %q\nMarkdown:\n%s", content, md)
	}

	// 2) Markdown 那一行仍是规格 §5.7 的形状：标签加粗，半角冒号，结论在后。
	wantLine := "**" + label + "**:" + content
	var found bool
	for _, line := range strings.Split(md, "\n") {
		if line == wantLine {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("Markdown 里没有规格 §5.7 那一行（标签加粗）。\nwant: %q\nMarkdown:\n%s",
			wantLine, md)
	}

	// nil 结论没有内容可渲染：调用方按空串判断「这一格没有差异可说」。
	if got := CrossTargetLine(nil); got != "" {
		t.Errorf("CrossTargetLine(nil) = %q, want \"\"", got)
	}
}

// TestNoDivergenceLineWhenNothingDiverges：所有环境一起失败不是差异。
// Markdown 不写那一行，Match 也找不到结论，两者必须一致。
func TestNoDivergenceLineWhenNothingDiverges(t *testing.T) {
	eu := map[string]string{"region": "欧洲", "env": "线上"}
	us := map[string]string{"region": "美国", "env": "线上"}
	rep := psReport(
		psCase("tgt-eu", "c1", "set-a", eu, true, psFailStep("verify", "ttl 不对")),
		psCase("tgt-us", "c1", "set-a", us, true, psFailStep("verify", "ttl 不对")),
	)
	divs := Attribute(rep)
	sel := Selection{TargetID: "tgt-eu", CaseID: "c1", ParamSetID: "set-a", StepIndex: 0}

	if d := Match(divs, sel); d != nil {
		t.Errorf("全都失败时 Match 仍给出了结论: %+v", d)
	}
	md, ok := Markdown(rep, divs, sel)
	if !ok {
		t.Fatal("Markdown 没有渲染出这一格")
	}
	if strings.Contains(md, msgCrossTarget()) {
		t.Errorf("全都失败时 Markdown 仍写了跨环境那一行:\n%s", md)
	}
}
