package engine

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx/testbroker"
	"github.com/morn/buoy/core/suite"
)

func fullParams() config.ConnectParams {
	f := false
	return config.ConnectParams{
		Transport: config.TransportWSS, Host: "b", Port: 8084, Path: "/ws", Protocol: "5",
		ClientID: "{{params.sn}}-buoy", Username: "{{params.u}}", CredentialRef: "old",
		TLS:     &config.TLSParams{CAFile: "/ca.pem", Insecure: true},
		Session: &config.SessionParams{KeepAliveSec: 45, Clean: &f, ExpirySec: 120},
		Will:    &config.WillParams{Topic: "d/{{params.sn}}/lwt", Payload: "{{params.sn}}", QoS: 1, ContentType: "text/plain"},
		V5:      &config.V5Params{UserProperties: []config.KV{{Key: "a", Value: "1"}}},
	}
}

func TestDialOptionsCarriesEveryField(t *testing.T) {
	in := fullParams()
	o := dialOptions(in, rendered{clientID: "SN1-buoy", username: "u", willTopic: "d/SN1/lwt", willPayload: "off"}, "pw", 3*time.Second)
	if o.ClientID != "SN1-buoy" || o.Username != "u" || o.Will.Topic != "d/SN1/lwt" || o.Will.Payload != "off" || o.CredentialRef != "" {
		t.Errorf("渲染值没换上: %+v", o.ConnectParams)
	}
	if o.Password != "pw" || o.ConnectTimeout != 3*time.Second {
		t.Errorf("password/timeout = %q %v", o.Password, o.ConnectTimeout)
	}
	if in.Will.Topic != "d/{{params.sn}}/lwt" {
		t.Error("dialOptions 改了环境原来的遗嘱")
	}
	got := o.ConnectParams
	got.ClientID, got.Username, got.CredentialRef = in.ClientID, in.Username, in.CredentialRef
	w := *got.Will
	w.Topic, w.Payload = in.Will.Topic, in.Will.Payload
	got.Will = &w
	if !reflect.DeepEqual(got, in) {
		t.Errorf("其余字段应原样带过去:\n%+v\n%+v", got, in)
	}
}

func TestCheckOptionsExceptions(t *testing.T) {
	in := dialOptions(fullParams(), rendered{clientID: "fixed"}, "", 0)
	o := checkOptions(in, "chk")
	if !o.CleanStart() || o.Session.ExpirySec != 0 || o.Will != nil {
		t.Errorf("巡检应 clean、无会话过期、无遗嘱: clean %v expiry %d will %v", o.CleanStart(), o.Session.ExpirySec, o.Will)
	}
	if !strings.HasPrefix(o.ClientID, "chk") || o.ClientID == "fixed" {
		t.Errorf("巡检 clientId = %q", o.ClientID)
	}
	if o.Transport != config.TransportWSS || o.TLS == nil || o.V5 == nil || o.KeepAlive() != 45 {
		t.Errorf("传输、证书、v5 属性、keepalive 应照用: %+v", o.ConnectParams)
	}
	if in.Session.ExpirySec != 120 || in.Will == nil {
		t.Error("checkOptions 改了传入的值")
	}
}

func TestWillTemplateMissingParamBlocks(t *testing.T) {
	h, p, ids := testbroker.StartWithClientIDs(t)
	cfg := &config.Config{DefaultTimeoutMS: 1000, ClientIDPrefix: "buoy-test"}
	target := config.Environment{ID: "tgt-w", Connect: config.ConnectParams{Host: h, Port: p, Protocol: "5",
		Will: &config.WillParams{Topic: "lwt", Payload: "{{params.sn}}"}}}
	tc := suite.Case{ID: "c1", Steps: []suite.Step{{Name: "s1", Wait: suite.Wait{Mode: "subscribe", Topic: "x"}}}}
	res := (&Runner{Cfg: cfg, Creds: noopCreds{}}).RunCase(context.Background(), target, tc, nil)
	if res.Status != Blocked || !strings.Contains(res.Note, "sn") {
		t.Errorf("想要 Blocked 且说明缺 sn，得到 %s %q", res.Status, res.Note)
	}
	if len(ids.All()) != 0 {
		t.Errorf("缺遗嘱参数却拨了号: %v", ids.All())
	}
}

func TestLegacyTLSEnvDialsSecure(t *testing.T) {
	cfg, err := config.Load("../config/testdata/legacy/tls_bool.yaml")
	if err != nil {
		t.Fatal(err)
	}
	o := dialOptions(cfg.Environments[0].Connect, rendered{}, "", 0)
	if o.EffectiveTransport() != config.TransportMQTTS {
		t.Errorf("旧 tls: true 的环境拨号走 %q", o.EffectiveTransport())
	}
}
