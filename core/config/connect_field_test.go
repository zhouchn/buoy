package config

import (
	"errors"
	"testing"
)

// Validate 的错误说出是哪个字段（YAML 路径），表单才能把那一格描红。
func TestValidateErrorsNameTheField(t *testing.T) {
	base := func(mod func(*ConnectParams)) ConnectParams {
		p := ConnectParams{Host: "h", Port: 1883, Protocol: "5"}
		mod(&p)
		return p
	}
	cases := []struct {
		name     string
		p        ConnectParams
		concrete bool
		field    string
	}{
		{"端口 0", base(func(p *ConnectParams) { p.Port = 0 }), false, "port"},
		{"CA 写了参数", base(func(p *ConnectParams) {
			p.Transport = TransportMQTTS
			p.TLS = &TLSParams{CAFile: "{{params.ca}}"}
		}), false, "tlsOptions.caFile"},
		{"证书缺私钥", base(func(p *ConnectParams) {
			p.Transport = TransportMQTTS
			p.TLS = &TLSParams{CertFile: "/c"}
		}), false, "tlsOptions.keyFile"},
		{"clientId 模板没闭合", base(func(p *ConnectParams) { p.ClientID = "{{params.sn" }), false, "clientId"},
		{"连接的 clientId 引用参数", base(func(p *ConnectParams) { p.ClientID = "{{params.sn}}" }), true, "clientId"},
		{"遗嘱没主题", base(func(p *ConnectParams) { p.Will = &WillParams{Payload: "x"} }), false, "will.topic"},
		{"keepAlive 超界", base(func(p *ConnectParams) { p.Session = &SessionParams{KeepAliveSec: 70000} }), false, "session.keepAliveSec"},
	}
	for _, c := range cases {
		err := c.p.Validate(c.concrete)
		var fe *FieldError
		if !errors.As(err, &fe) {
			t.Errorf("%s: 错误不是 *FieldError: %v", c.name, err)
			continue
		}
		if fe.Field != c.field {
			t.Errorf("%s: Field = %q，要 %q（%v）", c.name, fe.Field, c.field, err)
		}
	}
}

// 保存的连接只有具体值：旧的凭据别名不该随连接存下来。
func TestConcreteRejectsCredentialRef(t *testing.T) {
	p := ConnectParams{Host: "h", Port: 1883, Protocol: "5", CredentialRef: "ops"}
	var fe *FieldError
	if err := p.Validate(true); !errors.As(err, &fe) || fe.Field != "credentialRef" {
		t.Errorf("连接带 credentialRef 应报 credentialRef: %v", err)
	}
	if err := p.Validate(false); err != nil {
		t.Errorf("环境的 credentialRef 照旧放过: %v", err)
	}
}
