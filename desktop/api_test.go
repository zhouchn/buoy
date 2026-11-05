package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/creds"
)

func TestAPIOpenReturnsView(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: north
    labels:
      region: arctic
    broker:
      host: b.local
      port: 1883
      protocol: "5"
defaultTimeoutMs: 3000
`)
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "flow.yaml"), `
name: flow
cases:
  - id: f1
    name: flow case
    steps:
      - name: s1
        publish:
          topic: t/f
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/f/reply
`)

	api := &API{}
	view := api.Open(dir)

	if view.Name != filepath.Base(dir) {
		t.Errorf("Name = %q, want %q", view.Name, filepath.Base(dir))
	}
	if len(view.Targets) != 1 {
		t.Fatalf("target count = %d, want 1", len(view.Targets))
	}
	if view.Targets[0].ID != "north" {
		t.Errorf("target ID = %q, want %q", view.Targets[0].ID, "north")
	}
	if len(view.Suites) != 1 {
		t.Fatalf("suite count = %d, want 1", len(view.Suites))
	}
	if view.Suites[0].CaseCount != 1 {
		t.Errorf("CaseCount = %d, want 1", view.Suites[0].CaseCount)
	}
}

func TestAPIRecentTracksOpened(t *testing.T) {
	api := &API{}

	dir1 := t.TempDir()
	dir2 := t.TempDir()

	api.Open(dir1)
	api.Open(dir2)

	recent := api.Recent()
	if len(recent) < 2 {
		t.Fatalf("recent count = %d, want >= 2", len(recent))
	}
	// Most recent first.
	if recent[0] != dir2 {
		t.Errorf("recent[0] = %q, want %q", recent[0], dir2)
	}
	if recent[1] != dir1 {
		t.Errorf("recent[1] = %q, want %q", recent[1], dir1)
	}

	// Re-opening dir1 moves it to front.
	api.Open(dir1)
	recent = api.Recent()
	if recent[0] != dir1 {
		t.Errorf("after re-open: recent[0] = %q, want %q", recent[0], dir1)
	}
}

func TestAPIOpenIncludesCases(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: alpha
    labels:
      region: north
    broker:
      host: b.local
      port: 1883
      protocol: "5"
`)
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "flow.yaml"), `
name: flow
cases:
  - id: c1
    name: case one
    description: first case
    inputs:
      - name: device_id
        label: Device
        description: enter device id
        default: DEV001
        required: true
    steps:
      - name: s1
        publish:
          topic: t/1
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/1/reply
`)

	api := &API{}
	view := api.Open(dir)

	if len(view.Cases) != 1 {
		t.Fatalf("case count = %d, want 1", len(view.Cases))
	}
	c := view.Cases[0]
	if c.ID != "c1" {
		t.Errorf("case ID = %q, want %q", c.ID, "c1")
	}
	if c.SuiteName != "flow" {
		t.Errorf("case SuiteName = %q, want %q", c.SuiteName, "flow")
	}
	if len(c.Inputs) != 1 {
		t.Fatalf("input count = %d, want 1", len(c.Inputs))
	}
	inp := c.Inputs[0]
	if inp.Label != "Device" {
		t.Errorf("input Label = %q, want %q", inp.Label, "Device")
	}
	if !inp.Required {
		t.Error("input Required should be true")
	}
}

