package main

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// 用例页：侧栏按文件列出 suites/*.yaml 里的用例，选中一条，右边改它的 YAML，
// 左边是照着这份 YAML 画出来的步骤。
//
// 同步单位是一条用例（设计文档 §7.5）。写回时只换掉文件里这一条的那几行，
// 其余逐字保留（core/suite/edit.go）。左边只看不改：从零写一条用例，直接敲文本
// 比表单快，表单以后再说（§7.4.1）。
// ---------------------------------------------------------------------------

func msgNewCase() string              { return "新建用例" }
func msgNewCaseIn(file string) string { return "在 " + file + " 里新建用例" }
func msgNewCaseName() string          { return "新用例" }
func msgSaveCase() string             { return "保存" }
func msgDeleteCase() string           { return "删除用例" }
func msgDiscardCase() string          { return "放弃修改" }
func msgNoCasesYet() string           { return "还没有用例" }
func msgOrSaveFromWorkbench() string {
	return "也可以在工作台收发一次消息，再点「存成用例」"
}
func msgCaseOutOfSync() string            { return "右边的 YAML 有错，这里还是改错之前的样子" }
func msgCaseUnknownField(s string) string { return "有不认识的字段，会被忽略：" + s }
func msgCaseWhileRunning() string         { return "正在运行，跑完再改用例" }
func msgCasesReadOnly() string            { return "数据目录没读出来，先不能写用例" }
func msgBadCaseFile() string              { return "文件名只写名字，例如 battery.yaml" }
func msgDeleteCaseAsk(name string) string { return fmt.Sprintf("删除用例「%s」？", name) }
func msgDeleteCaseDetail(file string) string {
	return "会从 " + file + " 里删掉，没法撤销"
}
func msgCaseIDTaken(id, file string) string {
	return fmt.Sprintf("%s 里已经有 id 为 %s 的用例了，换一个", file, id)
}

// caseEditing is the 用例 page: which case is shown, and the edits not saved.
type caseEditing struct {
	// sel is the case shown, as caseKey gives it.
	sel    string
	drafts map[string]*caseDraft
	split  float32
	// err is why the last save or delete failed.
	err string
}

// caseDraft is one case's text being edited, and what it was last read as.
type caseDraft struct {
	text, orig string
	// read is the text next was made from, of the suite it was made in; err
	// is why it could not be.
	read string
	of   *suite.Suite
	next *suite.Suite
	err  string
	// warn is a field that would be ignored.
	warn string
	// shown is the case as last read without error.
	shown suite.Case
}

func (d *caseDraft) dirty() bool { return d.text != d.orig }

// caseKey names case i of file in the sidebar; i is how many cases there are
// for the new one being written. 不用用例 ID：文件是手写的，ID 可能重复，那时
// 更要能分别点开来改。
func caseKey(file string, i int) string { return file + "#" + strconv.Itoa(i) }

func fileOf(s *suite.Suite) string { return filepath.Base(s.Path) }

