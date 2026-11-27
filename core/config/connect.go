package config

import (
	"fmt"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgLegacyTLSConflict(env, transport string) string {
	return fmt.Sprintf("环境 %s: 旧的 connect.tls 与 connect.transport %q 矛盾，删掉 tls 那一行", env, transport)
}

// Transports a connection can go over.
const (
	TransportMQTT  = "mqtt"
	TransportMQTTS = "mqtts"
	TransportWS    = "ws"
	TransportWSS   = "wss"
)

// Defaults for fields left empty. 30 秒与 clean=true 是 2026-11-25 之前 mqttx
// 写死的值：空字段取它们，旧环境的行为不变。
const (
	DefaultKeepAliveSec = 30
	DefaultWSPath       = "/mqtt"
)

// ConnectParams is everything a connection needs, shared by the environments
// a run fans out across, the connections saved on the 连接 page, the engine
// and mqttx — spec §7.11「共用一份连接参数结构」and the 2026-11-25 spec
// 「统一连接参数结构」.
//
// 地址与身份平铺在顶层：最常变、参数集要覆盖的就是这几个（参数集的
// connect 块与这里的 clientId / username 同名）。其余按界面分组，nil 就是
// 整组取默认，只配了地址的环境写出来依旧很短。
//
// 可写 {{params.x}} 的只有 ClientID、Username、Will.Topic、Will.Payload；
// 其余是 broker 本身的属性，不随参数变（见 Validate）。
type ConnectParams struct {
	// Transport is mqtt, mqtts, ws or wss; "" is mqtt.
	Transport string `yaml:"transport,omitempty"`
	Host      string `yaml:"host"`
	Port      int    `yaml:"port"`
	// Path is the WebSocket path, for ws and wss only; "" is DefaultWSPath.
	Path     string `yaml:"path,omitempty"`
	Protocol string `yaml:"protocol"`
	// ClientID 为空时由引擎按 clientIdPrefix 生成一个唯一 ID。
	ClientID string `yaml:"clientId,omitempty"`
	// Username 是这个环境默认的连接用户名，可以写 {{params.x}}；为空且没有旧的
	// CredentialRef 表示匿名。对应的密码不在这里，按键存在 credentials.yaml 或
	// 钥匙串（spec §7.12）。
	Username string `yaml:"username,omitempty"`
	// CredentialRef 是旧的凭据别名（2026-11-25 废弃，见 spec §7.12）：仍照旧
	// 解析，只在三层身份都没给用户名时用。
	CredentialRef string `yaml:"credentialRef,omitempty"`

	// TLS 的键是 tlsOptions，不是 tls：旧文件里的 tls 是布尔开关（见
	// UnmarshalYAML），两者不能同名。
	TLS     *TLSParams     `yaml:"tlsOptions,omitempty"`
	Session *SessionParams `yaml:"session,omitempty"`
	Will    *WillParams    `yaml:"will,omitempty"`
	V5      *V5Params      `yaml:"v5,omitempty"`

	// legacyTLS is the old connect.tls as read, kept only so validate can
	// name the environment when it contradicts Transport.
	legacyTLS *bool
}

// TLSParams are the certificates for mqtts and wss. Paths, not contents: the
// files stay where the user keeps them.
type TLSParams struct {
	CAFile   string `yaml:"caFile,omitempty"`
	CertFile string `yaml:"certFile,omitempty"`
	KeyFile  string `yaml:"keyFile,omitempty"`
	// Insecure skips verifying the server's certificate.
	Insecure bool `yaml:"insecure,omitempty"`
}

// SessionParams is the session part of CONNECT.
type SessionParams struct {
	KeepAliveSec int `yaml:"keepAliveSec,omitempty"` // 0 = DefaultKeepAliveSec
	// Clean is Clean Session in 3.1.1 and Clean Start in 5; nil is true.
	Clean *bool `yaml:"clean,omitempty"`
	// MQTT 5 only.
	ExpirySec           int   `yaml:"expirySec,omitempty"` // 0 = 断开即结束
	ReceiveMax          int   `yaml:"receiveMax,omitempty"`
	MaxPacketSize       int   `yaml:"maxPacketSize,omitempty"` // 0 = 不限
	TopicAliasMax       int   `yaml:"topicAliasMax,omitempty"`
	RequestResponseInfo bool  `yaml:"requestResponseInfo,omitempty"`
	RequestProblemInfo  *bool `yaml:"requestProblemInfo,omitempty"` // nil = true（协议默认）
}

// WillParams is the last will. Topic and Payload may read parameters.
type WillParams struct {
	Topic   string `yaml:"topic"`
	Payload string `yaml:"payload,omitempty"`
	QoS     byte   `yaml:"qos,omitempty"`
	Retain  bool   `yaml:"retain,omitempty"`
	// MQTT 5 only.
	DelaySec        int    `yaml:"delaySec,omitempty"`
	ExpirySec       int    `yaml:"expirySec,omitempty"`
	ContentType     string `yaml:"contentType,omitempty"`
	ResponseTopic   string `yaml:"responseTopic,omitempty"`
	CorrelationData string `yaml:"correlationData,omitempty"`
	PayloadUTF8     bool   `yaml:"payloadUtf8,omitempty"`
}

// V5Params are the MQTT 5 properties of CONNECT not covered by the session.
type V5Params struct {
	// UserProperties keep their order and may repeat a key, as the protocol
	// allows.
	UserProperties []KV `yaml:"userProperties,omitempty"`
}

// KV is one user property.
type KV struct {
	Key   string `yaml:"key"`
	Value string `yaml:"value"`
}

// UnmarshalYAML reads p, folding the old boolean connect.tls into Transport:
// tls: true with no transport is mqtts. A tls that contradicts a transport
// is left for validate to report, with the environment's name.
//
// 只在内存里折：文件下次保存时才以新形态写回（新结构里没有 tls 键）。
func (p *ConnectParams) UnmarshalYAML(unmarshal func(any) error) error {
	type Plain ConnectParams // 没有方法，避免递归；嵌入字段要导出名 yaml 才肯填
	var shadow struct {
		Plain `yaml:",inline"`
		TLS   *bool `yaml:"tls"`
	}
	if err := unmarshal(&shadow); err != nil {
		return err
	}
	*p = ConnectParams(shadow.Plain)
	p.legacyTLS = shadow.TLS
	if shadow.TLS != nil && *shadow.TLS && p.Transport == "" {
		p.Transport = TransportMQTTS
	}
	return nil
}

// legacyTLSConflict reports whether the old tls flag says something other
// than Transport does.
func (p ConnectParams) legacyTLSConflict() bool {
	if p.legacyTLS == nil {
		return false
	}
	if *p.legacyTLS {
		return !p.Secure()
	}
	return p.Secure()
}

// EffectiveTransport is Transport, with "" read as mqtt.
func (p ConnectParams) EffectiveTransport() string {
	if p.Transport == "" {
		return TransportMQTT
	}
	return p.Transport
}

// Secure reports whether the connection goes over TLS (mqtts or wss).
func (p ConnectParams) Secure() bool {
	t := p.EffectiveTransport()
	return t == TransportMQTTS || t == TransportWSS
}

// IsWS reports whether the connection goes over WebSocket (ws or wss).
func (p ConnectParams) IsWS() bool {
	t := p.EffectiveTransport()
	return t == TransportWS || t == TransportWSS
}

// KeepAlive is the keepalive in seconds.
func (p ConnectParams) KeepAlive() int {
	if p.Session == nil || p.Session.KeepAliveSec == 0 {
		return DefaultKeepAliveSec
	}
	return p.Session.KeepAliveSec
}

// CleanStart is Clean Session (3.1.1) / Clean Start (5).
func (p ConnectParams) CleanStart() bool {
	if p.Session == nil || p.Session.Clean == nil {
		return true
	}
	return *p.Session.Clean
}

// WSPath is the WebSocket path.
func (p ConnectParams) WSPath() string {
	if p.Path == "" {
		return DefaultWSPath
	}
	return p.Path
}
