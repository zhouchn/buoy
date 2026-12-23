package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/morn/buoy/core/engine"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgCompareTooFew() string    { return "可对比的环境不足两个，没有结论" }
func msgCompareAllPassed() string { return "参与对比的环境都通过" }
func msgCompareNonePassed() string {
	return "参与对比的环境都没通过，不是单个环境的差异"
}
func msgCompareDiffers(failed, passed string) string {
	return fmt.Sprintf("%s 没通过，同一轮 %s 通过", failed, passed)
}
func msgClientsDiffer() string {
	return "各环境用的客户端不同，差异也可能来自账号权限或客户端配置。"
}
func msgExcludedBlocked() string    { return "被阻塞，未参与" }
func msgExcludedNotReached() string { return "没跑到这一步，未参与" }
func msgExcludedAbsent(who string) string {
	return "没有「" + who + "」，未参与"
}
func msgAnonymous() string { return "匿名" }

// ---------------------------------------------------------------------------
// 谁和谁比、比出什么：Attribute（列出整份报告的差异）和 Compare（回答一格）
// 共用这里的分组和判定，两边不可能说出两种结论。
// ---------------------------------------------------------------------------

// The values of Selection.StepIndex that are not a step.
const (
	ConnStep = -1
	// WholeCase compares the cases' final statuses. Only Compare takes it.
	WholeCase = -2
)

// Member is one environment's part in a comparison: the client it ran as
// and how it came out.
type Member struct {
	EnvID, EnvName     string
	Client, ClientName string
	Status             engine.Status
	Detail             string // why it did not pass, "" when it did
}

// Excluded is an environment that took no part, and why; its Status and
// Detail are its case's. One that has no client of the role has an empty
// Client and Status.
type Excluded struct {
	Member
	Reason string
}

// Verdict is what a comparison comes to.
type Verdict int

const (
	TooFew Verdict = iota
	AllPassed
	NonePassed
	Differs
)

// Comparison is one cell against the same role — or, with no role, the same
// client — in the run's other environments.
type Comparison struct {
	// Role is what they have in common; when it is "", Client and
	// ClientName are (both "" for the anonymous run).
	Role, Client, ClientName string
	Members                  []Member // in the order they ran, the cell included
	Excluded                 []Excluded
	Verdict                  Verdict
	Line                     string // the conclusion
	Caution                  string // set when the difference may be the clients'
}

// groupID is what runs are compared within. 有角色时 client 留空：角色名和
// 某个客户端的 ID 撞了也不会混成一组。
type groupID struct{ role, client string }

func groupOf(cr engine.CaseRun) groupID {
	if cr.ClientRole != "" {
		return groupID{role: cr.ClientRole}
	}
	return groupID{client: cr.Client}
}

// judge splits ms into those that did not pass and those that did, each
// sorted by environment ID. 只有 Pass 算通过，不认识的状态不算。
func judge(ms []Member) (failed, passed []Member, v Verdict) {
	for _, m := range ms {
		if m.Status == engine.Pass {
			passed = append(passed, m)
		} else {
			failed = append(failed, m)
		}
	}
	for _, s := range [][]Member{failed, passed} {
		sort.SliceStable(s, func(i, j int) bool { return s[i].EnvID < s[j].EnvID })
	}
	switch {
	case len(ms) < 2:
		v = TooFew
	case len(failed) == 0:
		v = AllPassed
	case len(passed) == 0:
		v = NonePassed
	default:
		v = Differs
	}
	return failed, passed, v
}

func memberOf(cr engine.CaseRun, st engine.Status, detail string) Member {
	name := cr.ClientName
	if name == "" {
		name = cr.Client
	}
	if name == "" {
		name = msgAnonymous()
	}
	return Member{EnvID: cr.EnvID, EnvName: cr.EnvDisplay(), Client: cr.Client, ClientName: name, Status: st, Detail: detail}
}

// stepMember is cr's part at step i; ok is false when cr never got there.
func stepMember(cr engine.CaseRun, i int) (m Member, ok bool) {
	if i >= len(cr.Steps) || cr.Steps[i].Status == engine.Skipped {
		return Member{}, false
	}
	step := cr.Steps[i]
	detail := ""
	if step.Status != engine.Pass {
		detail = firstFailedMessage(step)
	}
	return memberOf(cr, step.Status, detail), true
}

