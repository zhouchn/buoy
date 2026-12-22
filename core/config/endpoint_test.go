package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestEndpointRoundTrip(t *testing.T) {
	in := []Endpoint{
		{ID: "ep-000001", Name: "美国主站", Transport: TransportMQTTS, Host: "us1.example.com", Port: 8883,
			TLS: &ServerTLS{CAFile: "~/certs/us-ca.pem"}, Protected: true,
			Tags: Tags{"region": "us", "biz": "charging"}},
		{ID: "ep-000002", Name: "本机", Transport: TransportWS, Host: "localhost", Port: 8083, Path: "/mqtt"},
	}
	dir := t.TempDir()
	if err := SaveEndpoints(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadEndpoints(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不等:\n%+v\n%+v", in, out)
	}
}

func TestEndpointValidate(t *testing.T) {
	ok := Endpoint{ID: "ep-1", Name: "a", Host: "h", Port: 1883}
	cases := []struct {
		name  string
		edit  func(*Endpoint)
		field string
	}{
		{"空地址", func(e *Endpoint) { e.Host = "" }, "host"},
		{"端口 0", func(e *Endpoint) { e.Port = 0 }, "port"},
		{"端口过大", func(e *Endpoint) { e.Port = 65536 }, "port"},
		{"明文带 CA", func(e *Endpoint) { e.TLS = &ServerTLS{CAFile: "/ca.pem"} }, "tlsOptions"},
		{"非 ws 带路径", func(e *Endpoint) { e.Path = "/x" }, "path"},
		{"地址写模板", func(e *Endpoint) { e.Host = "{{params.h}}" }, "host"},
		{"坏传输", func(e *Endpoint) { e.Transport = "tcp" }, "transport"},
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("合法的接入点报错: %v", err)
	}
	for _, c := range cases {
		e := ok
		c.edit(&e)
		var fe *FieldError
		if err := e.Validate(); !errors.As(err, &fe) || fe.Field != c.field {
			t.Errorf("%s: 想要字段 %s 报错，得到 %v", c.name, c.field, err)
		}
	}
}

func TestEndpointTags(t *testing.T) {
	base := Endpoint{ID: "ep-1", Name: "a", Host: "h", Port: 1883}
	for _, bad := range []Tags{{"Region": "us"}, {"a b": "x"}, {"": "x"}, {"region": ""}, {"-x": "y"}} {
		e := base
		e.Tags = bad
		var fe *FieldError
		if err := e.Validate(); !errors.As(err, &fe) || fe.Field != "tags" {
			t.Errorf("tag %v 应报 tags 错，得到 %v", bad, err)
		}
	}
	e := base
	e.Tags = Tags{"region": "us", "my_tag-2": "值"}
	if err := e.Validate(); err != nil {
		t.Errorf("合法 tag 报错: %v", err)
	}
	if got := e.Tags.Keys(); !reflect.DeepEqual(got, []string{"my_tag-2", "region"}) {
		t.Errorf("Keys = %v", got)
	}
}

func TestLoadEndpointsDuplicates(t *testing.T) {
	for name, yaml := range map[string]string{
		"id":  "endpoints:\n  - {id: ep-1, name: 甲, host: h, port: 1883}\n  - {id: ep-1, name: 乙, host: h, port: 1883}\n",
		"名字": "endpoints:\n  - {id: ep-1, name: 甲, host: h, port: 1883}\n  - {id: ep-2, name: 甲, host: h, port: 1883}\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, EndpointsFile), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadEndpoints(dir)
		if err == nil || !strings.Contains(err.Error(), "ep-1") && !strings.Contains(err.Error(), "甲") {
			t.Errorf("%s 重复应报错并说出是谁，得到 %v", name, err)
		}
	}
}

func TestLoadEndpointsMissingFile(t *testing.T) {
	got, err := LoadEndpoints(t.TempDir())
	if err != nil || got != nil {
		t.Errorf("空目录应得 nil, nil，得到 %v, %v", got, err)
	}
}

func TestNewEndpointID(t *testing.T) {
	id := NewEndpointID(func(string) bool { return false })
	if !strings.HasPrefix(id, "ep-") || len(id) != 9 {
		t.Errorf("id = %q", id)
	}
}