// caseAt is the suite and place key names, the new one's included.
func (a *app) caseAt(key string) (s *suite.Suite, i int, ok bool) {
	if a.lib == nil {
		return nil, 0, false
	}
	file, n, found := cutLast(key, "#")
	i, err := strconv.Atoi(n)
	if !found || err != nil {
		return nil, 0, false
	}
	k := slices.IndexFunc(a.lib.Suites, func(s *suite.Suite) bool { return fileOf(s) == file })
	if k < 0 {
		// 第一条用例：文件存的时候才有。
		return a.newSuite(file), 0, i == 0 && a.cases.drafts[key] != nil
	}
	s = a.lib.Suites[k]
	return s, i, i < len(s.Cases) || i == len(s.Cases) && a.cases.drafts[key] != nil
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// newSuite is a file not written yet.
func (a *app) newSuite(file string) *suite.Suite {
	return &suite.Suite{Name: strings.TrimSuffix(file, ".yaml"), Path: filepath.Join(a.lib.Dir, "suites", file)}
}

// caseSelection is the key of the case shown: the one chosen, else the first
// there is, "" when there is none.
func (a *app) caseSelection() string {
	if _, _, ok := a.caseAt(a.cases.sel); !ok {
		a.cases.sel = ""
		if a.lib != nil {
			for _, s := range a.lib.Suites {
				if len(s.Cases) > 0 {
					a.cases.sel = caseKey(fileOf(s), 0)
					break
				}
			}
		}
	}
	return a.cases.sel
}

// showCase opens the 用例 page on the case called id.
func (a *app) showCase(id string) {
	for _, s := range a.lib.Suites {
		if i := slices.IndexFunc(s.Cases, func(c suite.Case) bool { return c.ID == id }); i >= 0 {
			a.section = "cases"
			a.selectCase(caseKey(fileOf(s), i))
			return
		}
	}
}

func (a *app) selectCase(key string) {
	if key != a.cases.sel {
		a.cases.err = ""
	}
	a.cases.sel = key
}

// casesWritable reports whether case files may be written: the data
// directory was read.
func (a *app) casesWritable() bool { return a.lib != nil && a.lib.Cfg != nil }

func (a *app) casesDirty() bool {
	for _, d := range a.cases.drafts {
		if d.dirty() {
			return true
		}
	}
	return false
}

// newCase opens the 用例 page on a new case in file ("" the first file, or
// cases.yaml when there is none). Nothing is written until it is saved.
func (a *app) newCase(file string) {
	if !a.casesWritable() {
		return
	}
	if file == "" {
		file = "cases.yaml"
		if len(a.lib.Suites) > 0 {
			file = fileOf(a.lib.Suites[0])
		}
	}
	n := 0
	for _, s := range a.lib.Suites {
		if fileOf(s) == file {
			n = len(s.Cases)
		}
	}
	key := caseKey(file, n)
	a.section = "cases"
	if a.cases.drafts[key] == nil {
		a.putDraft(key, &caseDraft{text: caseTemplate(a.newCaseID())})
	}
	a.selectCase(key)
}

func (a *app) putDraft(key string, d *caseDraft) {
	if a.cases.drafts == nil {
		a.cases.drafts = map[string]*caseDraft{}
	}
	a.cases.drafts[key] = d
}

// newCaseID is an ID no case has.
func (a *app) newCaseID() string {
	for n := len(a.lib.allCases()) + 1; ; n++ {
		if id := "case-" + strconv.Itoa(n); !a.lib.HasCase(id) {
			return id
		}
	}
}

func caseTemplate(id string) string {
	return "id: " + id + `
name: ` + msgNewCaseName() + `
steps:
  - name: 第一步
    publish:
      topic: devices/SN123/cmd
      payload: '{"action":"query"}'
      qos: 1
    wait:
      mode: subscribe
      topic: devices/SN123/reply
      timeoutMs: 5000
    assertions: # 回包里要检查的字段；kind 还可以是 exists、type、matches、range、length
      - path: body.status
        kind: equals
        expected: ok
`
}

// draftOf is the draft of case key, made from its file when there is none;
// err is why the file cannot be edited here.
func (a *app) draftOf(key string) (d *caseDraft, err error) {
	s, i, _ := a.caseAt(key)
	d = a.cases.drafts[key]
	if d == nil {
		text, err := s.CaseText(i)
		if err != nil {
			return nil, err
		}
		d = &caseDraft{text: text, orig: text, shown: s.Cases[i]}
		a.putDraft(key, d)
	}
	if d.of == s && d.read == d.text || d.of != nil && d.of.Path == s.Path && s.Source == nil && d.read == d.text {
		return d, nil
	}
	d.of, d.read, d.err, d.warn = s, d.text, "", ""
	d.next, err = s.WithCase(i, d.text)
	if err != nil {
		d.err = strings.ReplaceAll(err.Error(), s.Path, fileOf(s)) // 路径太长，把要紧的话挤到后面
		return d, nil
	}
	d.shown = d.next.Cases[i]
	if f, taken := a.caseTaken(s, d.shown.ID); taken {
		d.err = msgCaseIDTaken(d.shown.ID, f)
	}
	if u := d.next.UnknownField(); u != "" {
		d.warn = msgCaseUnknownField(u)
	}
	return d, nil
}

// caseTaken reports a file other than s with a case called id. 用例 ID 在整个
// 库里认：计划、矩阵、运行结果都只记 ID，两个文件里重名就分不开了。
func (a *app) caseTaken(s *suite.Suite, id string) (file string, taken bool) {
	for _, o := range a.lib.Suites {
		if _, ok := o.Case(id); ok && o.Path != s.Path {
			return fileOf(o), true
		}
	}
	return "", false
}

// writeSuite saves next over old, and makes it the library's.
//
// 不走 reload，理由同 savePlans。换一个新切片，不改原来那个。
func (a *app) writeSuite(old, next *suite.Suite) error {
	if !a.casesWritable() {
		return errors.New(msgCasesReadOnly())
	}
	if err := next.Save(old); err != nil {
		return err
	}
	suites := slices.DeleteFunc(slices.Clone(a.lib.Suites), func(s *suite.Suite) bool { return s.Path == next.Path })
	suites = append(suites, next)
	slices.SortFunc(suites, func(x, y *suite.Suite) int { return strings.Compare(x.Path, y.Path) }) // 和载入时一样的顺序
	a.lib.Suites = suites
	for _, d := range a.cases.drafts {
		d.of = nil // 重名与否要对着新的库再看一遍
	}
	return nil
}

// addCase writes c as a new case at the end of file and shows it.
func (a *app) addCase(file string, c suite.Case) error {
	if !a.casesWritable() {
		return errors.New(msgCasesReadOnly())
	}
	text, err := suite.MarshalCase(c)
	if err != nil {
		return err
	}
	s := a.newSuite(file)
	for _, o := range a.lib.Suites {
		if strings.EqualFold(fileOf(o), file) { // macOS、Windows 的文件名不分大小写
			s = o
		}
	}
	next, err := s.WithCase(len(s.Cases), text)
	if err != nil {
		return err
	}
	if err := a.writeSuite(s, next); err != nil {
		return err
	}
	// 这个文件里正写着的新用例往后让一位。
	at := len(s.Cases)
	if d := a.cases.drafts[caseKey(fileOf(s), at)]; d != nil {
		delete(a.cases.drafts, caseKey(fileOf(s), at))
		a.putDraft(caseKey(fileOf(s), at+1), d)
	}
	a.showCase(c.ID)
	return nil
}

// saveCase writes the draft shown to its file.
func (a *app) saveCase() {
	key := a.caseSelection()
	s, i, ok := a.caseAt(key)
	if !ok {
		return
	}
	d, err := a.draftOf(key)
	if err != nil || d.err != "" || !d.dirty() {
		return
	}
	if a.running {
		a.cases.err = msgCaseWhileRunning()
		return
	}
	if err := a.writeSuite(s, d.next); err != nil {
		a.cases.err = err.Error()
		return
	}
	a.cases.err = ""
	delete(a.cases.drafts, key)
	if i < len(s.Cases) {
		old, now := s.Cases[i].ID, d.next.Cases[i].ID
		a.dropCaseResults(old)
		a.renameInPlans(old, now)
	}
}

// deleteCase takes the case key names out of its file.
func (a *app) deleteCase(key string) {
	s, i, ok := a.caseAt(key)
	if !ok || i >= len(s.Cases) {
		return
	}
	if a.running {
		a.cases.err = msgCaseWhileRunning()
		return
	}
	next, err := s.WithoutCase(i)
	if err == nil {
		err = a.writeSuite(s, next)
	}
	if err != nil {
		a.cases.err = err.Error()
		return
	}
	a.cases.err = ""
	a.dropCaseResults(s.Cases[i].ID)
	// 后面几条往前挪了一位，没存的修改跟着挪。
	file := fileOf(s)
	delete(a.cases.drafts, key)
	for j := i + 1; j <= len(s.Cases); j++ {
		if d := a.cases.drafts[caseKey(file, j)]; d != nil {
			delete(a.cases.drafts, caseKey(file, j))
			a.putDraft(caseKey(file, j-1), d)
		}
	}
	if i > 0 && i >= len(next.Cases) {
		a.cases.sel = caseKey(file, i-1)
	}
}

// discardCase drops the edits of the case shown.
func (a *app) discardCase() {
	delete(a.cases.drafts, a.cases.sel)
	a.cases.err = ""
}

// dropCaseResults forgets what the last run said of case id.
func (a *app) dropCaseResults(id string) {
	a.dropResults(func(k cellKey) bool { return k.CaseID == id })
	a.pick = planPick{}
}

// dropResults forgets what the last run said of the cells old names: 那是改之前
// 的用例、环境跑出来的，留在矩阵上就是拿旧结论说新的。
func (a *app) dropResults(old func(cellKey) bool) {
	if a.selectedCell != nil && old(*a.selectedCell) {
		a.selectedCell, a.selectedSeg = nil, nil
	}
	a.runs = slices.DeleteFunc(slices.Clone(a.runs), func(cr engine.CaseRun) bool { return old(runCell(cr)) })
	n := len(a.cells)
	maps.DeleteFunc(a.cells, func(k cellKey, _ cellState) bool { return old(k) })
	if len(a.cells) != n {
		a.summary = engine.Summarize(a.runs)
	}
}

// renameInPlans makes the plans that list case old list now: 不改的话，改个 ID
// 就让计划悄悄少跑一条。
func (a *app) renameInPlans(old, now string) {
	if old == now || !slices.ContainsFunc(a.lib.Plans, func(p plan.Plan) bool { return slices.Contains(p.Cases, old) }) {
		return
	}
	ps := slices.Clone(a.lib.Plans)
	for i := range ps {
		ps[i].Cases = slices.Clone(ps[i].Cases)
		for j, id := range ps[i].Cases {
			if id == old {
				ps[i].Cases[j] = now
			}
		}
	}
	if !a.savePlans(ps) {
		a.cases.err = a.plans.saveErr
	}
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

func caseLabel(c suite.Case) string {
	switch {
	case c.Name != "":
		return c.Name
	case c.ID != "":
		return c.ID
	}
	return msgNewCaseName()
}

// caseTitle is the page's title: the case shown.
func (a *app) caseTitle() string {
	key := a.caseSelection()
	if key == "" {
		return sectionLabel("cases")
	}
	if d := a.cases.drafts[key]; d != nil {
		return caseLabel(d.shown)
	}
	s, i, _ := a.caseAt(key)
	return caseLabel(s.Cases[i])
}

// caseList is the 用例 页's half of the sidebar: one group per file, its +
// making a case in that file.
func (a *app) caseList(c *ui.Context) {
	sel := a.caseSelection()
	add, added := "", false
	a.listSidebar(c, &sel, func() {
		group := func(file, title, label string, cases []suite.Case) {
			if !a.casesWritable() {
				label = ""
			}
			if a.listGroup(c, title, label, func() {
				for i := 0; i <= len(cases); i++ {
					key := caseKey(file, i)
					d := a.cases.drafts[key]
					if i == len(cases) && d == nil {
						continue
					}
					name := ""
					if d != nil {
						name = caseLabel(d.shown)
					} else {
						name = caseLabel(cases[i])
					}
					it := ui.SidebarItem(c, key, nil, name)
					if d != nil && d.dirty() {
						it.Children(func() { unsavedDot(c) })
					}
				}
			}) {
				add, added = file, true
			}
		}
		if a.lib == nil || len(a.lib.Suites) == 0 {
			group("cases.yaml", "cases.yaml", msgNewCase(), nil)
			return
		}
		for _, s := range a.lib.Suites {
			group(fileOf(s), fileOf(s), msgNewCaseIn(fileOf(s)), s.Cases)
		}
	})
	if added {
		a.newCase(add)
		return
	}
	a.selectCase(sel)
}

// casesPage is the 用例 page.
func (a *app) casesPage(c *ui.Context) {
	key := a.caseSelection()
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Padding(0, pagePad, pagePad, 0).Gap(10).Children(func() {
		if key == "" {
			a.noCasesHero(c)
			return
		}
		t := c.Theme()
		s, i, _ := a.caseAt(key)
		d, err := a.draftOf(key)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, fileOf(s)).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0).Tooltip(s.Path)
			ui.Spacer(c)
			if i < len(s.Cases) && widget.Button(c.Key("case-delete"), a.t(), msgDeleteCase()).Disabled(!a.casesWritable()).Clicked() {
				a.askDelete(msgDeleteCaseAsk(caseLabel(s.Cases[i])), msgDeleteCaseDetail(fileOf(s)), func() { a.deleteCase(key) })
			}
			if d != nil && d.dirty() && widget.Button(c.Key("case-discard"), a.t(), msgDiscardCase()).Clicked() {
				a.discardCase()
				return
			}
			if widget.PrimaryButton(c.Key("case-save"), a.t(), msgSaveCase()).
				Disabled(d == nil || !d.dirty() || d.err != "" || !a.casesWritable()).Clicked() {
				a.saveCase()
			}
		})
		if a.cases.err != "" {
			ui.Text(c, a.cases.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
		if err != nil {
			ui.Text(c, err.Error()).TextColor(t.Danger).Wrap()
			a.caseSteps(c, s.Cases[i])
			return
		}
		if a.cases.split == 0 {
			a.cases.split = 340
		}
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).FillWidth().Children(func() {
			ui.Split(c, &a.cases.split, func() {
				ui.Scroll(c).Fill().Children(func() {
					ui.Column(c).Gap(8).Padding(0, 10, 0, 0).Children(func() {
						if d.err != "" {
							ui.Text(c, msgCaseOutOfSync()).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
						}
						a.caseSteps(c, d.shown)
					})
				})
			}, func() {
				ui.Column(c).Fill().Gap(6).Padding(0, 0, 0, 10).Children(func() {
					widget.TextArea(c.Key("case-yaml-"+key), a.t(), &d.text).Grow(1).FillWidth().MinHeight(0).Label("YAML").Font("monospace")
					if d.err != "" {
						ui.Text(c, d.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
					} else if d.warn != "" {
						ui.Text(c, d.warn).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
					}
				})
			}).Grow(1)
		})
	})
}

