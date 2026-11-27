package vars

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/message"
)

func TestRenderInput(t *testing.T) {
	s := Scope{
		Params: map[string]string{"sn": "SN123"},
	}
	got, err := Render("{{params.sn}}", s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "SN123" {
		t.Fatalf("got %q, want %q", got, "SN123")
	}
}

func TestRenderNestedStepResponse(t *testing.T) {
	s := Scope{
		Steps: []StepData{
			{
				Response: &message.Message{
					Body: map[string]any{
						"orderId": "ORD-42",
					},
				},
			},
		},
	}
	got, err := Render("{{steps.1.response.body.orderId}}", s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ORD-42" {
		t.Fatalf("got %q, want %q", got, "ORD-42")
	}
}

func TestRenderEnvVar(t *testing.T) {
	s := Scope{
		SysEnv: map[string]string{"expected_ttl": "30"},
	}
	got, err := Render("{{sysenv.expected_ttl}}", s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "30" {
		t.Fatalf("got %q, want %q", got, "30")
	}
}

func TestRenderBuiltins(t *testing.T) {
	s := Scope{}

	// uuid() produces different values each time
	u1, err := Render("{{uuid()}}", s)
	if err != nil {
		t.Fatalf("uuid() error: %v", err)
	}
	u2, err := Render("{{uuid()}}", s)
	if err != nil {
		t.Fatalf("uuid() error: %v", err)
	}
	if u1 == u2 {
		t.Fatalf("uuid() returned same value twice: %s", u1)
	}

	// now() is RFC3339
	n, err := Render("{{now()}}", s)
	if err != nil {
		t.Fatalf("now() error: %v", err)
	}
	if _, parseErr := time.Parse(time.RFC3339, n); parseErr != nil {
		t.Fatalf("now() not RFC3339: %q", n)
	}

	// nowms() is a numeric millisecond timestamp
	ms, err := Render("{{nowms()}}", s)
	if err != nil {
		t.Fatalf("nowms() error: %v", err)
	}
	if _, parseErr := strconv.ParseInt(ms, 10, 64); parseErr != nil {
		t.Fatalf("nowms() not a number: %q", ms)
	}

	// randint(1,10)
	r, err := Render("{{randint(1,10)}}", s)
	if err != nil {
		t.Fatalf("randint() error: %v", err)
	}
	ri, parseErr := strconv.Atoi(r)
	if parseErr != nil {
		t.Fatalf("randint() not an integer: %q", r)
	}
	if ri < 1 || ri > 10 {
		t.Fatalf("randint(1,10) = %d, out of range", ri)
	}
}

func TestMissingStepIsAnError(t *testing.T) {
	// Scope has only 1 step, template references step 2
	s := Scope{
		Steps: []StepData{
			{
				Response: &message.Message{
					Body: map[string]any{"x": "ok"},
				},
			},
		},
	}
	got, err := Render("{{steps.2.response.body.x}}", s)
	if err == nil {
		t.Fatalf("expected error for missing step 2, got value %q", got)
	}
	var pe *PathError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PathError, got %T: %v", err, err)
	}
	if !strings.Contains(pe.Error(), "steps.2") {
		t.Fatalf("error should mention full path, got: %s", pe.Error())
	}
}

func TestMissingFieldIsAnError(t *testing.T) {
	// Step 1 has a response but body lacks orderId
	s := Scope{
		Steps: []StepData{
			{
				Response: &message.Message{
					Body: map[string]any{"other": "val"},
				},
			},
		},
	}
	got, err := Render("{{steps.1.response.body.orderId}}", s)
	if err == nil {
		t.Fatalf("expected error for missing field, got value %q", got)
	}
	var pe *PathError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PathError, got %T: %v", err, err)
	}
	if !strings.Contains(pe.Error(), "orderId") {
		t.Fatalf("error should mention missing field, got: %s", pe.Error())
	}
}

