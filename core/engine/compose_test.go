package engine

import (
	"reflect"
	"strings"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/vars"
)

func TestComposeMergesParts(t *testing.T) {
	ep := config.Endpoint{ID: "ep", Transport: config.TransportMQTTS, Host: "b.us", Port: 8883,
		TLS: &config.ServerTLS{CAFile: "/ca.pem"}}
	cl := &config.Client{ID: "c", Protocol: "5", ClientID: "{{params.sn}}-buoy", Username: "u",
		TLS:  &config.ClientTLS{CertFile: "/c.pem", KeyFile: "/k.pem"},
		Will: &config.WillParams{Topic: "dev/{{params.sn}}/lwt", Payload: "off", QoS: 1},
		V5:   &config.V5Params{UserProperties: []config.KV{{Key: "app", Value: "buoy"}}}}
	p, blocked := Compose(ep, cl, vars.Scope{Params: map[string]string{"sn": "SN1"}}, "美西")
	if blocked != "" {
		t.Fatal(blocked)
	}
	want := config.ConnectParams{Transport: config.TransportMQTTS, Host: "b.us", Port: 8883, Protocol: "5",
		ClientID: "SN1-buoy", Username: "u",
		TLS:  &config.TLSParams{CAFile: "/ca.pem", CertFile: "/c.pem", KeyFile: "/k.pem"},
		Will: &config.WillParams{Topic: "dev/SN1/lwt", Payload: "off", QoS: 1},
		V5:   &config.V5Params{UserProperties: []config.KV{{Key: "app", Value: "buoy"}}}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("got %+v\nwant %+v", p, want)
	}
	if cl.Will.Topic != "dev/{{params.sn}}/lwt" {
		t.Error("Compose 改了客户端的遗嘱")
	}
}

func TestComposeBlocked(t *testing.T) {
	ep := config.Endpoint{ID: "ep", Host: "h", Port: 1883}
	cl := &config.Client{ID: "c", Protocol: "5", ClientID: "{{params.sn}}-buoy"}
	_, blocked := Compose(ep, cl, vars.Scope{}, "美西")
	if !strings.Contains(blocked, "sn") || !strings.Contains(blocked, "美西") {
		t.Errorf("blocked = %q", blocked)
	}
}

func TestComposeNilClient(t *testing.T) {
	p, blocked := Compose(config.Endpoint{ID: "ep", Host: "h", Port: 1883}, nil, vars.Scope{}, "e")
	if blocked != "" || p.Protocol != "3.1.1" || p.Username != "" || p.ClientID != "" || p.Host != "h" {
		t.Errorf("got %+v %q", p, blocked)
	}
}
