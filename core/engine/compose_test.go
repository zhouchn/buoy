package engine

import (
	"reflect"
	"testing"

	"github.com/morn/buoy/core/config"
)

func TestComposeMergesParts(t *testing.T) {
	ep := config.Endpoint{ID: "ep", Transport: config.TransportMQTTS, Host: "b.us", Port: 8883,
		TLS: &config.ServerTLS{CAFile: "/ca.pem"}}
	cl := &config.Client{ID: "c", Protocol: "5", ClientID: "SN1-buoy", Username: "u",
		TLS:  &config.ClientTLS{CertFile: "/c.pem", KeyFile: "/k.pem"},
		Will: &config.WillParams{Topic: "dev/SN1/lwt", Payload: "off", QoS: 1},
		V5:   &config.V5Params{UserProperties: []config.KV{{Key: "app", Value: "buoy"}}}}
	p := Compose(ep, cl)
	want := config.ConnectParams{Transport: config.TransportMQTTS, Host: "b.us", Port: 8883, Protocol: "5",
		ClientID: "SN1-buoy", Username: "u",
		TLS:  &config.TLSParams{CAFile: "/ca.pem", CertFile: "/c.pem", KeyFile: "/k.pem"},
		Will: &config.WillParams{Topic: "dev/SN1/lwt", Payload: "off", QoS: 1},
		V5:   &config.V5Params{UserProperties: []config.KV{{Key: "app", Value: "buoy"}}}}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("got %+v\nwant %+v", p, want)
	}
	p.Will.Topic = "changed"
	if cl.Will.Topic != "dev/SN1/lwt" {
		t.Error("Compose 的结果和客户端共用了遗嘱")
	}
}

func TestComposeNilClient(t *testing.T) {
	p := Compose(config.Endpoint{ID: "ep", Host: "h", Port: 1883}, nil)
	if p.Protocol != "3.1.1" || p.Username != "" || p.ClientID != "" || p.Host != "h" {
		t.Errorf("got %+v", p)
	}
}