// connMembers is the connection outcome of group g, one per environment and
// client over all its cases, in the order they ran.
//
// 按 (环境, 客户端) 聚合，不按用例：一个连不上的环境跑 N 条用例会产出 N 条
// 一模一样的结论，对读的人毫无增量。阻塞的格子没有拨号，不算数。
func connMembers(runs []engine.CaseRun, g groupID) []Member {
	at := map[[2]string]int{}
	var out []Member
	for _, cr := range runs {
		if cr.Status == engine.Blocked || groupOf(cr) != g {
			continue
		}
		k := [2]string{cr.EnvID, cr.Client}
		i, seen := at[k]
		if !seen {
			i = len(out)
			at[k] = i
			out = append(out, memberOf(cr, engine.Pass, ""))
		}
		if m := &out[i]; m.Status == engine.Pass && cr.Connection.Status != engine.Pass {
			m.Status, m.Detail = cr.Connection.Status, cr.Connection.Error
		}
	}
	return out
}

// caseDetail is why cr as a whole did not pass, "" when it did.
func caseDetail(cr engine.CaseRun) string {
	if cr.Status == engine.Pass {
		return ""
	}
	if cr.Connection.Error != "" {
		return cr.Connection.Error
	}
	for _, s := range cr.Steps {
		if s.Status != engine.Pass && s.Status != engine.Skipped {
			return firstFailedMessage(s)
		}
	}
	return ""
}

// clientsDiffer reports whether ms ran as more than one client.
func clientsDiffer(ms []Member) bool {
	for _, m := range ms {
		if m.Client != ms[0].Client {
			return true
		}
	}
	return false
}

// Compare is the comparison for the cell sel of runs, at the step
// sel.StepIndex; ok is false when that cell has no result.
//
// runs 可以是跑到一半的：成员只有已经出结果的那些，此时的结论不算数，由
// 调用方决定显不显示。
func Compare(runs []engine.CaseRun, sel Selection) (c Comparison, ok bool) {
	self := findCase(engine.RunReport{Cases: runs}, sel.EnvID, sel.CaseID, sel.Client)
	if self == nil {
		return Comparison{}, false
	}
	g := groupOf(*self)
	c.Role, c.Client = g.role, g.client
	who := g.role
	if who == "" {
		who = memberOf(*self, "", "").ClientName
		if g.client != "" {
			c.ClientName = who
		}
	}

	present := map[string]bool{}
	exclude := func(cr engine.CaseRun, why string) {
		c.Excluded = append(c.Excluded, Excluded{memberOf(cr, cr.Status, caseDetail(cr)), why})
	}
	if sel.StepIndex == ConnStep {
		c.Members = connMembers(runs, g)
		for _, m := range c.Members {
			present[m.EnvID] = true
		}
	}
	for _, cr := range runs {
		if groupOf(cr) != g {
			continue
		}
		if sel.StepIndex == ConnStep {
			// 每条用例都被阻塞的环境才是没参与，一个环境只说一遍。
			if cr.Status == engine.Blocked && !present[cr.EnvID] {
				present[cr.EnvID] = true
				exclude(cr, msgExcludedBlocked())
			}
			continue
		}
		if cr.CaseID != sel.CaseID {
			continue
		}
		present[cr.EnvID] = true
		if cr.Status == engine.Blocked {
			exclude(cr, msgExcludedBlocked())
		} else if sel.StepIndex == WholeCase {
			c.Members = append(c.Members, memberOf(cr, cr.Status, caseDetail(cr)))
		} else if m, reached := stepMember(cr, sel.StepIndex); reached {
			c.Members = append(c.Members, m)
		} else {
			exclude(cr, msgExcludedNotReached())
		}
	}
	for _, cr := range runs {
		if !present[cr.EnvID] {
			present[cr.EnvID] = true
			c.Excluded = append(c.Excluded, Excluded{Member{EnvID: cr.EnvID, EnvName: cr.EnvDisplay()}, msgExcludedAbsent(who)})
		}
	}

	failed, passed, v := judge(c.Members)
	c.Verdict = v
	switch v {
	case TooFew:
		c.Line = msgCompareTooFew()
	case AllPassed:
		c.Line = msgCompareAllPassed()
	case NonePassed:
		c.Line = msgCompareNonePassed()
	case Differs:
		c.Line = msgCompareDiffers(strings.Join(displays(failed), "、"), strings.Join(displays(passed), "、"))
		if clientsDiffer(c.Members) {
			c.Caution = msgClientsDiffer()
		}
	}
	return c, true
}
