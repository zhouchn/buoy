package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgClearedV5(n int) string {
	return fmt.Sprintf("切到 3.1.1，已清掉 %d 项 MQTT 5 字段", n)
}
func msgBadNumber(label string) string {
	return fmt.Sprintf("%s 要是不小于 0 的整数，或者留空", label)
}
func msgTemplateHint() string { return "可写 {{params.x}}" }
func msgCertPathNote() string { return "证书和私钥写绝对路径，或 ~/ 开头" }

// msgDefault is the faint text in an input left empty: what it then is.
// 一律写在框里、一律「默认 …」：框里的淡字本来就是「不填会怎样」，不用再说
// 「留空」。是数就空一格（默认 30），是一种效果就连着写（默认不过期）。单位
// 不在这里，在框后（formRows.number）——填了值也要看单位。
func msgDefault(v string) string {
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		return "默认 " + v
	}
	return "默认" + v
}

// ---------------------------------------------------------------------------
// The connect params form, shared by the environment drawer and the 工作台
// (统一连接参数结构 spec §5.7): one config.ConnectParams, one form.
// ---------------------------------------------------------------------------

func msgTLSDroppedOnSave() string {
	return "换成不加密的传输，保存时会丢掉上面填的 TLS 设置"
}
func msgPathDroppedOnSave() string {
	return "换成非 WebSocket 的传输，保存时会丢掉 WebSocket 路径"
}

// connTransports are the transports the form offers, by index.
var connTransports = []string{config.TransportMQTT, config.TransportMQTTS, config.TransportWS, config.TransportWSS}

// connDefaultPorts are the usual ports of connTransports, by index.
var connDefaultPorts = []string{"1883", "8883", "8083", "8084"}

// connDraft is config.ConnectParams as the form holds it: numbers as typed,
// so a half-typed one is kept until saving says what is wrong with it;
// "" is the default. Fields MQTT 5 alone has are kept while the protocol is
// 3.1.1 — switching back and forth must not lose them — and cleared on
// apply (ClearV5).
type connDraft struct {
	transport, protocol int // indexes into connTransports, envProtocols
	host, port, path    string
	clientID, username  string
	cred                string // 旧凭据别名：表单不显示，原样带回

	caFile, certFile, keyFile string
	insecure                  bool

	keepAlive                                    string
	clean                                        bool
	expiry, receiveMax, maxPacket, topicAliasMax string
	reqResponse, reqProblem                      bool

	willTopic, willPayload   string
	willQoS                  int
	willRetain               bool
	willDelay, willExpiry    string
	willContentType          string
	willResponse, willCorrel string
	willUTF8                 bool

	userProps string // 每行一个 key=value
}

// draftOfConnect is the form for p.
func draftOfConnect(p config.ConnectParams) connDraft {
	num := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	d := connDraft{
		host: p.Host, path: p.Path, clientID: p.ClientID, username: p.Username, cred: p.CredentialRef,
		clean: p.CleanStart(), reqProblem: true,
	}
	for i, t := range connTransports {
		if t == p.EffectiveTransport() {
			d.transport = i
		}
	}
	d.protocol = 1
	for i, v := range envProtocols {
		if v == p.Protocol {
			d.protocol = i
		}
	}
	d.port = num(p.Port)
	if t := p.TLS; t != nil {
		d.caFile, d.certFile, d.keyFile, d.insecure = t.CAFile, t.CertFile, t.KeyFile, t.Insecure
	}
	if s := p.Session; s != nil {
		d.keepAlive = num(s.KeepAliveSec)
		d.expiry, d.receiveMax = num(s.ExpirySec), num(s.ReceiveMax)
		d.maxPacket, d.topicAliasMax = num(s.MaxPacketSize), num(s.TopicAliasMax)
		d.reqResponse = s.RequestResponseInfo
		if s.RequestProblemInfo != nil {
			d.reqProblem = *s.RequestProblemInfo
		}
	}
	if w := p.Will; w != nil {
		d.willTopic, d.willPayload, d.willQoS, d.willRetain = w.Topic, w.Payload, int(w.QoS), w.Retain
		d.willDelay, d.willExpiry = num(w.DelaySec), num(w.ExpirySec)
		d.willContentType, d.willResponse, d.willCorrel, d.willUTF8 = w.ContentType, w.ResponseTopic, w.CorrelationData, w.PayloadUTF8
	}
	if p.V5 != nil {
		var lines []string
		for _, kv := range p.V5.UserProperties {
			lines = append(lines, kv.Key+"="+kv.Value)
		}
		d.userProps = strings.Join(lines, "\n")
	}
	return d
}

