package config

import (
	"fmt"
	"sort"
	"strings"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgEnvConnect(env string, err error) string {
	return fmt.Sprintf("环境 %s: %v", env, err)
}
func msgBadTransport(t string) string {
	return fmt.Sprintf("connect.transport %q 无效，只能是 mqtt、mqtts、ws、wss", t)
}
func msgPathNeedsWS() string { return "connect.path 只在 ws、wss 下有意义" }
func msgTLSNeedsSecure() string {
	return "connect.tlsOptions 只在 mqtts、wss 下有意义"
}
func msgCertKeyPair(missing string) string {
	return fmt.Sprintf("connect.tlsOptions.%s 缺了：客户端证书和私钥要成对给", missing)
}
func msgNotAbsolute(field, path string) string {
	return fmt.Sprintf("connect.%s %q 要写绝对路径或以 ~/ 开头", field, path)
}
func msgNeedsV5(fields []string) string {
	return fmt.Sprintf("这些字段需要 MQTT 5：%s", strings.Join(fields, "、"))
}
func msgWillNoTopic() string { return "connect.will.topic 缺了：写了遗嘱就要给 topic" }
func msgOutOfRange(field string, v int, lo, hi int) string {
	return fmt.Sprintf("connect.%s = %d 超出范围（%d–%d）", field, v, lo, hi)
}
func msgNoTemplate(field string) string {
	return fmt.Sprintf("connect.%s 不能写参数（{{params.x}}）", field)
}
func msgBadTemplate(field, value string) string {
	return fmt.Sprintf("connect.%s %q 的 {{…}} 没写对：要成对、里面不能空", field, value)
}
func msgNoCredRefInConnection() string {
	return "连接不用 credentialRef：在连接里直接填用户名和密码"
}
func msgConcreteOnly(field string) string {
	return fmt.Sprintf("connect.%s 要写具体值，连接不能引用参数", field)
}

// maxUint32 is the largest value the MQTT 5 four-byte properties carry;
// anything bigger would be cut down to a different number on the wire.
const maxUint32 = 1<<32 - 1

// Validate checks p on its own. concrete is for a saved connection, whose
// every field is a value: there no field may read a parameter. The error
// names the field but not the environment or connection; callers add that.
//
// 一个字段要么被执行、要么在这里报错——不让「填了没用」的配置存下来。
func (p ConnectParams) Validate(concrete bool) error {
	switch p.Transport {
	case "", TransportMQTT, TransportMQTTS, TransportWS, TransportWSS:
	default:
		return fieldErr("transport", msgBadTransport(p.Transport))
	}
	if !validProtocols[p.Protocol] {
		return fieldErr("protocol", fmt.Sprintf("connect.protocol %q 无效，仅支持 \"3.1.1\" 和 \"5\"", p.Protocol))
	}
	if p.Path != "" && !p.IsWS() {
		return fieldErr("path", msgPathNeedsWS())
	}
	if p.Port < 1 || p.Port > 65535 {
		return fieldErr("port", msgOutOfRange("port", p.Port, 1, 65535))
	}

	// 模板：只有身份与遗嘱的 topic/payload 可以读参数。
	templated := map[string]string{"clientId": p.ClientID, "username": p.Username, "credentialRef": p.CredentialRef}
	fixed := map[string]string{"transport": p.Transport, "host": p.Host, "path": p.Path, "protocol": p.Protocol}
	if p.TLS != nil {
		fixed["tlsOptions.caFile"] = p.TLS.CAFile
		fixed["tlsOptions.certFile"] = p.TLS.CertFile
		fixed["tlsOptions.keyFile"] = p.TLS.KeyFile
	}
	if w := p.Will; w != nil {
		templated["will.topic"], templated["will.payload"] = w.Topic, w.Payload
		fixed["will.contentType"] = w.ContentType
		fixed["will.responseTopic"] = w.ResponseTopic
		fixed["will.correlationData"] = w.CorrelationData
	}
	if p.V5 != nil {
		for _, kv := range p.V5.UserProperties {
			fixed["v5.userProperties"] += kv.Key + kv.Value
		}
	}
	for _, f := range sortedFields(fixed) {
		if strings.Contains(fixed[f], "{{") {
			return fieldErr(f, msgNoTemplate(f))
		}
	}
	for _, f := range sortedFields(templated) {
		if !wellFormed(templated[f]) {
			return fieldErr(f, msgBadTemplate(f, templated[f]))
		}
	}
	if concrete {
		if p.CredentialRef != "" {
			return fieldErr("credentialRef", msgNoCredRefInConnection())
		}
		for _, f := range sortedFields(templated) {
			if strings.Contains(templated[f], "{{") {
				return fieldErr(f, msgConcreteOnly(f))
			}
		}
	}

	if t := p.TLS; t != nil {
		if !p.Secure() {
			return fieldErr("tlsOptions", msgTLSNeedsSecure())
		}
		if (t.CertFile == "") != (t.KeyFile == "") {
			missing := "certFile"
			if t.KeyFile == "" {
				missing = "keyFile"
			}
			return fieldErr("tlsOptions."+missing, msgCertKeyPair(missing))
		}
		for _, f := range [][2]string{{"caFile", t.CAFile}, {"certFile", t.CertFile}, {"keyFile", t.KeyFile}} {
			if f[1] != "" && !strings.HasPrefix(f[1], "/") && !strings.HasPrefix(f[1], "~/") {
				return fieldErr("tlsOptions."+f[0], msgNotAbsolute("tlsOptions."+f[0], f[1]))
			}
		}
	}
	if s := p.Session; s != nil {
		if s.KeepAliveSec < 0 || s.KeepAliveSec > 65535 {
			return fieldErr("session.keepAliveSec", msgOutOfRange("session.keepAliveSec", s.KeepAliveSec, 0, 65535))
		}
		for _, f := range []struct {
			name string
			v    int
		}{{"session.expirySec", s.ExpirySec}, {"session.receiveMax", s.ReceiveMax}, {"session.maxPacketSize", s.MaxPacketSize}, {"session.topicAliasMax", s.TopicAliasMax}} {
			if f.v < 0 || f.v > maxUint32 {
				return fieldErr(f.name, msgOutOfRange(f.name, f.v, 0, maxUint32))
			}
		}
		if s.ReceiveMax > 65535 {
			return fieldErr("session.receiveMax", msgOutOfRange("session.receiveMax", s.ReceiveMax, 0, 65535))
		}
		if s.TopicAliasMax > 65535 {
			return fieldErr("session.topicAliasMax", msgOutOfRange("session.topicAliasMax", s.TopicAliasMax, 0, 65535))
		}
	}
	if w := p.Will; w != nil {
		if w.Topic == "" {
			return fieldErr("will.topic", msgWillNoTopic())
		}
		if w.QoS > 2 {
			return fieldErr("will.qos", msgOutOfRange("will.qos", int(w.QoS), 0, 2))
		}
		for _, f := range []struct {
			name string
			v    int
		}{{"will.delaySec", w.DelaySec}, {"will.expirySec", w.ExpirySec}} {
			if f.v < 0 || f.v > maxUint32 {
				return fieldErr(f.name, msgOutOfRange(f.name, f.v, 0, maxUint32))
			}
		}
	}
	if p.Protocol == "3.1.1" {
		if v5 := p.v5Fields(); len(v5) > 0 {
			return fieldErr(v5[0], msgNeedsV5(v5))
		}
	}
	return nil
}

// v5Fields names the MQTT 5-only fields p sets.
func (p ConnectParams) v5Fields() []string {
	var out []string
	if s := p.Session; s != nil {
		if s.ExpirySec != 0 {
			out = append(out, "session.expirySec")
		}
		if s.ReceiveMax != 0 {
			out = append(out, "session.receiveMax")
		}
		if s.MaxPacketSize != 0 {
			out = append(out, "session.maxPacketSize")
		}
		if s.TopicAliasMax != 0 {
			out = append(out, "session.topicAliasMax")
		}
		if s.RequestResponseInfo {
			out = append(out, "session.requestResponseInfo")
		}
		if s.RequestProblemInfo != nil {
			out = append(out, "session.requestProblemInfo")
		}
	}
	if w := p.Will; w != nil {
		if w.DelaySec != 0 {
			out = append(out, "will.delaySec")
		}
		if w.ExpirySec != 0 {
			out = append(out, "will.expirySec")
		}
		if w.ContentType != "" {
			out = append(out, "will.contentType")
		}
		if w.ResponseTopic != "" {
			out = append(out, "will.responseTopic")
		}
		if w.CorrelationData != "" {
			out = append(out, "will.correlationData")
		}
		if w.PayloadUTF8 {
			out = append(out, "will.payloadUtf8")
		}
	}
	if p.V5 != nil && len(p.V5.UserProperties) > 0 {
		out = append(out, "v5.userProperties")
	}
	return out
}

// ClearV5 is p with every MQTT 5-only field emptied, and how many fields
// were set (user properties count once). p itself is not changed.
//
// 表单从 5 切到 3.1.1 时这些值只是隐藏；保存时才清，并告诉用户清了几项。
func (p ConnectParams) ClearV5() (ConnectParams, int) {
	n := len(p.v5Fields())
	if s := p.Session; s != nil {
		c := *s
		c.ExpirySec, c.ReceiveMax, c.MaxPacketSize, c.TopicAliasMax = 0, 0, 0, 0
		c.RequestResponseInfo, c.RequestProblemInfo = false, nil
		p.Session = &c
		if *p.Session == (SessionParams{}) {
			p.Session = nil
		}
	}
	if w := p.Will; w != nil {
		c := *w
		c.DelaySec, c.ExpirySec = 0, 0
		c.ContentType, c.ResponseTopic, c.CorrelationData, c.PayloadUTF8 = "", "", "", false
		p.Will = &c
		if c == (WillParams{}) {
			p.Will = nil
		}
	}
	p.V5 = nil
	return p, n
}

func sortedFields(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out) // 报错要稳定：同一份配置每次报同一个字段
	return out
}

// wellFormed reports whether every {{ in s is closed by a }} with
// something in between, as the renderer reads it. 落单的 }} 不算错：嵌套 JSON
// 的遗嘱内容里天然有它，渲染器也不把它当模板（review C1）。只查写法，不查
// 引用的参数在不在——那由参数集与运行时阻塞来说。
func wellFormed(s string) bool {
	for {
		i := strings.Index(s, "{{")
		if i < 0 {
			return true
		}
		rest := s[i+2:]
		j := strings.Index(rest, "}}")
		if j < 0 || strings.TrimSpace(rest[:j]) == "" || strings.Contains(rest[:j], "{{") {
			return false
		}
		s = rest[j+2:]
	}
}

// FieldError is a Validate error about one field, by its YAML path
// (port, clientId, tlsOptions.caFile, will.topic, session.keepAliveSec …).
type FieldError struct{ Field, Msg string }

func (e *FieldError) Error() string { return e.Msg }

func fieldErr(field, msg string) error { return &FieldError{Field: field, Msg: msg} }
