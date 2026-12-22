package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/session"
	"github.com/morn/buoy/core/topic"
	"github.com/morn/buoy/desktop/widget"
)

// 主题格式：一个主题的负载是什么格式，按配置里的 topicFormats 规则（先匹配
// 的生效）。消息流按它解码显示，发送框按它编码，用例和 CLI 读的是同一份。
// 这里是工作台那一半：规则怎么用、怎么从发送框里改。

func msgFormatAsWritten() string         { return "原样" }
func msgFormatByRule(name string) string { return "按规则 · " + name }
func msgFormatAuto() string              { return "自动" }
func msgFormatSetDefault(filter string) string {
	return "设为 " + filter + " 的默认"
}
func msgFormatDropRule(filter string) string { return "删除规则 " + filter }
func msgFormatFromRule(filter string) string { return "来自规则 " + filter }
func msgFormatRuleTag() string               { return "规则" }

// formatLabel is how a codec is named in a picker.
func formatLabel(name string) string {
	switch name {
	case "text":
		return "文本"
	case "hex":
		return "Hex"
	case "base64":
		return "Base64"
	case "json":
		return "JSON"
	}
	return name
}

// rules are the topic format rules in force: none without a data directory.
func (a *app) rules() *config.Config {
	if a.lib == nil {
		return nil
	}
	return a.lib.Cfg
}

// topicCodec is the codec a topic's payloads are shown in: its rule's, or
// nil (auto) when no rule matches. 规则里的名字装载时校验过，取不到只可能
// 是配置被换掉的一瞬间，退回自动。
func (a *app) topicCodec(t string) codec.Codec {
	name := a.rules().CodecFor(t)
	if name == "" {
		return nil
	}
	c, err := codec.Get(name)
	if err != nil {
		return nil
	}
	return c
}

// attachDecoder makes st show each message by its topic's rule.
func (a *app) attachDecoder(st *session.Stream) { st.SetDecoder(a.topicCodec) }

// saveTopicFormats saves fs as the rules and shows every stream's messages
// by them again.
func (a *app) saveTopicFormats(fs []config.TopicFormat) error {
	cfg := a.lib.Cfg.Clone()
	cfg.TopicFormats = fs
	if err := a.saveEnvs(cfg); err != nil {
		return err
	}
	for _, s := range a.conn.sessions {
		if s.stream != nil {
			s.stream.Redecode()
		}
		s.fullOf = nil // 详情全文按新规则重算
	}
	return nil
}

// withTopicDefault is fs with t's payloads in codec name: the rule that
// matches t changed, or else a rule for exactly t put first — 放在最前面，
// 后面更宽的规则（如 #）才抢不走它。fs itself is not changed.
func withTopicDefault(fs []config.TopicFormat, t, name string) []config.TopicFormat {
	out := slices.Clone(fs)
	for i, f := range out {
		if topic.Match(f.Topic, t) {
			out[i].Codec = name
			return out
		}
	}
	return append([]config.TopicFormat{{Topic: t, Codec: name}}, out...)
}

// withoutTopicFormat is fs without the rule for filter.
func withoutTopicFormat(fs []config.TopicFormat, filter string) []config.TopicFormat {
	return slices.DeleteFunc(slices.Clone(fs), func(f config.TopicFormat) bool { return f.Topic == filter })
}

// pubFormatState is what the composer encodes with.
type pubFormatState struct {
	codec  string             // "" 原样发送
	rule   config.TopicFormat // the rule that matched the topic, if any
	ruled  bool               // a rule matched
	chosen bool               // codec was picked in the composer, not by the rule
}

// pubFormat is the composer's format for its topic: the one picked for this
// topic, else the topic's rule, else as written.
func (a *app) pubFormat(s *connSession) pubFormatState {
	t := strings.TrimSpace(s.pubTopic)
	var st pubFormatState
	st.rule, st.ruled = a.rules().FormatFor(t)
	st.codec = st.rule.Codec
	if s.pubFormat != "" && s.pubFormatFor == t {
		st.codec, st.chosen = s.pubFormat, true
	}
	return st
}

// choosePubFormat picks name for the composer's current topic; "" goes back
// to the rule.
func (s *connSession) choosePubFormat(name string) {
	s.pubFormat, s.pubFormatFor = name, strings.TrimSpace(s.pubTopic)
}

// encodePub is the composer's body as the bytes to send.
func (a *app) encodePub(s *connSession) ([]byte, error) {
	name := a.pubFormat(s).codec
	if name == "" {
		return []byte(s.pubBody), nil
	}
	c, err := codec.Get(name)
	if err != nil {
		return nil, err
	}
	return c.Encode(s.pubBody)
}