// draftOfEndpoint is the form for ep's address: transport, host, port,
// path and how the broker is verified.
func draftOfEndpoint(ep config.Endpoint) connDraft {
	p := config.ConnectParams{Transport: ep.Transport, Host: ep.Host, Port: ep.Port, Path: ep.Path, Protocol: "3.1.1"}
	if ep.TLS != nil {
		p.TLS = &config.TLSParams{CAFile: ep.TLS.CAFile, Insecure: ep.TLS.Insecure}
	}
	d := draftOfConnect(p)
	if ep.Host == "" {
		d.port = connDefaultPorts[d.transport]
	}
	return d
}

// endpoint is ep with d's address: the address checked as a concrete one
// (an endpoint never reads a parameter).
func (d connDraft) endpoint(ep config.Endpoint) (config.Endpoint, error) {
	d.protocol, d.clientID, d.username, d.cred = 0, "", "", "" // 0 是 3.1.1：没有 v5 字段可校验
	d.certFile, d.keyFile = "", ""
	d.keepAlive, d.clean, d.expiry, d.receiveMax, d.maxPacket, d.topicAliasMax = "", true, "", "", "", ""
	d.reqResponse, d.reqProblem = false, true
	d.willTopic, d.willPayload, d.userProps = "", "", ""
	p, _, err := d.apply(formConcrete)
	if err != nil {
		return ep, err
	}
	ep.Transport, ep.Host, ep.Port, ep.Path, ep.TLS = p.Transport, p.Host, p.Port, p.Path, nil
	if t := p.TLS; t != nil && (t.CAFile != "" || t.Insecure) {
		ep.TLS = &config.ServerTLS{CAFile: t.CAFile, Insecure: t.Insecure}
	}
	return ep, nil
}

// draftOfClient is the form for cl's identity: protocol, client ID, user
// name, certificate pair, session, will and MQTT 5 properties.
func draftOfClient(cl config.Client) connDraft {
	p := config.ConnectParams{Transport: config.TransportMQTTS, Host: "x", Port: 1, Protocol: cl.Protocol,
		ClientID: cl.ClientID, Username: cl.Username, Session: cl.Session, Will: cl.Will, V5: cl.V5}
	if p.Protocol == "" {
		p.Protocol = "5"
	}
	if cl.TLS != nil {
		p.TLS = &config.TLSParams{CertFile: cl.TLS.CertFile, KeyFile: cl.TLS.KeyFile}
	}
	d := draftOfConnect(p)
	d.host, d.port = "", ""
	return d
}

// client is cl with d's identity, and how many MQTT 5 fields were cleared
// because the protocol is 3.1.1.
func (d connDraft) client(cl config.Client) (config.Client, int, error) {
	for i, t := range connTransports {
		if t == config.TransportMQTTS {
			d.transport = i
		}
	}
	d.host, d.port, d.path, d.caFile, d.insecure, d.cred = "x", "1", "", "", false, ""
	p, cleared, err := d.apply(formTemplates)
	if err != nil {
		return cl, 0, err
	}
	cl.Protocol, cl.ClientID, cl.Username = p.Protocol, p.ClientID, p.Username
	cl.Session, cl.Will, cl.V5, cl.TLS = p.Session, p.Will, p.V5, nil
	if t := p.TLS; t != nil && (t.CertFile != "" || t.KeyFile != "") {
		cl.TLS = &config.ClientTLS{CertFile: t.CertFile, KeyFile: t.KeyFile}
	}
	return cl, cleared, nil
}