func TestRenderPlainText(t *testing.T) {
	got, err := Render("no templates here", Scope{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "no templates here" {
		t.Fatalf("got %q, want %q", got, "no templates here")
	}
}

func TestRenderMultipleTemplates(t *testing.T) {
	s := Scope{
		Params: map[string]string{"a": "X", "b": "Y"},
	}
	got, err := Render("{{params.a}}-{{params.b}}", s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "X-Y" {
		t.Fatalf("got %q, want %q", got, "X-Y")
	}
}

func TestRenderArrayIndex(t *testing.T) {
	s := Scope{
		Steps: []StepData{
			{
				Response: &message.Message{
					Body: map[string]any{
						"items": []any{
							map[string]any{"id": "first"},
							map[string]any{"id": "second"},
						},
					},
				},
			},
		},
	}
	got, err := Render("{{steps.1.response.body.items.0.id}}", s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "first" {
		t.Fatalf("got %q, want %q", got, "first")
	}
}

func TestRenderStepRequest(t *testing.T) {
	s := Scope{
		Steps: []StepData{
			{
				Request: &message.Message{
					Topic: "device/cmd",
				},
			},
		},
	}
	got, err := Render("{{steps.1.request.topic}}", s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "device/cmd" {
		t.Fatalf("got %q, want %q", got, "device/cmd")
	}
}

func TestLookupParams(t *testing.T) {
	s := Scope{Params: map[string]string{"sn": "SN999"}}
	v, err := Lookup("params.sn", s)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v != "SN999" {
		t.Fatalf("got %v, want SN999", v)
	}
}

func TestLookupMissingInput(t *testing.T) {
	s := Scope{Params: map[string]string{}}
	_, err := Lookup("params.nosuch", s)
	if err == nil {
		t.Fatal("expected error for missing input")
	}
	var pe *PathError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PathError, got %T: %v", err, err)
	}
}

func TestRenderNilResponseIsAnError(t *testing.T) {
	s := Scope{
		Steps: []StepData{
			{Request: &message.Message{Topic: "t"}},
		},
	}
	_, err := Render("{{steps.1.response.body.x}}", s)
	if err == nil {
		t.Fatal("expected error when response is nil")
	}
	var pe *PathError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *PathError, got %T: %v", err, err)
	}
}

// --------------------------------------------------------------------------
// C1: Render must not mangle JSON numbers, and must render containers as JSON.
// --------------------------------------------------------------------------

func TestRenderCanonicalValues(t *testing.T) {
	body := map[string]any{
		"ts":     float64(1762070400000),
		"serial": float64(1.2345678901234567e19),
		"ratio":  2.5,
		"name":   "abc",
		"ok":     true,
		"obj":    map[string]any{"a": float64(1), "b": "x"},
		"arr":    []any{float64(1), "two"},
	}
	s := Scope{Steps: []StepData{{Response: &message.Message{Topic: "t", Body: body}}}}

	cases := []struct{ tmpl, want string }{
		{"{{steps.1.response.body.ts}}", "1762070400000"},
		{"{{steps.1.response.body.serial}}", "12345678901234567000"},
		{"{{steps.1.response.body.ratio}}", "2.5"},
		{"{{steps.1.response.body.name}}", "abc"},
		{"{{steps.1.response.body.ok}}", "true"},
		{"{{steps.1.response.body.obj}}", `{"a":1,"b":"x"}`},
		{"{{steps.1.response.body.arr}}", `[1,"two"]`},
	}
	for _, c := range cases {
		got, err := Render(c.tmpl, s)
		if err != nil {
			t.Fatalf("Render(%s) 返回错误: %v", c.tmpl, err)
		}
		if got != c.want {
			t.Errorf("Render(%s) = %q, 期望 %q", c.tmpl, got, c.want)
		}
	}
}

func TestRenderParams(t *testing.T) {
	got, err := Render("d/{{params.sn}}", Scope{Params: map[string]string{"sn": "SN1"}})
	if err != nil || got != "d/SN1" {
		t.Fatalf("got %q, %v; want d/SN1", got, err)
	}
}

func TestRenderSysEnv(t *testing.T) {
	got, err := Render("{{sysenv.HOME}}", Scope{SysEnv: map[string]string{"HOME": "/h"}})
	if err != nil || got != "/h" {
		t.Fatalf("got %q, %v; want /h", got, err)
	}
}

// 旧写法要报出新写法，而不只是「无法识别的变量来源」：用户要知道改成什么。
func TestRenderLegacyRootHint(t *testing.T) {
	for _, tmpl := range []string{"{{inputs.sn}}", "{{env.sn}}"} {
		_, err := Render(tmpl, Scope{Params: map[string]string{"sn": "X"}})
		if err == nil {
			t.Fatalf("%s: 旧写法应当报错", tmpl)
		}
		if !strings.Contains(err.Error(), "{{params.sn}}") {
			t.Errorf("%s: 错误应提示 {{params.sn}}，得到 %v", tmpl, err)
		}
	}
}

func TestParamRefs(t *testing.T) {
	got := ParamRefs(`{{params.sn}}/{{ params.fw }}/{{params.sn}}/{{params.cfg.ttl}}/{{steps.1.response.body.x}}/{{sysenv.HOME}}/{{uuid()}}`)
	want := []string{"sn", "fw", "cfg"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("ParamRefs = %v, want %v", got, want)
	}
}

func TestLegacyRoot(t *testing.T) {
	cases := []struct {
		expr      string
		old, repl string
		ok        bool
	}{
		{"inputs.sn", "inputs", "params", true},
		{"env.region", "env", "params", true},
		{"params.sn", "", "", false},
		{"environment.x", "", "", false},
	}
	for _, c := range cases {
		old, repl, ok := LegacyRoot(c.expr)
		if old != c.old || repl != c.repl || ok != c.ok {
			t.Errorf("LegacyRoot(%q) = %q,%q,%v; want %q,%q,%v", c.expr, old, repl, ok, c.old, c.repl, c.ok)
		}
	}
}
