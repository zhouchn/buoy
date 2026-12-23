package report

import (
	"testing"

	"github.com/morn/buoy/core/engine"
)

// roleCase is a finished cell of env as client, standing for role.
func roleCase(env, caseID, client, role string, steps ...engine.StepRun) engine.CaseRun {
	cr := psCase(env, caseID, client, nil, true, steps...)
	cr.ClientRole = role
	return cr
}

// roleStatus is a cell whose whole-case status is st.
func roleStatus(env, client, role string, st engine.Status) engine.CaseRun {
	cr := roleCase(env, "c1", client, role)
	cr.Status = st
	return cr
}

func roleConnFail(env, caseID, client, role string) engine.CaseRun {
	cr := psCase(env, caseID, client, nil, false)
	cr.ClientRole = role
	return cr
}

func compare(t *testing.T, runs []engine.CaseRun, sel Selection) Comparison {
	t.Helper()
	got, ok := Compare(runs, sel)
	if !ok {
		t.Fatalf("Compare(%+v) 没有找到这一格", sel)
	}
	return got
}

// 这个功能要修的就是它：各环境的账号不同，角色相同，照样比得出差异。
func TestAttributeGroupsByRole(t *testing.T) {
	divs := Attribute(psReport(
		roleCase("cn", "c1", "device", "设备", psPassStep("verify")),
		roleCase("eu", "c1", "ops-eu", "设备", psFailStep("verify", "ttl 不对")),
	))
	if len(divs) != 1 {
		t.Fatalf("差异 %d 条, want 1: %+v", len(divs), divs)
	}
	d := divs[0]
	if d.Role != "设备" || d.Client != "" {
		t.Errorf("Role = %q, Client = %q, want 设备 and empty", d.Role, d.Client)
	}
	if len(d.Failed) != 1 || d.Failed[0].EnvID != "eu" || d.Failed[0].Client != "ops-eu" {
		t.Errorf("Failed = %+v, want eu as ops-eu", d.Failed)
	}
	if Match(divs, Selection{EnvID: "eu", CaseID: "c1", Client: "ops-eu"}) == nil {
		t.Error("失败的那一格应匹配到结论")
	}
	if got := Match(divs, Selection{EnvID: "cn", CaseID: "c1", Client: "device"}); got != nil {
		t.Errorf("通过的那一格不该有结论: %+v", got)
	}
}

func TestAttributeWithoutRoleKeepsClientGrouping(t *testing.T) {
	if divs := Attribute(psReport(
		roleCase("cn", "c1", "device", "", psPassStep("verify")),
		roleCase("eu", "c1", "ops-eu", "", psFailStep("verify", "x")),
	)); len(divs) != 0 {
		t.Errorf("没设角色的不同客户端不该互比: %+v", divs)
	}
	divs := Attribute(psReport(
		roleCase("cn", "c1", "device", "", psPassStep("verify")),
		roleCase("eu", "c1", "device", "", psFailStep("verify", "x")),
	))
	if len(divs) != 1 || divs[0].Client != "device" || divs[0].Role != "" {
		t.Errorf("同一客户端应照旧得到一条结论: %+v", divs)
	}
}

func TestRoleNameDoesNotCollideWithClientID(t *testing.T) {
	if divs := Attribute(psReport(
		roleCase("cn", "c1", "a", "device", psPassStep("verify")),
		roleCase("eu", "c1", "device", "", psFailStep("verify", "x")),
	)); len(divs) != 0 {
		t.Errorf("角色名和客户端 ID 撞名不该混成一组: %+v", divs)
	}
}

func TestConnDivergenceGroupsByRole(t *testing.T) {
	divs := Attribute(psReport(
		roleCase("cn", "c1", "device", "设备", psPassStep("verify")),
		roleConnFail("eu", "c1", "ops-eu", "设备"),
	))
	if len(divs) != 1 || divs[0].StepIndex != ConnStep || divs[0].Role != "设备" {
		t.Errorf("want 一条连接层差异: %+v", divs)
	}
}

func TestCompareVerdicts(t *testing.T) {
	const p, f = engine.Pass, engine.Fail
	for _, c := range []struct {
		name string
		st   [3]engine.Status
		want Verdict
		line string
	}{
		{"有差异", [3]engine.Status{p, f, p}, Differs, "欧洲 没通过，同一轮 中国、美国 通过"},
		{"都通过", [3]engine.Status{p, p, p}, AllPassed, "参与对比的环境都通过"},
		{"都没通过", [3]engine.Status{f, engine.Timeout, engine.Error}, NonePassed, "参与对比的环境都没通过，不是单个环境的差异"},
		{"不足两个", [3]engine.Status{p, engine.Blocked, engine.Blocked}, TooFew, "可对比的环境不足两个，没有结论"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := compare(t, []engine.CaseRun{
				roleStatus("中国", "a", "设备", c.st[0]),
				roleStatus("欧洲", "b", "设备", c.st[1]),
				roleStatus("美国", "c", "设备", c.st[2]),
			}, Selection{EnvID: "中国", CaseID: "c1", Client: "a", StepIndex: WholeCase})
			if got.Verdict != c.want || got.Line != c.line {
				t.Errorf("got %v %q, want %v %q", got.Verdict, got.Line, c.want, c.line)
			}
		})
	}
}

