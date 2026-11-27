package config

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	goyaml "github.com/goccy/go-yaml"
)

func TestLegacyTLSBoolBecomesMQTTS(t *testing.T) {
	c, err := Load("testdata/legacy/tls_bool.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Environments[0].Connect.EffectiveTransport(); got != TransportMQTTS {
		t.Errorf("tls: true 读成 %q，想要 mqtts", got)
	}
	if got := c.Environments[1].Connect.EffectiveTransport(); got != TransportMQTT {
		t.Errorf("没写 tls 读成 %q，想要 mqtt", got)
	}
}

func loadInline(t *testing.T, yaml string) (*Config, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "environments.yaml")
	if err := os.WriteFile(p, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func TestLegacyTLSConflictsWithTransport(t *testing.T) {
	env := func(tls, transport string) string {
		return "environments:\n  - id: e1\n    connect:\n      host: h\n      port: 1\n      protocol: \"5\"\n      tls: " + tls + "\n      transport: " + transport + "\n"
	}
	for _, bad := range [][2]string{{"true", "ws"}, {"true", "mqtt"}, {"false", "mqtts"}} {
		_, err := loadInline(t, env(bad[0], bad[1]))
		if err == nil {
			t.Errorf("tls: %s + transport: %s 应当报错", bad[0], bad[1])
			continue
		}
		for _, want := range []string{"e1", "tls", "transport"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("tls: %s + transport: %s 的报错 %q 缺 %q", bad[0], bad[1], err, want)
			}
		}
	}
	if _, err := loadInline(t, env("true", "mqtts")); err != nil {
		t.Errorf("tls: true + transport: mqtts 不矛盾，却报错 %v", err)
	}
}

