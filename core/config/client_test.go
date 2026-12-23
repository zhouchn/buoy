package config

import (
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func testEndpoints() []Endpoint {
	return []Endpoint{
		// 美国走 TLS：带证书的客户端只能允许 TLS 接入点。
		{ID: "ep-us", Name: "美国", Transport: TransportMQTTS, Host: "us", Port: 8883},
		{ID: "ep-eu", Name: "欧洲", Transport: TransportWSS, Host: "eu", Port: 443},
		{ID: "ep-plain", Name: "明文", Host: "p", Port: 1883},
	}
}

func TestNewClientIDFromName(t *testing.T) {
	free := func(string) bool { return false }
	if got := NewClientID("FW21 Test Device", free); got != "fw21-test-device" {
		t.Errorf("got %q", got)
	}
	taken := func(id string) bool { return id == "fw21-test-device" }
	if got := NewClientID("FW21 Test Device", taken); got != "fw21-test-device-2" {
		t.Errorf("占用时 got %q", got)
	}
	random := regexp.MustCompile(`^cl-[0-9a-f]{6}$`)
	for _, name := range []string{"固件 2.1 测试设备", "--A--", ""} {
		if got := NewClientID(name, free); !random.MatchString(got) {
			t.Errorf("%q 应退回随机 id，得到 %q", name, got)
		}
	}
}

func TestRenameKeepsClientID(t *testing.T) {
	eps := testEndpoints()
	dir := t.TempDir()
	cs := []Client{{ID: "dev-a", Name: "设备 A", Protocol: "5", Endpoints: []string{"ep-us"}}}
	if err := SaveClients(dir, cs, eps); err != nil {
		t.Fatal(err)
	}
	cs[0].Name = "设备 A（改名）"
	if err := SaveClients(dir, cs, eps); err != nil {
		t.Fatal(err)
	}
	out, err := LoadClients(dir, eps)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].ID != "dev-a" || out[0].Name != "设备 A（改名）" {
		t.Errorf("改名后 %+v", out[0])
	}
}

func TestClientValidate(t *testing.T) {
	eps := testEndpoints()
	ok := Client{ID: "c", Name: "c", Protocol: "5", Endpoints: []string{"ep-us"}}
	if err := ok.Validate(eps); err != nil {
		t.Fatalf("合法客户端报错: %v", err)
	}
	cases := []struct {
		name string
		edit func(*Client)
		want string
	}{
		{"没有接入点", func(c *Client) { c.Endpoints = nil }, "endpoints"},
		{"接入点不存在", func(c *Client) { c.Endpoints = []string{"ep-xx"} }, "ep-xx"},
		{"3.1.1 带 v5 字段", func(c *Client) { c.Protocol = "3.1.1"; c.Session = &SessionParams{ExpirySec: 10} }, "session.expirySec"},
		{"证书缺私钥", func(c *Client) { c.TLS = &ClientTLS{CertFile: "/c.pem"} }, "keyFile"},
		{"坏协议", func(c *Client) { c.Protocol = "4" }, "protocol"},
		{"模板 clientId", func(c *Client) { c.ClientID = "{{params.sn}}-buoy" }, "clientId"},
		{"模板遗嘱", func(c *Client) { c.Will = &WillParams{Topic: "dev/{{params.sn}}/lwt"} }, "will.topic"},
	}
	for _, tc := range cases {
		c := ok
		tc.edit(&c)
		err := c.Validate(eps)
		var fe *FieldError
		if err == nil || !(strings.Contains(err.Error(), tc.want) || errors.As(err, &fe) && strings.Contains(fe.Field, tc.want)) {
			t.Errorf("%s: 想要提到 %s，得到 %v", tc.name, tc.want, err)
		}
	}
	for name, edit := range map[string]func(*Client){
		"匿名":   func(c *Client) { c.Username = "" },
		"证书成对": func(c *Client) { c.TLS = &ClientTLS{CertFile: "/c.pem", KeyFile: "/k.pem"} },
	} {
		c := ok
		edit(&c)
		if err := c.Validate(eps); err != nil {
			t.Errorf("%s 应通过，得到 %v", name, err)
		}
	}
	if !ok.Allows("ep-us") || ok.Allows("ep-eu") {
		t.Errorf("Allows 不对")
	}
}

func TestClientRoundTrip(t *testing.T) {
	eps := testEndpoints()
	in := []Client{
		{ID: "dev-a", Name: "设备 A", Protocol: "5", ClientID: "SN001-buoy", Username: "u", Password: "enc:v1:xx",
			TLS:       &ClientTLS{CertFile: "~/c.pem", KeyFile: "~/k.pem"},
			Will:      &WillParams{Topic: "dev/SN001/lwt", QoS: 1},
			V5:        &V5Params{UserProperties: []KV{{Key: "app", Value: "buoy"}}},
			Endpoints: []string{"ep-us", "ep-eu"}, Params: map[string]string{"sn": "SN001"}, Tags: Tags{"biz": "charging"}},
		{ID: "anon", Name: "匿名", Protocol: "3.1.1", Endpoints: []string{"ep-us"}},
	}
	dir := t.TempDir()
	if err := SaveClients(dir, in, eps); err != nil {
		t.Fatal(err)
	}
	out, err := LoadClients(dir, eps)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不等:\n%+v\n%+v", in, out)
	}
}

// ID 就是 CI 里密码变量名的来源：只许小写字母、数字和 -，否则「生产」「测试」
// 都成了 BUOY_PASSWORD___，fw-21 与 fw_21 撞成一个（review I2）。
func TestClientIDMustBeCISafe(t *testing.T) {
	eps := []Endpoint{{ID: "ep", Host: "h", Port: 1883}}
	for _, id := range []string{"生产", "fw_21", "FW21", "-x", "a b"} {
		cs := []Client{{ID: id, Protocol: "5", Endpoints: []string{"ep"}}}
		if err := checkClients(cs, eps); err == nil {
			t.Errorf("ID %q 应被拒", id)
		}
	}
	for _, id := range []string{"fw-21", "cl-3fa1c2", "dev"} {
		cs := []Client{{ID: id, Protocol: "5", Endpoints: []string{"ep"}}}
		if err := checkClients(cs, eps); err != nil {
			t.Errorf("ID %q 应可用: %v", id, err)
		}
	}
}

// 双向 TLS 证书在明文接入点上用不上：不能悄悄按匿名明文连上去报绿（review I5）。
func TestClientCertNeedsSecureEndpoints(t *testing.T) {
	eps := []Endpoint{{ID: "plain", Host: "h", Port: 1883}, {ID: "tls", Transport: TransportMQTTS, Host: "h", Port: 8883}}
	cl := Client{ID: "dev", Protocol: "5", TLS: &ClientTLS{CertFile: "/c.pem", KeyFile: "/k.pem"}, Endpoints: []string{"tls"}}
	if err := cl.Validate(eps); err != nil {
		t.Errorf("只允许 TLS 接入点应可用: %v", err)
	}
	cl.Endpoints = []string{"tls", "plain"}
	if err := cl.Validate(eps); err == nil {
		t.Error("带证书的客户端允许明文接入点应报错")
	}
}
