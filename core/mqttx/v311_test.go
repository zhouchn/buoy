package mqttx_test

import (
	"testing"

	"github.com/morn/buoy/core/config"
)

func TestV311Transports(t *testing.T) {
	for _, tr := range []string{config.TransportMQTT, config.TransportMQTTS, config.TransportWS, config.TransportWSS} {
		roundTrip(t, "3.1.1", tr)
	}
}

func TestV311MutualTLS(t *testing.T)               { dialMutualTLS(t, "3.1.1") }
func TestV311MissingCAFileNamesField(t *testing.T) { dialMissingCA(t, "3.1.1") }

func TestV311SessionAndWill(t *testing.T) {
	f := false
	rec := dialRecorded(t, config.ConnectParams{Protocol: "3.1.1",
		Session: &config.SessionParams{KeepAliveSec: 45, Clean: &f},
		Will:    &config.WillParams{Topic: "w", Payload: "bye", QoS: 1, Retain: true}})
	c := rec.Last().Connect
	if c.Keepalive != 45 || c.Clean || !c.WillFlag || c.WillTopic != "w" || string(c.WillPayload) != "bye" || c.WillQos != 1 || !c.WillRetain {
		t.Errorf("CONNECT = keepalive %d clean %v will %v %q %q qos %d retain %v",
			c.Keepalive, c.Clean, c.WillFlag, c.WillTopic, c.WillPayload, c.WillQos, c.WillRetain)
	}
}

func TestV311Defaults(t *testing.T) {
	c := dialRecorded(t, config.ConnectParams{Protocol: "3.1.1"}).Last().Connect
	if c.Keepalive != 30 || !c.Clean || c.WillFlag {
		t.Errorf("默认 CONNECT = keepalive %d clean %v will %v", c.Keepalive, c.Clean, c.WillFlag)
	}
}
func TestV311IncomingCarriesQoSAndRetain(t *testing.T) { incomingQoSRetain(t, "3.1.1") }