// apply is d as config.ConnectParams, how many MQTT 5 fields were cleared
// because the protocol is 3.1.1, or a fieldError naming what cannot be
// taken — by its YAML path (config.FieldError's), the key the form outlines.
// mode formConcrete checks it as a saved connection: no field may read a
// parameter.
func (d connDraft) apply(mode connFormMode) (config.ConnectParams, int, error) {
	if strings.TrimSpace(d.host) == "" {
		return config.ConnectParams{}, 0, fieldError{"host", msgHostRequired()}
	}
	port, err := strconv.Atoi(strings.TrimSpace(d.port))
	if err != nil || port < 1 || port > 65535 {
		return config.ConnectParams{}, 0, fieldError{"port", msgBadPort()}
	}
	var bad *fieldError
	num := func(field, label, s string) int {
		s = strings.TrimSpace(s)
		if s == "" || bad != nil {
			return 0
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			bad = &fieldError{field, msgBadNumber(label)}
			return 0
		}
		return n
	}
	p := config.ConnectParams{
		Host: strings.TrimSpace(d.host), Port: port,
		Protocol:      envProtocols[d.protocol],
		ClientID:      strings.TrimSpace(d.clientID),
		Username:      strings.TrimSpace(d.username),
		CredentialRef: strings.TrimSpace(d.cred),
	}
	if t := connTransports[d.transport]; t != config.TransportMQTT {
		p.Transport = t
	}
	if p.IsWS() {
		p.Path = strings.TrimSpace(d.path)
	}
	if tls := (config.TLSParams{CAFile: strings.TrimSpace(d.caFile), CertFile: strings.TrimSpace(d.certFile),
		KeyFile: strings.TrimSpace(d.keyFile), Insecure: d.insecure}); p.Secure() && tls != (config.TLSParams{}) {
		p.TLS = &tls
	}

	s := config.SessionParams{
		KeepAliveSec:        num("session.keepAliveSec", "Keep Alive", d.keepAlive),
		ExpirySec:           num("session.expirySec", "Session Expiry", d.expiry),
		ReceiveMax:          num("session.receiveMax", "Receive Max", d.receiveMax),
		MaxPacketSize:       num("session.maxPacketSize", "Max Packet", d.maxPacket),
		TopicAliasMax:       num("session.topicAliasMax", "Topic Alias Max", d.topicAliasMax),
		RequestResponseInfo: d.reqResponse,
	}
	if !d.clean {
		f := false
		s.Clean = &f
	}
	if !d.reqProblem {
		f := false
		s.RequestProblemInfo = &f
	}
	if s != (config.SessionParams{}) {
		p.Session = &s
	}

	w := config.WillParams{
		Topic: strings.TrimSpace(d.willTopic), Payload: d.willPayload, QoS: byte(d.willQoS), Retain: d.willRetain,
		DelaySec:    num("will.delaySec", "Will Delay", d.willDelay),
		ExpirySec:   num("will.expirySec", "消息过期", d.willExpiry),
		ContentType: strings.TrimSpace(d.willContentType), ResponseTopic: strings.TrimSpace(d.willResponse),
		CorrelationData: d.willCorrel, PayloadUTF8: d.willUTF8,
	}
	// 「留空 = 不设遗嘱」：主题和内容都空就是没有遗嘱，QoS、retain 这些选择器
	// 上的值不算。写了内容却没写主题，留给校验报错，不悄悄丢掉内容。
	if w.Topic != "" || w.Payload != "" {
		p.Will = &w
	}
	if bad != nil {
		return config.ConnectParams{}, 0, *bad
	}

	var props []config.KV
	for _, line := range strings.Split(d.userProps, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		props = append(props, config.KV{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
	}
	if len(props) > 0 {
		p.V5 = &config.V5Params{UserProperties: props}
	}

	cleared := 0
	if p.Protocol == "3.1.1" {
		p, cleared = p.ClearV5()
	}
	// 连接的每个字段都是具体值：模板错在表单这里就拦下、描红，不等存盘。
	if err := p.Validate(mode == formConcrete); err != nil {
		var fe *config.FieldError
		if errors.As(err, &fe) {
			return config.ConnectParams{}, 0, fieldError{fe.Field, fe.Msg}
		}
		return config.ConnectParams{}, 0, fieldError{"", err.Error()}
	}
	return p, cleared, nil
}

// errOn reports whether the error about errField is about the input keyed
// field. An input with no key is never it: with no error errField is "" too,
// and "" == "" outlined every unkeyed input red (review I3).
func errOn(errField, field string) bool { return field != "" && errField == field }

// droppedOnSave is what saving d with its transport would drop of what is
// typed — TLS settings off mqtts / wss, the path off ws / wss — or "".
func (d connDraft) droppedOnSave() string {
	t := connTransports[d.transport]
	secure := t == config.TransportMQTTS || t == config.TransportWSS
	ws := t == config.TransportWS || t == config.TransportWSS
	switch {
	case !secure && (strings.TrimSpace(d.caFile+d.certFile+d.keyFile) != "" || d.insecure):
		return msgTLSDroppedOnSave()
	case !ws && strings.TrimSpace(d.path) != "":
		return msgPathDroppedOnSave()
	}
	return ""
}

// connGroups is which folded groups of the connect form are open. It lives
// with whoever owns the form (an environment's edit, a connection's
// session), not in connDraft: opening a group changes nothing to save.
type connGroups struct{ tls, session, will, props bool }

// reveal opens the group holding the input keyed field: an error outlined
// inside a folded group is an outline nobody sees.
func (g *connGroups) reveal(field string) {
	switch {
	case strings.HasPrefix(field, "tlsOptions."):
		g.tls = true
	case strings.HasPrefix(field, "session."):
		g.session = true
	case strings.HasPrefix(field, "will."):
		g.will = true
	case strings.HasPrefix(field, "v5."):
		g.props = true
	}
}

// connFormMode is what the form edits: an environment's connect params,
// whose identity and will may read parameters, or a connection's, whose
// every field is a value.
type connFormMode int

const (
	formTemplates connFormMode = iota
	formConcrete
)

// connectForm starts the connect params form over d, in mode; errField is
// the field to outline red. An endpoint's form draws address; a client's
// draws identity, then its own rows (the password), then advanced.
func (a *app) connectForm(c *ui.Context, key string, d *connDraft, open *connGroups, mode connFormMode, disabled bool, errField string) connectForm {
	return connectForm{a: a, c: c, key: key, d: d, open: open, mode: mode, disabled: disabled, errField: errField}
}

// connectForm is one connect form being drawn: an endpoint's address, or a
// client's identity and advanced groups with the caller's own rows between.
// 密码由调用方放在两段之间、紧跟用户名：原来它挂在整张表单最后，和用户名
// 隔着三个折叠组。
type connectForm struct {
	a        *app
	c        *ui.Context
	key      string
	d        *connDraft
	open     *connGroups
	mode     connFormMode
	disabled bool
	errField string
}

// k keys an input of this form.
func (f connectForm) k(s string) *ui.Context { return f.c.Key(f.key + "-" + s) }

// outline marks in red when it is the field in error.
func (f connectForm) outline(in ui.Element, field string) ui.Element {
	if errOn(f.errField, field) {
		in.Border(1, f.c.Theme().Danger)
	}
	return in
}

// hint is base, and in a template form what can be written there.
func (f connectForm) hint(base string) string {
	if f.mode == formTemplates {
		return base + "，" + msgTemplateHint()
	}
	return base
}

// rows draws this form's labelled rows.
func (f connectForm) rows() formRows {
	return formRows{a: f.a, c: f.c, disabled: f.disabled, outline: f.outline}
}

// address draws an endpoint's rows: transport, address, path (ws), and for
// mqtts and wss how the broker is verified.
func (f connectForm) address() {
	a, c, d, k, outline, disabled := f.a, f.c, f.d, f.k, f.outline, f.disabled
	t := c.Theme()
	rows := f.rows()
	ws := connTransports[d.transport] == config.TransportWS || connTransports[d.transport] == config.TransportWSS
	secure := connTransports[d.transport] == config.TransportMQTTS || connTransports[d.transport] == config.TransportWSS
	a.connRow(c, "传输", func() {
		old := d.transport
		widget.Segmented(k("trans"), a.t(), &d.transport, connTransports...).Label("传输").Disabled(disabled)
		if d.transport != old && (d.port == "" || d.port == connDefaultPorts[old]) {
			d.port = connDefaultPorts[d.transport] // 端口还是旧传输的默认值时跟着换
		}
	})
	// 切走以后那些值还留在表单里（切回来还在），保存时却会丢：当场说。
	if note := d.droppedOnSave(); note != "" {
		a.connRow(c, "", func() {
			ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap().Grow(1).MinWidth(0)
		})
	}
	a.connRow(c, msgEnvHost(), func() {
		outline(widget.TextInput(k("host"), a.t(), &d.host).Grow(1).MinWidth(0).
			Placeholder(msgRequired()+"，如 mqtt.example.com").Label(msgEnvHost()).Disabled(disabled), "host")
		ui.Text(c, msgEnvPort()).TextColor(t.TextMuted)
		outline(widget.DigitsInput(k("port"), a.t(), &d.port).Width(72).Placeholder(msgRequired()).
			Label(msgEnvPort()).Disabled(disabled), "port")
	})
	if ws {
		a.connRow(c, "路径", func() {
			outline(widget.TextInput(k("path"), a.t(), &d.path).Grow(1).MinWidth(0).Placeholder(config.DefaultWSPath).Label("路径").Disabled(disabled), "path")
		})
	}
	if secure {
		rows.text(k("ca"), "CA 证书", &d.caFile, msgDefault("系统信任链"), "tlsOptions.caFile")
		a.connRow(c, "", func() {
			ui.Checkbox(k("insecure"), &d.insecure, "跳过证书校验（只用于自签名的测试环境）").Disabled(disabled)
		})
	}
}

// identity draws a client's rows always shown: protocol, client ID, user
// name. The caller puts the password right after them.
func (f connectForm) identity() {
	a, c, d, k, outline, disabled, mode := f.a, f.c, f.d, f.k, f.outline, f.disabled, f.mode
	a.connRow(c, msgEnvProtocol(), func() {
		widget.Segmented(k("proto"), a.t(), &d.protocol, "MQTT 3.1.1", "MQTT 5").Label(msgEnvProtocol()).Disabled(disabled)
	})
	a.connRow(c, msgEnvClientID(), func() {
		ph := msgDefault("自动生成")
		if mode == formTemplates {
			ph = msgAutoClientID()
		}
		outline(widget.TextInput(k("cid"), a.t(), &d.clientID).Grow(1).MinWidth(0).Placeholder(ph).Label(msgEnvClientID()).Disabled(disabled), "clientId")
	})
	a.connRow(c, msgEnvUsername(), func() {
		ph := msgDefault("匿名")
		if mode == formTemplates {
			ph = msgAnonymous()
		}
		outline(widget.TextInput(k("user"), a.t(), &d.username).Grow(1).MinWidth(0).Placeholder(ph).Label(msgEnvUsername()).Disabled(disabled), "username")
	})
}

// advanced draws a client's folded groups: certificate pair (mutual TLS,
// used on mqtts and wss endpoints), session, will, MQTT 5 properties.
func (f connectForm) advanced() {
	a, c, d, k, hint, disabled, open, key, mode := f.a, f.c, f.d, f.k, f.hint, f.disabled, f.open, f.key, f.mode
	rows := f.rows()
	v5 := envProtocols[d.protocol] == "5"
	ui.Column(c).Margin(6, 0, 0, 0).Children(func() {
		cert := "双向 TLS 证书"
		if strings.TrimSpace(d.certFile) == "" {
			cert += " · 未设置"
		}
		ui.Divider(c)
		ui.Collapsible(k("adv-tls"), cert, &open.tls, func() {
			a.connGroup(c, func() {
				rows.text(k("cert"), "客户端证书", &d.certFile, "双向认证时填", "tlsOptions.certFile")
				rows.text(k("key"), "客户端私钥", &d.keyFile, "", "tlsOptions.keyFile")
				// 格式说明不是默认值，不进框：两个文件都一样，写一次。
				rows.note(msgCertPathNote())
			})
		})

		clean := "Clean Session"
		if v5 {
			clean = "Clean Start"
		}
		ui.Divider(c)
		ui.Collapsible(k("adv-session"), "会话", &open.session, func() {
			a.connGroup(c, func() {
				rows.number(k("keepalive"), "Keep Alive", &d.keepAlive, "秒", strconv.Itoa(config.DefaultKeepAliveSec), "session.keepAliveSec")
				a.connRow(c, clean, func() {
					ui.Checkbox(k("clean"), &d.clean, "连接时丢弃旧会话").Disabled(disabled)
				})
				if v5 {
					rows.number(k("sexp"), "Session Expiry", &d.expiry, "秒", "断开即结束", "session.expirySec")
					rows.number(k("rmax"), "Receive Max", &d.receiveMax, "", "", "session.receiveMax")
					rows.number(k("pmax"), "Max Packet", &d.maxPacket, "字节", "不限", "session.maxPacketSize")
					rows.number(k("alias"), "Topic Alias Max", &d.topicAliasMax, "", "", "session.topicAliasMax")
					a.connRow(c, "", func() {
						ui.Checkbox(k("reqresp"), &d.reqResponse, "请求响应信息").Disabled(disabled)
						ui.Checkbox(k("reqprob"), &d.reqProblem, "请求问题信息").Disabled(disabled)
					})
				}
			})
		})

		will := "遗嘱"
		if strings.TrimSpace(d.willTopic) == "" {
			will += " · 未设置"
		}
		ui.Divider(c)
		ui.Collapsible(k("adv-will"), will, &open.will, func() {
			a.connGroup(c, func() {
				rows.text(k("will-topic"), "主题", &d.willTopic, hint(msgDefault("不设遗嘱")), "will.topic")
				a.connRow(c, "内容", func() {
					ta := widget.TextArea(k("will-body"), a.t(), &d.willPayload).MinHeight(0).Lines(2, 6).Grow(1).MinWidth(0).
						Font("monospace").Disabled(disabled)
					if mode == formTemplates {
						ta.Placeholder(msgTemplateHint())
					}
				})
				a.connRow(c, "QoS", func() {
					a.qosPicker(c, key+"-will-qos", &d.willQoS)
					ui.Checkbox(k("will-retain"), &d.willRetain, "retain").Disabled(disabled)
				})
				if v5 {
					rows.number(k("will-delay"), "Will Delay", &d.willDelay, "秒", "", "will.delaySec")
					rows.number(k("will-exp"), "消息过期", &d.willExpiry, "秒", "不过期", "will.expirySec")
					rows.text(k("will-ct"), "Content-Type", &d.willContentType, "application/json", "will.contentType")
					rows.text(k("will-rt"), "Response Topic", &d.willResponse, "", "will.responseTopic")
					rows.text(k("will-cd"), "Correlation", &d.willCorrel, "", "will.correlationData")
					a.connRow(c, "", func() {
						ui.Checkbox(k("will-utf8"), &d.willUTF8, "内容是 UTF-8 文本").Disabled(disabled)
					})
				}
			})
		})

		if v5 {
			ui.Divider(c)
			ui.Collapsible(k("adv-props"), "属性", &open.props, func() {
				a.connGroup(c, func() {
					a.connRow(c, "User Properties", func() {
						widget.TextArea(k("uprops"), a.t(), &d.userProps).MinHeight(0).Lines(2, 6).Grow(1).MinWidth(0).
							Font("monospace").Placeholder("每行一个 key=value").Disabled(disabled)
					})
				})
			})
		}
	})
}

// formRows draws the labelled rows of the connect form: one form's
// disabled, and its outline, which marks the field in error.
type formRows struct {
	a        *app
	c        *ui.Context
	disabled bool
	outline  func(ui.Element, string) ui.Element
}

// text is a text input row editing *v, keyed kc; placeholder says what an
// empty one means, field names it for outline.
func (r formRows) text(kc *ui.Context, label string, v *string, placeholder, field string) {
	r.a.connRow(r.c, label, func() {
		r.outline(widget.TextInput(kc, r.a.t(), v).Grow(1).MinWidth(0).Placeholder(placeholder).Label(label).Disabled(r.disabled), field)
	})
}

// number is a whole-number input row editing *v, keyed kc, with unit
// after it; def is what an empty one is (msgDefault), "" for no word.
func (r formRows) number(kc *ui.Context, label string, v *string, unit, def, field string) {
	r.a.connRow(r.c, label, func() {
		in := widget.DigitsInput(kc, r.a.t(), v).Width(120).Shrink(0).Label(label).Disabled(r.disabled)
		if def != "" {
			in.Placeholder(msgDefault(def))
		}
		r.outline(in, field)
		if unit != "" {
			ui.Text(r.c, unit).FontSize(r.a.t().Text.Meta).TextColor(r.c.Theme().TextMuted).SingleLine()
		}
	})
}

// note is a line of small print under the rows above it, in the inputs'
// column.
func (r formRows) note(s string) {
	r.a.connRow(r.c, "", func() {
		ui.Text(r.c, s).FontSize(r.a.t().Text.Meta).TextColor(r.c.Theme().TextMuted).Wrap().Grow(1).MinWidth(0)
	})
}