func TestConnectFullRoundTrip(t *testing.T) {
	a, err := Load("testdata/connect_full.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := Save(dir, a); err != nil {
		t.Fatal(err)
	}
	b, err := Load(filepath.Join(dir, EnvironmentsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Environments[0].Connect, b.Environments[0].Connect) {
		t.Errorf("往返后不等:\n%+v\n%+v", a.Environments[0].Connect, b.Environments[0].Connect)
	}
	data, _ := os.ReadFile(filepath.Join(dir, EnvironmentsFile))
	if strings.Contains(string(data), " tls:") {
		t.Errorf("写出的文件里还有旧的 tls 键:\n%s", data)
	}
	if !strings.Contains(string(data), "tlsOptions:") {
		t.Errorf("写出的文件里没有 tlsOptions:\n%s", data)
	}
}

func TestLegacyTLSSavesAsTransport(t *testing.T) {
	a, err := Load("testdata/legacy/tls_bool.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := Save(dir, a); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, EnvironmentsFile))
	if !strings.Contains(string(data), "transport: mqtts") || strings.Contains(string(data), "tls: true") {
		t.Errorf("旧 tls 保存后应写成 transport: mqtts:\n%s", data)
	}
}

func TestConnectDefaults(t *testing.T) {
	var p ConnectParams
	if p.KeepAlive() != 30 || !p.CleanStart() || p.WSPath() != "/mqtt" || p.EffectiveTransport() != TransportMQTT {
		t.Errorf("默认值不对: keepalive=%d clean=%v path=%q transport=%q",
			p.KeepAlive(), p.CleanStart(), p.WSPath(), p.EffectiveTransport())
	}
	if p.Secure() || p.IsWS() {
		t.Error("空传输方式不该是 TLS 或 WebSocket")
	}
}

func TestMinimalEnvSavesShort(t *testing.T) {
	cfg := &Config{Environments: []Environment{{ID: "m", Connect: ConnectParams{Host: "h", Port: 1883, Protocol: "5"}}}}
	dir := t.TempDir()
	if err := Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, EnvironmentsFile))
	var raw struct {
		Environments []struct {
			Connect map[string]any `yaml:"connect"`
		} `yaml:"environments"`
	}
	if err := goyaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range raw.Environments[0].Connect {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != "host,port,protocol" {
		t.Errorf("最简环境的 connect 键是 %v，想要 host,port,protocol:\n%s", keys, data)
	}
}

func TestValidateConnect(t *testing.T) {
	f := false
	base := func(mod func(*ConnectParams)) ConnectParams {
		p := ConnectParams{Host: "h", Port: 1883, Protocol: "5"}
		mod(&p)
		return p
	}
	cases := []struct {
		name     string
		p        ConnectParams
		concrete bool
		want     []string // 空 = 不该报错
	}{
		{"未知传输", base(func(p *ConnectParams) { p.Transport = "tcp" }), false, []string{"transport"}},
		{"非 ws 写 path", base(func(p *ConnectParams) { p.Path = "/x" }), false, []string{"path"}},
		{"非 TLS 写证书", base(func(p *ConnectParams) { p.TLS = &TLSParams{CAFile: "/a"} }), false, []string{"tlsOptions"}},
		{"证书缺私钥", base(func(p *ConnectParams) {
			p.Transport = TransportMQTTS
			p.TLS = &TLSParams{CertFile: "/c"}
		}), false, []string{"keyFile"}},
		{"3.1.1 会话过期", base(func(p *ConnectParams) {
			p.Protocol = "3.1.1"
			p.Session = &SessionParams{ExpirySec: 10}
		}), false, []string{"MQTT 5", "expirySec"}},
		{"3.1.1 user properties", base(func(p *ConnectParams) {
			p.Protocol = "3.1.1"
			p.V5 = &V5Params{UserProperties: []KV{{"a", "1"}}}
		}), false, []string{"userProperties"}},
		{"3.1.1 遗嘱延迟", base(func(p *ConnectParams) {
			p.Protocol = "3.1.1"
			p.Will = &WillParams{Topic: "w", DelaySec: 1}
		}), false, []string{"delaySec"}},
		{"遗嘱缺 topic", base(func(p *ConnectParams) { p.Will = &WillParams{Payload: "x"} }), false, []string{"will.topic"}},
		{"遗嘱 QoS", base(func(p *ConnectParams) { p.Will = &WillParams{Topic: "w", QoS: 3} }), false, []string{"qos"}},
		{"端口越界", base(func(p *ConnectParams) { p.Port = 70000 }), false, []string{"port"}},
		{"keepalive 负数", base(func(p *ConnectParams) { p.Session = &SessionParams{KeepAliveSec: -1} }), false, []string{"keepAliveSec"}},
		{"path 写模板", base(func(p *ConnectParams) {
			p.Transport = TransportWS
			p.Path = "{{params.p}}"
		}), false, []string{"path", "不能写参数"}},
		{"相对证书路径", base(func(p *ConnectParams) {
			p.Transport = TransportMQTTS
			p.TLS = &TLSParams{CAFile: "certs/ca.pem"}
		}), false, []string{"caFile", "绝对路径"}},
		{"~ 证书路径", base(func(p *ConnectParams) {
			p.Transport = TransportMQTTS
			p.TLS = &TLSParams{CAFile: "~/certs/ca.pem"}
		}), false, nil},
		{"环境 clientId 模板", base(func(p *ConnectParams) { p.ClientID = "{{params.sn}}-buoy" }), false, nil},
		{"连接 clientId 模板", base(func(p *ConnectParams) { p.ClientID = "{{params.sn}}-buoy" }), true, []string{"clientId"}},
		{"最简", base(func(p *ConnectParams) {}), false, nil},
		{"3.1.1 clean=false 可以", base(func(p *ConnectParams) {
			p.Protocol = "3.1.1"
			p.Session = &SessionParams{Clean: &f, KeepAliveSec: 10}
		}), false, nil},
	}
	for _, c := range cases {
		err := c.p.Validate(c.concrete)
		if len(c.want) == 0 {
			if err != nil {
				t.Errorf("%s: 不该报错，却报 %v", c.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: 应当报错", c.name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: 报错 %q 缺 %q", c.name, err, w)
			}
		}
	}
}

func TestClearV5Counts(t *testing.T) {
	p := ConnectParams{
		Host: "h", Port: 1, Protocol: "5",
		Session: &SessionParams{KeepAliveSec: 20, ExpirySec: 60},
		Will:    &WillParams{Topic: "w", DelaySec: 3},
		V5:      &V5Params{UserProperties: []KV{{"a", "1"}, {"b", "2"}}},
	}
	got, n := p.ClearV5()
	if n != 3 {
		t.Errorf("清掉 %d 项，想要 3", n)
	}
	got.Protocol = "3.1.1"
	if err := got.Validate(false); err != nil {
		t.Errorf("清完仍不合 3.1.1: %v", err)
	}
	if got.Host != "h" || got.Will == nil || got.Will.Topic != "w" || got.KeepAlive() != 20 {
		t.Errorf("清掉了不该清的: %+v", got)
	}
	if p.Session.ExpirySec != 60 {
		t.Error("ClearV5 改了原值")
	}
}

func TestLoadRejectsBadConnect(t *testing.T) {
	_, err := loadInline(t, "environments:\n  - id: e9\n    connect:\n      transport: tcp\n      host: h\n      port: 1\n      protocol: \"5\"\n")
	if err == nil || !strings.Contains(err.Error(), "e9") {
		t.Errorf("想要含环境名的报错，得到 %v", err)
	}
}

func TestClearV5DropsEmptyWill(t *testing.T) {
	p := ConnectParams{Host: "h", Port: 1, Protocol: "5", Will: &WillParams{DelaySec: 3}}
	if got, _ := p.ClearV5(); got.Will != nil {
		t.Errorf("只剩空遗嘱应为 nil，得到 %+v", got.Will)
	}
}

// 超出 uint32 的值会在线上被截成别的数；端口 0 连不上。都要在校验时报出来。
func TestValidateRejectsOverflowAndPortZero(t *testing.T) {
	big := 1 << 32
	for name, p := range map[string]ConnectParams{
		"session.expirySec":     {Host: "h", Port: 1, Protocol: "5", Session: &SessionParams{ExpirySec: big}},
		"session.maxPacketSize": {Host: "h", Port: 1, Protocol: "5", Session: &SessionParams{MaxPacketSize: big}},
		"will.delaySec":         {Host: "h", Port: 1, Protocol: "5", Will: &WillParams{Topic: "w", DelaySec: big}},
		"port":                  {Host: "h", Port: 0, Protocol: "5"},
	} {
		if err := p.Validate(false); err == nil || !strings.Contains(err.Error(), strings.Split(name, " ")[0]) {
			t.Errorf("%s: 想要点名它的报错，得到 %v", name, err)
		}
	}
}

// 可写模板的字段，模板本身要写对：没闭合、空的 {{}} 存下来，跑起来每一格都错。
func TestValidateRejectsMalformedTemplates(t *testing.T) {
	for _, bad := range []string{"{{params", "x-{{}}", "{{ params.sn }"} {
		p := ConnectParams{Host: "h", Port: 1, Protocol: "5", Username: bad}
		if err := p.Validate(false); err == nil || !strings.Contains(err.Error(), "username") {
			t.Errorf("%q 应报错并点名 username，得到 %v", bad, err)
		}
	}
	ok := ConnectParams{Host: "h", Port: 1, Protocol: "5", Username: "{{params.u}}", ClientID: "{{params.sn}}-buoy"}
	if err := ok.Validate(false); err != nil {
		t.Errorf("正常模板不该报错: %v", err)
	}
}

// 嵌套 JSON 的遗嘱内容里自然有 }}：那不是模板，不能因此拒载（review C1）。
func TestValidateAcceptsNestedJSONWill(t *testing.T) {
	for _, payload := range []string{`{"state":{"online":false}}`, `{"sn":"{{params.sn}}","m":{}}`, `{{{params.sn}}}`} {
		p := ConnectParams{Host: "h", Port: 1, Protocol: "5", Will: &WillParams{Topic: "w", Payload: payload}}
		if err := p.Validate(false); err != nil {
			t.Errorf("%s 应能载入: %v", payload, err)
		}
	}
	for _, f := range []string{"testdata/environments.yaml", "testdata/connect_full.yaml", "testdata/legacy/tls_bool.yaml"} {
		if _, err := Load(f); err != nil {
			t.Errorf("%s 原来能载入，现在 %v", f, err)
		}
	}
}
