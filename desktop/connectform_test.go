package main

import (
	"errors"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
)

func fullConnect(t *testing.T) config.ConnectParams {
	t.Helper()
	cfg, err := config.Load("../core/config/testdata/connect_full.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Environments[0].Connect
}

func TestConnDraftRoundTrip(t *testing.T) {
	in := fullConnect(t)
	out, cleared, err := draftOfConnect(in).apply(formTemplates)
	if err != nil || cleared != 0 {
		t.Fatalf("apply: cleared %d err %v", cleared, err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不等:\n%+v\n%+v", in, out)
	}
	minimal := config.ConnectParams{Host: "h", Port: 1883, Protocol: "5"}
	if out, _, _ := draftOfConnect(minimal).apply(formTemplates); !reflect.DeepEqual(minimal, out) {
		t.Errorf("最简连接往返后多出了东西: %+v", out)
	}
}

func TestConnDraftApplyClearsV5On311(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1, Protocol: "5",
		Session: &config.SessionParams{ExpirySec: 60},
		V5:      &config.V5Params{UserProperties: []config.KV{{Key: "a", Value: "1"}}}})
	d.protocol = 0 // 3.1.1
	out, cleared, err := d.apply(formTemplates)
	if err != nil || cleared != 2 {
		t.Fatalf("cleared %d err %v", cleared, err)
	}
	if out.Session != nil || out.V5 != nil || out.Protocol != "3.1.1" {
		t.Errorf("仅 v5 的值没清干净: %+v", out)
	}
}

func TestConnDraftBadNumbers(t *testing.T) {
	for field, mod := range map[string]func(*connDraft){
		"port":                 func(d *connDraft) { d.port = "0" },
		"session.keepAliveSec": func(d *connDraft) { d.keepAlive = "abc" },
		"host":                 func(d *connDraft) { d.host = " " },
	} {
		d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1, Protocol: "5"})
		mod(&d)
		_, _, err := d.apply(formTemplates)
		var fe fieldError
		if !errors.As(err, &fe) || fe.field != field {
			t.Errorf("%s: 想要 fieldError{%s}，得到 %v", field, field, err)
		}
	}
}

func TestConnectFormShowsTLSOnlyWhenSecure(t *testing.T) {
	for _, tc := range []struct {
		transport string
		want      bool
	}{{config.TransportMQTT, false}, {config.TransportMQTTS, true}} {
		a := &app{}
		d := draftOfConnect(config.ConnectParams{Transport: tc.transport, Host: "h", Port: 1, Protocol: "5"})
		var open connGroups
		tt := ui.NewTester(func(c *ui.Context) {
			a.connectForm(c, "t", &d, &open, formConcrete, false, "")
		}, 900, 1400)
		if err := tt.Click("TLS"); tc.want && err != nil {
			t.Fatalf("%s: 找不到 TLS 组: %v", tc.transport, err)
		}
		tt.Frame()
		if got := tt.HasText("CA 证书"); got != tc.want {
			t.Errorf("%s: 显示 CA 证书 = %v", tc.transport, got)
		}
	}
}

// 「留空 = 不设遗嘱」：主题和内容都空，QoS、retain、v5 遗嘱属性一概不算（review #8）。
func TestEmptyWillTopicMeansNoWill(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1, Protocol: "5"})
	d.willQoS, d.willRetain, d.willDelay = 1, true, "5"
	p, _, err := d.apply(formTemplates)
	if err != nil || p.Will != nil {
		t.Errorf("主题内容都空应没有遗嘱: will %+v err %v", p.Will, err)
	}
	d.protocol = 0
	if p, _, err := d.apply(formTemplates); err != nil || p.Will != nil {
		t.Errorf("3.1.1 下同样: will %+v err %v", p.Will, err)
	}
	d.willPayload = "bye"
	if _, _, err := d.apply(formTemplates); err == nil {
		t.Error("写了内容没写主题应报错，不能悄悄丢掉内容")
	}
}

// core 校验出的错（TLS、模板……）带着字段到表单，那一格才能描红——原先一律
// 是 fieldError{""}，什么都不红。
func TestConnDraftValidateErrorNamesField(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 8883, Protocol: "5", Transport: config.TransportMQTTS})
	d.caFile = "{{params.ca}}"
	_, _, err := d.apply(formTemplates)
	var fe fieldError
	if !errors.As(err, &fe) || fe.field != "tlsOptions.caFile" {
		t.Errorf("想要 fieldError{tlsOptions.caFile}，得到 %#v", err)
	}
}

// 连接的表单当场查模板：不等 SaveConnections 才报、也不是不描红。
func TestConnDraftConcreteChecksTemplates(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1883, Protocol: "5"})
	d.clientID = "{{params.sn}}"
	if _, _, err := d.apply(formTemplates); err != nil {
		t.Errorf("环境的 clientId 可以写参数: %v", err)
	}
	_, _, err := d.apply(formConcrete)
	var fe fieldError
	if !errors.As(err, &fe) || fe.field != "clientId" {
		t.Errorf("连接的 clientId 写参数应报 clientId，得到 %#v", err)
	}
}

// 存连接时模板错在表单这一层就拦下，描红 Client ID。
func TestSaveConnMarksTemplateField(t *testing.T) {
	a, _ := connectApp(t, "预发 欧洲")
	s := a.mock.conn.cur()
	s.form.clientID = "{{params.sn}}"
	a.mockSaveConn()
	if s.formErrField != "clientId" {
		t.Errorf("formErrField = %q，要 clientId（err %q）", s.formErrField, s.formErr)
	}
}

// 从 mqtts / ws 切到不需要那些设置的传输：值还在表单里，但保存时会丢——当场
// 说一声；切回去提示消失、值还在。
func TestSwitchingAwayFromTLSWarns(t *testing.T) {
	a := &app{}
	d := draftOfConnect(config.ConnectParams{Transport: config.TransportMQTTS, Host: "h", Port: 8883, Protocol: "5",
		TLS: &config.TLSParams{CAFile: "/ca.pem"}})
	var open connGroups
	tt := ui.NewTester(func(c *ui.Context) {
		a.connectForm(c, "t", &d, &open, formConcrete, false, "")
	}, 900, 1400)
	if tt.HasText(msgTLSDroppedOnSave()) {
		t.Fatal("还在 mqtts 上就提示了")
	}
	d.transport = transMQTT
	tt.Frame()
	if !tt.HasText(msgTLSDroppedOnSave()) {
		t.Errorf("切到 mqtt 应提示 TLS 设置会丢; texts %q", tt.Texts())
	}
	d.transport = transMQTTS
	tt.Frame()
	if tt.HasText(msgTLSDroppedOnSave()) || d.caFile != "/ca.pem" {
		t.Errorf("切回去应不再提示、值还在: %q", d.caFile)
	}

	d = draftOfConnect(config.ConnectParams{Transport: config.TransportWS, Host: "h", Port: 8083, Protocol: "5", Path: "/ws"})
	d.transport = transMQTT
	tt.Frame()
	if !tt.HasText(msgPathDroppedOnSave()) {
		t.Errorf("ws 切到 mqtt 应提示路径会丢; texts %q", tt.Texts())
	}
}