// pubFormatChip is the composer's format menu: the topic's rule first, the
// codecs, then making the choice the topic's rule — or dropping the rule.
// 收起时写当前格式，规则给的后面带个「规则」：一眼看得出为什么是它。
func (a *app) pubFormatChip(c *ui.Context, s *connSession) {
	const key = "mk-pub-fmt"
	f := a.pubFormat(s)
	label := msgFormatAsWritten()
	if f.codec != "" {
		label = formatLabel(f.codec)
	}
	b := widget.ChipButton(c.Key(key), a.t(), label)
	b.Children(func() {
		ui.Text(c, label).FontSize(a.t().Text.Meta).SingleLine()
		if f.ruled && !f.chosen {
			ui.Text(c, msgFormatRuleTag()).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted).SingleLine()
		}
		ui.Icon(c, widget.ChevronIcon).Size(10, 10)
	})
	first := msgFormatAsWritten()
	if f.ruled {
		first = msgFormatByRule(formatLabel(f.rule.Codec))
	}
	items := []widget.MenuItem{{Key: "rule", Label: first, Checked: !f.chosen, Do: func() { s.choosePubFormat("") }}}
	for i, name := range codec.Names() {
		items = append(items, widget.MenuItem{Key: name, Label: formatLabel(name), SepAbove: i == 0,
			Checked: f.chosen && f.codec == name, Do: func() { s.choosePubFormat(name) }})
	}
	if a.rules() != nil {
		t := strings.TrimSpace(s.pubTopic)
		if f.chosen && t != "" {
			target := t
			if f.ruled {
				target = f.rule.Topic
			}
			items = append(items, widget.MenuItem{Key: "set-default", Label: msgFormatSetDefault(target), SepAbove: true, Do: func() {
				a.applyTopicFormats(s, withTopicDefault(a.lib.Cfg.TopicFormats, t, f.codec))
			}})
		} else if f.ruled {
			items = append(items, widget.MenuItem{Key: "drop-rule", Label: msgFormatDropRule(f.rule.Topic), SepAbove: true, Danger: true, Do: func() {
				a.applyTopicFormats(s, withoutTopicFormat(a.lib.Cfg.TopicFormats, f.rule.Topic))
			}})
		}
	}
	widget.MenuButton(c, a.t(), &a.dropdownState, key, b, widget.MenuSpec{Title: "格式", KeyPrefix: key + "-item-", Items: items})
}

// applyTopicFormats saves fs from the composer's menu; the choice is then
// the rule's, so it lapses. 存不下来（如配置校验不过）写在发送框上面那行提示里。
func (a *app) applyTopicFormats(s *connSession, fs []config.TopicFormat) {
	if err := a.saveTopicFormats(fs); err != nil {
		s.note = err.Error()
		return
	}
	s.choosePubFormat("")
}

// viewAsChip is the detail's 显示为 menu: the topic's rule (or auto), then
// every codec. 只管选中的这一条。
func (a *app) viewAsChip(c *ui.Context, s *connSession, t string) {
	const key = "mk-view-as"
	first := msgFormatAuto()
	if name := a.rules().CodecFor(t); name != "" {
		first = msgFormatByRule(formatLabel(name))
	}
	label := first
	if s.viewAs != "" {
		label = formatLabel(s.viewAs)
	}
	b := widget.ChipButton(c.Key(key), a.t(), label)
	b.Children(func() {
		ui.Text(c, label).FontSize(a.t().Text.Meta).SingleLine()
		ui.Icon(c, widget.ChevronIcon).Size(10, 10)
	})
	items := []widget.MenuItem{{Key: "rule", Label: first, Checked: s.viewAs == "", Do: func() { s.viewAs = "" }}}
	for i, name := range codec.Names() {
		items = append(items, widget.MenuItem{Key: name, Label: formatLabel(name), SepAbove: i == 0,
			Checked: s.viewAs == name, Do: func() { s.viewAs = name }})
	}
	widget.MenuButton(c, a.t(), &a.dropdownState, key, b, widget.MenuSpec{Title: "显示为", KeyPrefix: key + "-item-", Items: items})
}

// fullView is msg's detail text as s.viewAs says, and why that codec could
// not decode it ("" when it could).
func (a *app) fullView(s *connSession, msg session.Record) (text, decodeErr string) {
	if s.viewAs == "" {
		return s.stream.Full(msg.Seq), msg.View.Err
	}
	c, err := codec.Get(s.viewAs)
	if err != nil {
		return s.stream.Full(msg.Seq), err.Error()
	}
	return message.Full(msg.Raw, c), message.Render(msg.Raw, c).Err
}

// viewSource says where the detail's format comes from when it is the
// topic's rule: 来自规则 dev/+/cmd.
func (a *app) viewSource(s *connSession, t string) string {
	if s.viewAs != "" {
		return ""
	}
	if f, ok := a.rules().FormatFor(t); ok {
		return msgFormatFromRule(f.Topic)
	}
	return ""
}
