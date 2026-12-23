package main

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/config"
)

// fullConnect is the connect params of connect_full.yaml, every group and
// field set. The file keeps the old inline shape (connect under an
// environment); only its connect block is read. Its client ID and will
// topic read a parameter, which a form no longer takes: they are made
// plain values here.
func fullConnect(t *testing.T) config.ConnectParams {
	t.Helper()
	data, err := os.ReadFile("../core/config/testdata/connect_full.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Environments []struct {
			Connect config.ConnectParams `yaml:"connect"`
		} `yaml:"environments"`
	}
	if err := goyaml.Unmarshal(data, &f); err != nil || len(f.Environments) == 0 {
		t.Fatalf("connect_full.yaml: %v", err)
	}
	p := f.Environments[0].Connect
	p.ClientID = strings.ReplaceAll(p.ClientID, "{{params.sn}}", "SN1")
	if p.Will != nil {
		p.Will.Topic = strings.ReplaceAll(p.Will.Topic, "{{params.sn}}", "SN1")
	}
	return p
}

// transIndex is transport's index in connTransports, what connDraft holds.
func transIndex(transport string) int { return slices.Index(connTransports, transport) }

func TestConnDraftRoundTrip(t *testing.T) {
	in := fullConnect(t)
	out, cleared, err := draftOfConnect(in).apply()
	if err != nil || cleared != 0 {
		t.Fatalf("apply: cleared %d err %v", cleared, err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不等:\n%+v\n%+v", in, out)
	}
	minimal := config.ConnectParams{Host: "h", Port: 1883, Protocol: "5"}
	if out, _, _ := draftOfConnect(minimal).apply(); !reflect.DeepEqual(minimal, out) {
		t.Errorf("最简连接往返后多出了东西: %+v", out)
	}
}

func TestConnDraftApplyClearsV5On311(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1, Protocol: "5",
		Session: &config.SessionParams{ExpirySec: 60},
		V5:      &config.V5Params{UserProperties: []config.KV{{Key: "a", Value: "1"}}}})
	d.protocol = 0 // 3.1.1
	out, cleared, err := d.apply()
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
		_, _, err := d.apply()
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
		var open connGroup
		tt := ui.NewTester(func(c *ui.Context) {
			cf := a.connectForm(c, "t", &d, &open, false, "")
			cf.address()
			cf.identity()
			cf.advanced()
		}, 900, 1400)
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
	p, _, err := d.apply()
	if err != nil || p.Will != nil {
		t.Errorf("主题内容都空应没有遗嘱: will %+v err %v", p.Will, err)
	}
	d.protocol = 0
	if p, _, err := d.apply(); err != nil || p.Will != nil {
		t.Errorf("3.1.1 下同样: will %+v err %v", p.Will, err)
	}
	d.willPayload = "bye"
	if _, _, err := d.apply(); err == nil {
		t.Error("写了内容没写主题应报错，不能悄悄丢掉内容")
	}
}

// core 校验出的错（TLS、模板……）带着字段到表单，那一格才能描红——原先一律
// 是 fieldError{""}，什么都不红。
func TestConnDraftValidateErrorNamesField(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 8883, Protocol: "5", Transport: config.TransportMQTTS})
	d.caFile = "{{params.ca}}"
	_, _, err := d.apply()
	var fe fieldError
	if !errors.As(err, &fe) || fe.field != "tlsOptions.caFile" {
		t.Errorf("想要 fieldError{tlsOptions.caFile}，得到 %#v", err)
	}
}

// 表单当场查模板：客户端和接入点里只写值，{{…}} 当场描红那一格，不等存盘。
func TestConnDraftRejectsTemplates(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1883, Protocol: "5"})
	d.clientID = "{{params.sn}}"
	_, _, err := d.apply()
	var fe fieldError
	if !errors.As(err, &fe) || fe.field != "clientId" {
		t.Errorf("clientId 写参数应报 clientId，得到 %#v", err)
	}
}

// 从 mqtts / ws 切到不需要那些设置的传输：值还在表单里，但保存时会丢——当场
// 说一声；切回去提示消失、值还在。
func TestSwitchingAwayFromTLSWarns(t *testing.T) {
	a := &app{}
	d := draftOfConnect(config.ConnectParams{Transport: config.TransportMQTTS, Host: "h", Port: 8883, Protocol: "5",
		TLS: &config.TLSParams{CAFile: "/ca.pem"}})
	var open connGroup
	tt := ui.NewTester(func(c *ui.Context) {
		cf := a.connectForm(c, "t", &d, &open, false, "")
		cf.address()
		cf.identity()
		cf.advanced()
	}, 900, 1400)
	if tt.HasText(msgTLSDroppedOnSave()) {
		t.Fatal("还在 mqtts 上就提示了")
	}
	d.transport = transIndex(config.TransportMQTT)
	tt.Frame()
	if !tt.HasText(msgTLSDroppedOnSave()) {
		t.Errorf("切到 mqtt 应提示 TLS 设置会丢; texts %q", tt.Texts())
	}
	d.transport = transIndex(config.TransportMQTTS)
	tt.Frame()
	if tt.HasText(msgTLSDroppedOnSave()) || d.caFile != "/ca.pem" {
		t.Errorf("切回去应不再提示、值还在: %q", d.caFile)
	}

	d = draftOfConnect(config.ConnectParams{Transport: config.TransportWS, Host: "h", Port: 8083, Protocol: "5", Path: "/ws"})
	d.transport = transIndex(config.TransportMQTT)
	tt.Frame()
	if !tt.HasText(msgPathDroppedOnSave()) {
		t.Errorf("ws 切到 mqtt 应提示路径会丢; texts %q", tt.Texts())
	}
}

// 默认值提示一律在框里、一律「默认 …」，框后只有单位：原来一半写在框里一半
// 写在框后，说法有「留空为」「留空 =」「留空自动」好几种。
func TestConnectFormDefaultsSitInTheirInputs(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 8883, Protocol: "5"})
	d.transport = 1 // mqtts：TLS 一组出来
	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() {
			for g := groupTLS; g <= groupProps; g++ {
				open := g
				cf := a.connectForm(c, "f"+itoa(int(g)), &d, &open, false, "")
				cf.address()
				cf.identity()
				cf.advanced()
			}
		})
	}, 900, 3000)
	// 框里的淡字测不到（Tester 只给画出来的字），测的是框外：说明在，单位后面
	// 不再跟着默认值。淡字的写法由 TestMsgDefault 守。
	if !tt.HasText(msgCertPathNote()) {
		t.Errorf("证书路径的说明不见了; texts %q", tt.Texts())
	}
	for _, unit := range []string{"秒", "字节"} {
		if !tt.HasText(unit) {
			t.Errorf("框后没有单位 %q", unit)
		}
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "留空") {
			t.Errorf("还有旧说法 %q", s)
		}
		if strings.Contains(s, "·") && (strings.HasPrefix(s, "秒") || strings.HasPrefix(s, "字节")) {
			t.Errorf("框后除了单位还有别的: %q", s)
		}
	}
}

// 是数就空一格，是一种效果就连着写。
func TestMsgDefault(t *testing.T) {
	for in, want := range map[string]string{"30": "默认 30", "不过期": "默认不过期", "匿名": "默认匿名", "": "默认"} {
		if got := msgDefault(in); got != want {
			t.Errorf("msgDefault(%q) = %q, want %q", in, got, want)
		}
	}
}
