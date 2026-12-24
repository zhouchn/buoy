package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/session"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// 工作台「存成用例」：选中的那条发布和它的回包，变成一条用例的一步——发布这一条、
// 等那个主题、检查勾选的字段——写进 suites 里的文件。
// ---------------------------------------------------------------------------

func msgSaveAsCase() string      { return "存成用例" }
func msgSaveCaseAndOpen() string { return "保存并打开" }
func msgPickCaseFile() string    { return "选已有的文件" }
func msgPickFields() string {
	return "勾上要检查的字段，跑的时候值必须一样；都不勾就只检查收到回包"
}
func msgSameTopicReply() string {
	return "回包和发布是同一个主题：跑的时候会先等到自己发的那条。存完请在 YAML 里用 wait.match 写明等哪一条"
}

// wireCase is the 「存成用例」 panel: the pair it saves, and what is filled in.
type wireCase struct {
	sent, got  session.Record
	name, file string
	step       suite.Step
	fields     []assert.Field
	picked     []bool
	err        string
}

// startWireCase opens the panel on sent and its reply got.
func (a *app) startWireCase(sent, got session.Record) *wireCase {
	w := &wireCase{sent: sent, got: got, name: sent.Topic, file: "cases.yaml"}
	if len(a.lib.Suites) > 0 {
		w.file = fileOf(a.lib.Suites[0])
	}
	pub := suite.Publish{Topic: sent.Topic, QoS: sent.QoS, Retain: sent.Retain}
	pub.Payload, pub.Codec = payloadText(a.lib.Cfg.CodecFor(sent.Topic), sent.Raw)
	wait := suite.Wait{Mode: "subscribe", Topic: got.Topic}
	var body any
	body, wait.Codec = replyBody(a.lib.Cfg.CodecFor(got.Topic), got.Raw)
	w.step = suite.Step{Name: "发布 " + sent.Topic, Publish: pub, Wait: wait}
	if len(got.Raw) > 0 {
		w.fields = assert.Fields(body)
	}
	w.picked = make([]bool, len(w.fields))
	return w
}

// payloadText is raw as a step's payload, and the codec that turns it back
// into raw: "" when the topic's own rule (or none) already does.
func payloadText(rule string, raw []byte) (text, name string) {
	switch {
	case rule == "" && utf8.Valid(raw), rule == "json" && json.Valid(raw):
		return string(raw), ""
	case rule != "" && rule != "json":
		if s, ok := decodeText(rule, raw); ok {
			return s, ""
		}
	}
	name = "hex"
	if utf8.Valid(raw) {
		name = "text"
	}
	text, _ = decodeText(name, raw)
	return text, name
}

func decodeText(name string, raw []byte) (string, bool) {
	c, err := codec.Get(name)
	if err != nil {
		return "", false
	}
	v, err := c.Decode(raw)
	s, ok := v.(string)
	return s, ok && err == nil
}

// replyBody is what a wait step reads raw as, and the codec it has to name
// for that: 不写的话按主题的规则、没有规则按 JSON；解不出来的消息，步骤认领不了，
// 会一直等到超时。
func replyBody(rule string, raw []byte) (body any, name string) {
	if rule == "" {
		rule = "json"
	}
	for _, n := range []string{rule, "text", "hex"} {
		c, err := codec.Get(n)
		if err != nil {
			continue
		}
		if v, err := c.Decode(raw); err == nil {
			if n == rule {
				n = ""
			}
			return v, n
		}
	}
	return nil, ""
}

// caseFile is what was typed as a file name: a name in suites/, .yaml added.
func caseFile(s string) (string, error) {
	s = strings.TrimSpace(s)
	if filepath.Ext(s) == "" && s != "" {
		s += ".yaml"
	}
	if strings.ContainsAny(s, `/\:#`) || strings.HasPrefix(s, ".") || filepath.Ext(s) != ".yaml" {
		return "", errors.New(msgBadCaseFile())
	}
	return s, nil
}

// saveWireCase writes the panel's case and shows it on the 用例 page.
func (a *app) saveWireCase(m *connSession) {
	w := m.wire
	file, err := caseFile(w.file)
	if err == nil {
		step := w.step
		for i, f := range w.fields {
			if w.picked[i] {
				step.Assertions = append(step.Assertions, assert.Assertion{Path: f.Path, Kind: assert.Equals, Expected: f.Value})
			}
		}
		err = a.addCase(file, suite.Case{ID: a.newCaseID(), Name: strings.TrimSpace(w.name), Steps: []suite.Step{step}})
	}
	if err != nil {
		w.err = err.Error()
		return
	}
	m.wire = nil
}

// saveCasePanel is the panel, where the message's detail was.
func (a *app) saveCasePanel(c *ui.Context, m *connSession) {
	t := c.Theme()
	w := m.wire
	meta := a.t().Text.Meta
	a.card(c, ui.Column(c).Gap(8).Padding(10).Grow(1).MinHeight(0)).Children(func() {
		ui.Text(c, msgSaveAsCase()).FontSize(a.t().Text.Title).Bold().Shrink(0)
		ui.Textf(c, "发布 %s → 等待 %s", w.sent.Topic, w.got.Topic).FontSize(meta).TextColor(t.TextMuted).Wrap().Shrink(0)
		if w.sent.Topic == w.got.Topic {
			ui.Text(c, msgSameTopicReply()).FontSize(meta).TextColor(t.Warning).Wrap().Shrink(0)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			label := func(s string) { ui.Text(c, s).TextColor(t.TextMuted).SingleLine().Shrink(0) }
			label("用例名")
			widget.TextInput(c.Key("wire-name"), a.t(), &w.name).Grow(1).MinWidth(0).Label("用例名")
			label("存到")
			var items []widget.MenuItem
			for _, s := range a.lib.Suites {
				f := fileOf(s)
				items = append(items, widget.MenuItem{Key: f, Label: f, Checked: f == w.file, Do: func() { w.file = f }})
			}
			widget.ComboInput(c, a.t(), &a.dropdownState, "wire-file", &w.file,
				widget.MenuSpec{Title: msgPickCaseFile(), KeyPrefix: "wire-file-", Items: items}).Label("存到")
		})
		if len(w.fields) > 0 {
			ui.Text(c, msgPickFields()).FontSize(meta).TextColor(t.TextMuted).Wrap().Shrink(0)
		}
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				for i, f := range w.fields {
					ui.Checkbox(c.Key("wire-field-"+f.Path), &w.picked[i], f.Path+" = "+oneLineOf(f.Value))
				}
			})
		})
		if w.err != "" {
			ui.Text(c, w.err).FontSize(meta).TextColor(t.Danger).Wrap().Shrink(0)
		}
		ui.Row(c).Gap(8).Shrink(0).Children(func() {
			if widget.PrimaryButton(c.Key("wire-save"), a.t(), msgSaveCaseAndOpen()).Clicked() {
				a.saveWireCase(m)
			}
			if widget.Button(c.Key("wire-cancel"), a.t(), "取消").Clicked() {
				m.wire = nil
			}
		})
	})
}

// oneLineOf is s short enough for one line of the list.
func oneLineOf(s string) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return string(r)
}