// 红线：不认识的状态不得当成通过。
func TestCompareUnknownStatusIsNotPass(t *testing.T) {
	got := compare(t, []engine.CaseRun{
		roleStatus("中国", "a", "设备", engine.Pass), roleStatus("欧洲", "b", "设备", "future"),
	}, Selection{EnvID: "中国", CaseID: "c1", Client: "a", StepIndex: WholeCase})
	if got.Verdict != Differs {
		t.Errorf("Verdict = %v, want Differs", got.Verdict)
	}
}

func reasons(c Comparison) map[string]string {
	out := map[string]string{}
	for _, e := range c.Excluded {
		out[e.EnvID] = e.Reason
	}
	return out
}

func TestCompareExcluded(t *testing.T) {
	got := reasons(compare(t, []engine.CaseRun{
		roleStatus("中国", "a", "设备", engine.Pass),
		roleStatus("欧洲", "b", "设备", engine.Blocked),
		roleStatus("美国", "c", "运维", engine.Pass),
	}, Selection{EnvID: "中国", CaseID: "c1", Client: "a", StepIndex: WholeCase}))
	if len(got) != 2 || got["欧洲"] != "被阻塞，未参与" || got["美国"] != "没有「设备」，未参与" {
		t.Errorf("reasons = %v", got)
	}
}

// 连接失败的格子一个步骤都没有，被跳过的步骤也没有结论：都要说出来，既不能
// 当成通过，也不能悄悄不见。
func TestCompareStepNotReached(t *testing.T) {
	skipped := engine.StepRun{Name: "s2", Status: engine.Skipped}
	c := compare(t, []engine.CaseRun{
		roleCase("中国", "c1", "a", "设备", psPassStep("s1"), psPassStep("s2")),
		roleCase("欧洲", "c1", "b", "设备", psFailStep("s1", "x"), skipped),
		roleConnFail("美国", "c1", "c", "设备"),
	}, Selection{EnvID: "中国", CaseID: "c1", Client: "a", StepIndex: 1})
	got := reasons(c)
	const want = "没跑到这一步，未参与"
	if len(got) != 2 || got["欧洲"] != want || got["美国"] != want {
		t.Errorf("reasons = %v, want 两个 %q", got, want)
	}
	if c.Verdict != TooFew {
		t.Errorf("Verdict = %v, want TooFew", c.Verdict)
	}
}

func TestCompareCaution(t *testing.T) {
	sel := Selection{EnvID: "中国", CaseID: "c1", Client: "a", StepIndex: WholeCase}
	const want = "各环境用的客户端不同，差异也可能来自账号权限或客户端配置。"
	for _, c := range []struct {
		name, other string
		st          engine.Status
		want        string
	}{
		{"客户端不同且有差异", "b", engine.Fail, want},
		{"客户端相同", "a", engine.Fail, ""},
		{"没有差异", "b", engine.Pass, ""},
	} {
		got := compare(t, []engine.CaseRun{
			roleStatus("中国", "a", "设备", engine.Pass), roleStatus("欧洲", c.other, "设备", c.st),
		}, sel)
		if got.Caution != c.want {
			t.Errorf("%s: Caution = %q, want %q", c.name, got.Caution, c.want)
		}
	}
}

func TestCompareAnonymous(t *testing.T) {
	got := compare(t, []engine.CaseRun{
		roleStatus("中国", "", "", engine.Pass), roleStatus("欧洲", "", "", engine.Fail),
	}, Selection{EnvID: "中国", CaseID: "c1", StepIndex: WholeCase})
	if got.Role != "" || got.Client != "" || got.Verdict != Differs || len(got.Members) != 2 {
		t.Errorf("got %+v", got)
	}
}

func TestCompareNoRun(t *testing.T) {
	if got, ok := Compare([]engine.CaseRun{roleStatus("中国", "a", "设备", engine.Pass)},
		Selection{EnvID: "欧洲", CaseID: "c1", Client: "a", StepIndex: WholeCase}); ok {
		t.Errorf("没有结果的格子不该有对比: %+v", got)
	}
}

// 面板（Compare）与报告（Attribute）对同一步骤必须是同一个判断。
func TestCompareAgreesWithAttribute(t *testing.T) {
	runs := []engine.CaseRun{
		roleCase("中国", "c1", "a", "设备", psPassStep("s1"), psPassStep("s2")),
		roleCase("欧洲", "c1", "b", "设备", psPassStep("s1"), psFailStep("s2", "x")),
		roleCase("中国", "c2", "a", "设备", psFailStep("s1", "x")),
		roleCase("欧洲", "c2", "b", "设备", psFailStep("s1", "x")),
		roleCase("美国", "c1", "o", "运维", psPassStep("s1"), psFailStep("s2", "x")),
		roleConnFail("美国", "c1", "c", "设备"),
	}
	divs := Attribute(psReport(runs...))
	if len(divs) == 0 {
		t.Fatal("前置条件不成立：应有差异")
	}
	for _, cr := range runs {
		for i := ConnStep; i < 2; i++ {
			cmp := compare(t, runs, Selection{EnvID: cr.EnvID, CaseID: cr.CaseID, Client: cr.Client, StepIndex: i})
			found := false
			for _, d := range divs {
				if d.Role == cmp.Role && d.Client == cmp.Client && d.StepIndex == i && (i == ConnStep || d.CaseID == cr.CaseID) {
					found = true
				}
			}
			if found != (cmp.Verdict == Differs) {
				t.Errorf("%s/%s/%s 步骤 %d: Attribute 有差异 = %v, Compare = %v", cr.EnvID, cr.CaseID, cr.Client, i, found, cmp.Verdict)
			}
		}
	}
}
