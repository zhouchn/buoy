package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgBadNumber(label string) string {
	return fmt.Sprintf("%s 要是不小于 0 的整数，或者留空", label)
}

func msgZeroNotAllowed(label, def string) string {
	return fmt.Sprintf("%s 不能是 0，留空就是默认的 %s", label, def)
}
func msgBadUserProp(line string) string {
	return fmt.Sprintf("User Properties 的「%s」要写成 key=value", line)
}
func msgWillPayload() string { return "遗嘱内容" }
func msgUserProps() string   { return "用户属性" }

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

// maxReceiveMax is what an MQTT 5 client that names no Receive Maximum has.
const maxReceiveMax = 65535

// connDraft is config.ConnectParams as the form holds it: numbers as typed,
// so a half-typed one is kept until saving says what is wrong with it;
// "" is the default. Fields MQTT 5 alone has are kept while the protocol is
// 3.1.1 — switching back and forth must not lose them — and cleared on
// apply (ClearV5).
type connDraft struct {
	transport, protocol int // indexes into connTransports, envProtocols
	host, port, path    string
	clientID, username  string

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
		host: p.Host, path: p.Path, clientID: p.ClientID, username: p.Username,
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
	d.protocol, d.clientID, d.username = 0, "", "" // 0 是 3.1.1：没有 v5 字段可校验
	d.certFile, d.keyFile = "", ""
	d.keepAlive, d.clean, d.expiry, d.receiveMax, d.maxPacket, d.topicAliasMax = "", true, "", "", "", ""
	d.reqResponse, d.reqProblem = false, true
	d.willTopic, d.willPayload, d.userProps = "", "", ""
	p, _, err := d.apply()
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
	d.host, d.port, d.path, d.caFile, d.insecure = "x", "1", "", "", false
	p, cleared, err := d.apply()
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
// No field may read a parameter: endpoints and clients hold plain values.
func (d connDraft) apply() (config.ConnectParams, int, error) {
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
	// 0 存下来就是「没填」，会悄悄变成默认值：不如当场说。
	positive := func(field, label, s string, def int) int {
		n := num(field, label, s)
		if n == 0 && strings.TrimSpace(s) != "" && bad == nil {
			bad = &fieldError{field, msgZeroNotAllowed(label, strconv.Itoa(def))}
		}
		return n
	}
	v5 := envProtocols[d.protocol] == "5"
	p := config.ConnectParams{
		Host: strings.TrimSpace(d.host), Port: port,
		Protocol: envProtocols[d.protocol],
		ClientID: strings.TrimSpace(d.clientID),
		Username: strings.TrimSpace(d.username),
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
		KeepAliveSec:        positive("session.keepAliveSec", "Keep Alive", d.keepAlive, config.DefaultKeepAliveSec),
		ExpirySec:           num("session.expirySec", "Session Expiry", d.expiry),
		ReceiveMax:          num("session.receiveMax", "Receive Max", d.receiveMax),
		MaxPacketSize:       num("session.maxPacketSize", "Max Packet", d.maxPacket),
		TopicAliasMax:       num("session.topicAliasMax", "Topic Alias Max", d.topicAliasMax),
		RequestResponseInfo: d.reqResponse,
	}
	if v5 { // 3.1.1 下不显示，不拿它报错
		positive("session.receiveMax", "Receive Max", d.receiveMax, maxReceiveMax)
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
		ExpirySec:   num("will.expirySec", "Message Expiry", d.willExpiry),
		ContentType: strings.TrimSpace(d.willContentType), ResponseTopic: strings.TrimSpace(d.willResponse),
		CorrelationData: d.willCorrel, PayloadUTF8: d.willUTF8,
	}
	// 「留空 = 不设遗嘱」：QoS、retain 这些选择器上的值不算。填了别的却没写主题，
	// 留给校验报错，不悄悄丢掉。
	if d.hasWill() {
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
		k, v, ok := strings.Cut(line, "=")
		if v5 && (!ok || strings.TrimSpace(k) == "") {
			return config.ConnectParams{}, 0, fieldError{"v5.userProperties", msgBadUserProp(strings.TrimSpace(line))}
		}
		props = append(props, config.KV{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
	}
	if len(props) > 0 {
		p.V5 = &config.V5Params{UserProperties: props}
	}

	cleared := 0
	if p.Protocol == "3.1.1" {
		p, cleared = p.ClearV5()
	}
	// 每个字段都是具体值：写了 {{…}} 在表单这里就拦下、描红，不等存盘。
	if err := p.Validate(true); err != nil {
		var fe *config.FieldError
		if errors.As(err, &fe) {
			return config.ConnectParams{}, 0, fieldError{fe.Field, fe.Msg}
		}
		return config.ConnectParams{}, 0, fieldError{"", err.Error()}
	}
	return p, cleared, nil
}

// hasWill reports whether any input of the will is filled in, the MQTT 5
// ones only while they show.
func (d connDraft) hasWill() bool {
	if strings.TrimSpace(d.willTopic) != "" || d.willPayload != "" {
		return true
	}
	return envProtocols[d.protocol] == "5" &&
		strings.TrimSpace(d.willDelay+d.willExpiry+d.willContentType+d.willResponse+d.willCorrel) != ""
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

// connGroup is a group of a client's less used settings.
type connGroup int

const (
	groupNone connGroup = iota
	groupTLS
	groupSession
	groupWill
	groupProps
)

// name is what the group's button says.
func (g connGroup) name() string {
	return [...]string{"", "证书", "会话", "遗嘱", "属性"}[g]
}

// set reports whether d has anything set in the group.
func (g connGroup) set(d connDraft) bool {
	switch g {
	case groupTLS:
		return d.certFile+d.keyFile != ""
	case groupSession:
		return d.keepAlive+d.expiry+d.receiveMax+d.maxPacket+d.topicAliasMax != "" ||
			!d.clean || d.reqResponse || !d.reqProblem
	case groupWill:
		return d.hasWill()
	case groupProps:
		return strings.TrimSpace(d.userProps) != ""
	}
	return false
}

// label is the button's text: the name, and whether anything is set.
func (g connGroup) label(d connDraft) string {
	if g.set(d) {
		return msgGroupSet(g.name())
	}
	return g.name()
}

// reveal opens the group holding the input keyed field: an error outlined
// in a closed group is an outline nobody sees.
func (g *connGroup) reveal(field string) {
	switch {
	case strings.HasPrefix(field, "tlsOptions."):
		*g = groupTLS
	case strings.HasPrefix(field, "session."):
		*g = groupSession
	case strings.HasPrefix(field, "will."):
		*g = groupWill
	case strings.HasPrefix(field, "v5."):
		*g = groupProps
	}
}

// connectForm starts the connect params form over d; errField is
// the field to outline red. An endpoint's form draws address; a client's
// draws identity, then its own rows (the password), then advanced.
func (a *app) connectForm(c *ui.Context, key string, d *connDraft, open *connGroup, disabled bool, errField string) connectForm {
	return connectForm{a: a, c: c, key: key, d: d, open: open, disabled: disabled, errField: errField}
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
	open     *connGroup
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

// rows draws this form's labelled rows.
func (f connectForm) rows() formRows {
	return formRows{a: f.a, c: f.c, disabled: f.disabled, outline: f.outline}
}

// address draws an endpoint's rows: transport, address, path (ws), and for
// mqtts and wss how the broker is verified.
func (f connectForm) address() {
	a, c, d, k, outline, disabled := f.a, f.c, f.d, f.k, f.outline, f.disabled
	t := c.Theme()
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
		outline(widget.TextInput(k("host"), a.t(), &d.host).Grow(1).MinWidth(0).MaxWidth(connFieldW).
			Placeholder(msgRequired()+"，如 mqtt.example.com").Label(msgEnvHost()).Disabled(disabled), "host")
		ui.Text(c, msgEnvPort()).TextColor(t.TextMuted)
		outline(widget.DigitsInput(k("port"), a.t(), &d.port).Width(72).Placeholder(msgRequired()).
			Label(msgEnvPort()).Disabled(disabled), "port")
	})
	if ws {
		a.connRow(c, "路径", func() {
			outline(widget.TextInput(k("path"), a.t(), &d.path).Grow(1).MinWidth(0).MaxWidth(connFieldW).Placeholder(config.DefaultWSPath).Label("路径").Disabled(disabled), "path")
		})
	}
	if secure {
		bad := a.checkTLSFiles(config.TLSParams{CAFile: d.caFile})
		f.file("ca", msgCACert(), &d.caFile, msgCAEmpty(), bad.CA, "tlsOptions.caFile")
		a.connRow(c, "", func() {
			ui.Checkbox(k("insecure"), &d.insecure, "跳过证书校验（只用于自签名的测试环境）").Disabled(disabled)
		})
	}
}

// identity draws a client's rows always shown: protocol, client ID, user
// name. The caller puts the password right after them.
func (f connectForm) identity() {
	a, c, d, k, outline, disabled := f.a, f.c, f.d, f.k, f.outline, f.disabled
	a.connRow(c, msgEnvProtocol(), func() {
		widget.Segmented(k("proto"), a.t(), &d.protocol, "MQTT 3.1.1", "MQTT 5").MinWidth(sourceMinW).Label(msgEnvProtocol()).Disabled(disabled)
	})
	a.connRow(c, msgEnvClientID(), func() {
		outline(widget.TextInput(k("cid"), a.t(), &d.clientID).Grow(1).MinWidth(0).MaxWidth(connFieldW).Placeholder(msgDefault("自动生成")).Label(msgEnvClientID()).Disabled(disabled), "clientId")
	})
	a.connRow(c, msgEnvUsername(), func() {
		outline(widget.TextInput(k("user"), a.t(), &d.username).Grow(1).MinWidth(0).MaxWidth(connFieldW).Placeholder(msgDefault("匿名")).Label(msgEnvUsername()).Disabled(disabled), "username")
	})
}

// advanced draws a client's less used settings: one row of buttons, one per
// group, and below it the rows of the group that is open. 多数连接用不到这些，
// 平时只占一行；要改时点一次就到，设过的组在按钮上写明。
//
// 不用折叠标题：四个标题各占一行，表单太长；外面再套一层「更多设置」又要点
// 两次才改得到。
func (f connectForm) advanced() {
	a, c := f.a, f.c
	groups := []connGroup{groupTLS, groupSession, groupWill}
	if envProtocols[f.d.protocol] == "5" {
		groups = append(groups, groupProps)
	}
	a.connRow(c, msgMore(), func() {
		for _, g := range groups {
			on := *f.open == g
			was := on
			a.flagChip(c, f.key+"-adv-"+itoa(int(g)), &on, g.label(*f.d)).Border(1, c.Theme().Border)
			if on != was {
				*f.open = groupNone
				if on {
					*f.open = g
				}
			}
		}
	})
	if slices.Contains(groups, *f.open) {
		f.group(*f.open)
	}
}

// group draws the rows of group g: certificate pair (mutual TLS, used on
// mqtts and wss endpoints), session, will, or MQTT 5 properties.
func (f connectForm) group(g connGroup) {
	a, c, d, k, outline, disabled, key := f.a, f.c, f.d, f.k, f.outline, f.disabled, f.key
	rows := f.rows()
	v5 := envProtocols[d.protocol] == "5"
	switch g {
	case groupTLS:
		rows.note(msgCertWhen())
		bad := a.checkTLSFiles(config.TLSParams{CertFile: d.certFile, KeyFile: d.keyFile})
		f.file("cert", msgClientCert(), &d.certFile, ".crt、.pem", bad.Cert, "tlsOptions.certFile")
		f.file("key", msgClientKey(), &d.keyFile, ".key、.pem", bad.Key, "tlsOptions.keyFile")
	case groupSession:
		clean := "Clean Session"
		if v5 {
			clean = "Clean Start"
		}
		rows.number(k("keepalive"), "Keep Alive", &d.keepAlive, "s", strconv.Itoa(config.DefaultKeepAliveSec), "session.keepAliveSec")
		a.connRow(c, clean, func() {
			ui.Checkbox(k("clean"), &d.clean, "连接时丢弃旧会话").Disabled(disabled)
		})
		if v5 {
			rows.number(k("sexp"), "Session Expiry", &d.expiry, "s", "断开即结束", "session.expirySec")
			rows.number(k("rmax"), "Receive Max", &d.receiveMax, "", strconv.Itoa(maxReceiveMax), "session.receiveMax")
			rows.number(k("pmax"), "Max Packet", &d.maxPacket, "byte", "不限", "session.maxPacketSize")
			rows.number(k("alias"), "Topic Alias Max", &d.topicAliasMax, "", "不使用", "session.topicAliasMax")
			a.connRow(c, "", func() {
				ui.Checkbox(k("reqresp"), &d.reqResponse, "Request Response Info").Disabled(disabled)
				ui.Checkbox(k("reqprob"), &d.reqProblem, "Request Problem Info").Disabled(disabled)
			})
		}
	case groupWill:
		rows.text(k("will-topic"), "主题", &d.willTopic, msgDefault("不设遗嘱"), "will.topic")
		a.connRow(c, "内容", func() {
			outline(widget.TextArea(k("will-body"), a.t(), &d.willPayload).Label(msgWillPayload()).MinHeight(0).Lines(2, 6).Grow(1).MinWidth(0).MaxWidth(connFieldW).
				Font("monospace").Disabled(disabled), "will.payload")
		})
		a.connRow(c, "QoS", func() {
			a.qosPicker(c, key+"-will-qos", &d.willQoS)
			ui.Checkbox(k("will-retain"), &d.willRetain, "retain").Disabled(disabled)
		})
		if v5 {
			rows.number(k("will-delay"), "Will Delay", &d.willDelay, "s", "立即发布", "will.delaySec")
			rows.number(k("will-exp"), "Message Expiry", &d.willExpiry, "s", "不过期", "will.expirySec")
			rows.text(k("will-ct"), "Content-Type", &d.willContentType, msgDefault("不带")+"，如 application/json", "will.contentType")
			rows.text(k("will-rt"), "Response Topic", &d.willResponse, msgDefault("不带"), "will.responseTopic")
			rows.text(k("will-cd"), "Correlation", &d.willCorrel, msgDefault("不带"), "will.correlationData")
			a.connRow(c, "", func() {
				ui.Checkbox(k("will-utf8"), &d.willUTF8, "内容是 UTF-8 文本").Disabled(disabled)
			})
		}
	case groupProps:
		a.connRow(c, "User Properties", func() {
			outline(widget.TextArea(k("uprops"), a.t(), &d.userProps).Label(msgUserProps()).MinHeight(0).Lines(2, 6).Grow(1).MinWidth(0).MaxWidth(connFieldW).
				Font("monospace").Placeholder("每行一个 key=value").Disabled(disabled), "v5.userProperties")
		})
	}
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
		r.outline(widget.TextInput(kc, r.a.t(), v).Grow(1).MinWidth(0).MaxWidth(connFieldW).Placeholder(placeholder).Label(label).Disabled(r.disabled), field)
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
