package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConnectionsMissingFileIsEmpty(t *testing.T) {
	got, err := LoadConnections(t.TempDir())
	if err != nil || got != nil {
		t.Errorf("空目录应得 nil, nil，得到 %v, %v", got, err)
	}
}

func TestConnectionsRoundTrip(t *testing.T) {
	in := []Connection{
		{ID: "c-1", Name: "本机", AutoReconnect: true,
			Connect:       ConnectParams{Transport: TransportWS, Host: "localhost", Port: 8083, Protocol: "5", Username: "dev"},
			Subscriptions: []Subscription{{Topic: "devices/+/status"}, {Topic: "devices/#", QoS: 1, Paused: true}}},
		{ID: "c-2", Name: "生产调试", Protected: true, FromEnv: "us-prod",
			Connect: ConnectParams{Transport: TransportMQTTS, Host: "b", Port: 8883, Protocol: "3.1.1", ClientID: "SN1-buoy"}},
	}
	dir := t.TempDir()
	if err := SaveConnections(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadConnections(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不等:\n%+v\n%+v", in, out)
	}
}

func writeConnections(t *testing.T, yaml string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConnectionsFile), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestConnectionsRejectTemplates(t *testing.T) {
	dir := writeConnections(t, "connections:\n  - id: c-1\n    name: 甲\n    connect:\n      host: h\n      port: 1\n      protocol: \"5\"\n      username: \"{{params.u}}\"\n")
	_, err := LoadConnections(dir)
	if err == nil || !strings.Contains(err.Error(), "甲") || !strings.Contains(err.Error(), "username") {
		t.Errorf("想要含连接名与 username 的报错，得到 %v", err)
	}
}

func TestConnectionsRejectDuplicateID(t *testing.T) {
	dir := writeConnections(t, "connections:\n  - id: c-1\n    connect: {host: h, port: 1, protocol: \"5\"}\n  - id: c-1\n    connect: {host: h, port: 2, protocol: \"5\"}\n")
	if _, err := LoadConnections(dir); err == nil || !strings.Contains(err.Error(), "c-1") {
		t.Errorf("重复 ID 应报错并点名，得到 %v", err)
	}
}

func TestNewConnectionID(t *testing.T) {
	id := NewConnectionID(func(string) bool { return false })
	if !strings.HasPrefix(id, "c-") || len(id) <= 2 {
		t.Errorf("ID %q 应以 c- 开头", id)
	}
}

func TestConnectionsRejectBadSubscriptions(t *testing.T) {
	for name, subs := range map[string]string{
		"坏主题":   "[{topic: \"a/#/b\"}]",
		"空主题":   "[{topic: \"\"}]",
		"QoS 3": "[{topic: a, qos: 3}]",
		"重复":    "[{topic: a}, {topic: a, paused: true}]",
	} {
		dir := writeConnections(t, "connections:\n  - id: c-1\n    name: 甲\n    connect: {host: h, port: 1, protocol: \"5\"}\n    subscriptions: "+subs+"\n")
		if _, err := LoadConnections(dir); err == nil || !strings.Contains(err.Error(), "甲") {
			t.Errorf("%s: 想要点名连接的报错，得到 %v", name, err)
		}
	}
}
