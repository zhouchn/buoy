package engine

import (
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
)

func fullParams() config.ConnectParams {
	f := false
	return config.ConnectParams{
		Transport: config.TransportWSS, Host: "b", Port: 8084, Path: "/ws", Protocol: "5",
		ClientID: "{{params.sn}}-buoy", Username: "{{params.u}}",
		TLS:     &config.TLSParams{CAFile: "/ca.pem", Insecure: true},
		Session: &config.SessionParams{KeepAliveSec: 45, Clean: &f, ExpirySec: 120},
		Will:    &config.WillParams{Topic: "d/{{params.sn}}/lwt", Payload: "{{params.sn}}", QoS: 1, ContentType: "text/plain"},
		V5:      &config.V5Params{UserProperties: []config.KV{{Key: "a", Value: "1"}}},
	}
}

func TestCheckOptionsExceptions(t *testing.T) {
	p := fullParams()
	p.ClientID = "fixed"
	in := mqttx.Options{ConnectParams: p}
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