func TestAPIOpenTargetProtectedAndCredAlias(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: prod
    labels:
      region: north
      env: live
    protected: true
    broker:
      host: b.local
      port: 1883
      protocol: "5"
      credentialRef: prod-cred
`)
	api := &API{}
	view := api.Open(dir)

	if len(view.Targets) != 1 {
		t.Fatalf("target count = %d, want 1", len(view.Targets))
	}
	tgt := view.Targets[0]
	if !tgt.Protected {
		t.Error("expected Protected=true")
	}
	if tgt.CredAlias != "prod-cred" {
		t.Errorf("CredAlias = %q, want %q", tgt.CredAlias, "prod-cred")
	}
	// No creds store configured, so credential is not resolvable.
	if tgt.CredReady {
		t.Error("expected CredReady=false when no creds store is configured")
	}
}

func TestAPIRunValidation(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: alpha
    labels:
      region: north
    broker:
      host: b.local
      port: 1883
      protocol: "5"
  - id: beta
    labels:
      region: south
    protected: true
    broker:
      host: b2.local
      port: 1883
      protocol: "5"
`)
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "flow.yaml"), `
name: flow
cases:
  - id: c1
    name: case one
    inputs:
      - name: device_id
        label: Device
        required: true
    steps:
      - name: s1
        publish:
          topic: t/1
          payload: "{}"
        wait:
          mode: subscribe
          topic: t/1/reply
`)
	api := &API{}
	api.Open(dir)

	t.Run("no workspace loaded", func(t *testing.T) {
		empty := &API{}
		err := empty.Run([]string{"c1"}, []string{"alpha"}, nil, false)
		if err == nil {
			t.Fatal("expected error for no workspace")
		}
	})

	t.Run("unknown case ID", func(t *testing.T) {
		err := api.Run([]string{"nonexistent"}, []string{"alpha"}, nil, false)
		if err == nil {
			t.Fatal("expected error for unknown case")
		}
		if !strings.Contains(err.Error(), "nonexistent") {
			t.Errorf("error should mention the bad case ID: %v", err)
		}
	})

	t.Run("unknown target ID", func(t *testing.T) {
		err := api.Run([]string{"c1"}, []string{"missing_target"}, map[string]string{"device_id": "x"}, false)
		if err == nil {
			t.Fatal("expected error for unknown target")
		}
		if !strings.Contains(err.Error(), "missing_target") {
			t.Errorf("error should mention the bad target ID: %v", err)
		}
	})

	t.Run("protected target without unlock", func(t *testing.T) {
		err := api.Run([]string{"c1"}, []string{"beta"}, map[string]string{"device_id": "x"}, false)
		if err == nil {
			t.Fatal("expected error for protected target without unlock")
		}
	})

	t.Run("protected target with unlock passes", func(t *testing.T) {
		err := api.Run([]string{"c1"}, []string{"beta"}, map[string]string{"device_id": "x"}, true)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("missing required input", func(t *testing.T) {
		err := api.Run([]string{"c1"}, []string{"alpha"}, map[string]string{}, false)
		if err == nil {
			t.Fatal("expected error for missing required input")
		}
	})

	t.Run("valid run returns nil", func(t *testing.T) {
		err := api.Run([]string{"c1"}, []string{"alpha"}, map[string]string{"device_id": "DEV001"}, false)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

func TestAPISetCredentialValidation(t *testing.T) {
	t.Run("empty alias", func(t *testing.T) {
		api := &API{credWriter: &stubCredWriter{}}
		err := api.SetCredential("", "user", "pass")
		if err == nil {
			t.Fatal("expected error for empty alias")
		}
	})

	t.Run("empty username", func(t *testing.T) {
		api := &API{credWriter: &stubCredWriter{}}
		err := api.SetCredential("alias", "", "pass")
		if err == nil {
			t.Fatal("expected error for empty username")
		}
	})

	t.Run("empty password", func(t *testing.T) {
		api := &API{credWriter: &stubCredWriter{}}
		err := api.SetCredential("alias", "user", "")
		if err == nil {
			t.Fatal("expected error for empty password")
		}
	})

	t.Run("no writer configured", func(t *testing.T) {
		api := &API{}
		err := api.SetCredential("alias", "user", "pass")
		if err == nil {
			t.Fatal("expected error when no cred writer")
		}
	})

	t.Run("valid set succeeds", func(t *testing.T) {
		w := &stubCredWriter{}
		api := &API{credWriter: w}
		err := api.SetCredential("myalias", "user", "pass")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if w.lastAlias != "myalias" {
			t.Errorf("alias = %q, want %q", w.lastAlias, "myalias")
		}
	})

	t.Run("error message never contains password", func(t *testing.T) {
		api := &API{}
		err := api.SetCredential("alias", "user", "supersecret")
		if err != nil && strings.Contains(err.Error(), "supersecret") {
			t.Error("error message must not contain the password")
		}
	})
}

func TestAPICheckCredential(t *testing.T) {
	store := creds.Chain{stubCreds{"myalias": creds.Credential{Username: "u", Password: "p"}}}
	api := &API{creds: store}

	if !api.CheckCredential("myalias") {
		t.Error("expected true for existing credential")
	}
	if api.CheckCredential("missing") {
		t.Error("expected false for missing credential")
	}
	if api.CheckCredential("") {
		t.Error("expected false for empty alias")
	}

	// No creds store.
	noStore := &API{}
	if noStore.CheckCredential("anything") {
		t.Error("expected false when no creds store")
	}
}

// Test helpers.

type stubCredWriter struct {
	lastAlias string
}

func (w *stubCredWriter) Set(alias string, c creds.Credential) error {
	w.lastAlias = alias
	return nil
}

func (w *stubCredWriter) Delete(_ string) error { return nil }

type stubCreds map[string]creds.Credential

func (s stubCreds) Resolve(alias string) (creds.Credential, error) {
	c, ok := s[alias]
	if !ok {
		return creds.Credential{}, creds.ErrMiss
	}
	return c, nil
}

// I1：有默认值的必填项被清空之后，运行照常发起。effectiveValues 只在键缺席
// 时才填默认值，于是 "" 被送到这里，而这里此前只在「没有默认值」时才拦。
func TestRunRejectsClearedRequiredInput(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "targets.yaml"), `
targets:
  - id: alpha
    broker:
      host: b.local
      port: 1883
      protocol: "5"
`)
	suitesDir := filepath.Join(dir, "suites")
	if err := os.MkdirAll(suitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(suitesDir, "flow.yaml"), `
name: flow
cases:
  - id: c1
    name: case one
    inputs:
      - name: sn
        label: 设备编号
        default: SN-DEFAULT
        required: true
    steps:
      - name: s1
        publish:
          topic: devices/{{inputs.sn}}/battery
          payload: "{}"
        wait:
          mode: subscribe
          topic: devices/{{inputs.sn}}/battery/reply
`)

	api := &API{creds: creds.Chain{}}
	api.Open(dir)

	err := api.Run([]string{"c1"}, []string{"alpha"}, map[string]string{"sn": ""}, false)
	if err == nil {
		t.Fatal("被清空的必填项（有默认值）被接受了——一条消息会发给「没有设备」这个地址")
	}
	if !strings.Contains(err.Error(), "设备编号") {
		t.Errorf("err = %v, want 提到这个参数的标题", err)
	}

	// 键缺席时仍然落到默认值，运行照常。
	if err := api.Run([]string{"c1"}, []string{"alpha"}, nil, false); err != nil {
		t.Errorf("缺席的必填项有默认值，不该被拦: %v", err)
	}
	api.Cancel()
	api.running.Wait()
}