// noCasesHero invites the first case.
func (a *app) noCasesHero(c *ui.Context) {
	ui.Column(c).FillWidth().PaddingY(24).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, msgNoCasesYet())
		if widget.PrimaryButton(c.Key("hero-new-case"), a.t(), msgNewCase()).Disabled(!a.casesWritable()).Clicked() {
			a.newCase("")
		}
		ui.Text(c, msgOrSaveFromWorkbench()).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted)
	})
}

// caseSteps draws what cs does, one card a step.
func (a *app) caseSteps(c *ui.Context, cs suite.Case) {
	t := c.Theme()
	line := func(label, text string) {
		if text == "" {
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Text(c, label).Width(40).Shrink(0).TextColor(t.TextMuted)
			ui.Text(c, text).Grow(1).MinWidth(0).Wrap()
		})
	}
	if cs.Description != "" {
		ui.Text(c, cs.Description).TextColor(t.TextMuted).Wrap()
	}
	for i, st := range cs.Steps {
		a.card(c, ui.Column(c).Gap(6).Padding(10)).Children(func() {
			ui.Text(c, strings.TrimSuffix(fmt.Sprintf("步骤 %d · %s", i+1, st.Name), " · ")).Bold().Wrap()
			line("发布", st.Publish.Topic)
			line("内容", st.Publish.Payload)
			line("等待", waitText(st.Wait))
			for j, as := range st.Assertions {
				label := ""
				if j == 0 {
					label = "检查"
				}
				line(label, assertionText(as))
			}
		})
	}
}

func waitText(w suite.Wait) string {
	s := w.Topic
	if w.Mode == "correlation" {
		s = "按关联数据对上的回包"
	}
	for _, m := range w.Match {
		s += "，且 " + assertionText(m)
	}
	if w.TimeoutMS != nil {
		s += fmt.Sprintf("，最多 %d ms", *w.TimeoutMS)
	}
	if w.ExpectNone {
		s += "，期间不该收到"
	}
	return s
}

func assertionText(as assert.Assertion) string {
	switch as.Kind {
	case assert.Equals:
		return as.Path + " 等于 " + as.Expected
	case assert.Exists:
		return as.Path + " 存在"
	case assert.IsType:
		return as.Path + " 类型是 " + as.Expected
	case assert.Matches:
		return as.Path + " 匹配 " + as.Expected
	case assert.Length:
		return as.Path + " 长度是 " + as.Expected
	case assert.InRange:
		lo, hi := "", ""
		if as.Min != nil {
			lo = fmt.Sprintf(" 不小于 %v", *as.Min)
		}
		if as.Max != nil {
			hi = fmt.Sprintf(" 不大于 %v", *as.Max)
		}
		return as.Path + lo + hi
	}
	return as.Path + " " + string(as.Kind) + " " + as.Expected
}
