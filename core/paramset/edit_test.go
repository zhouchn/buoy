package paramset

import (
	"reflect"
	"testing"
)

var testEnvs = []string{"us", "eu"}

// Giving one environment a value must not turn the others off.
func TestWithEnvValueKeepsOtherEnvsApplicable(t *testing.T) {
	s := Set{ID: "a"}.WithEnvValue("sn", "us", "SN1", testEnvs)
	if !s.Applies("us") || !s.Applies("eu") {
		t.Fatalf("both envs should still apply, got %v", s.Environments)
	}
	if got := s.For("us")["sn"]; got != "SN1" {
		t.Errorf("us sn = %q", got)
	}
}

func TestEditsDoNotTouchTheOriginal(t *testing.T) {
	orig := Set{ID: "a", Params: map[string]string{"fw": "2.1"}}
	_ = orig.WithShared("fw", "3.0", testEnvs)
	_ = orig.PerEnv("fw", testEnvs)
	if orig.Params["fw"] != "2.1" {
		t.Fatalf("original changed: %v", orig.Params)
	}
}

func TestClearingLastValueGoesBackToImplicitAll(t *testing.T) {
	s := Set{ID: "a"}.WithEnvValue("sn", "us", "SN1", testEnvs)
	s = s.WithoutEnvValue("sn", "us", testEnvs)
	if s.Environments != nil {
		t.Fatalf("want implicit all, got %v", s.Environments)
	}
	if s.HasKey("sn") {
		t.Error("key should be gone")
	}
}

func TestPerEnvAndBack(t *testing.T) {
	s := Set{ID: "a", Params: map[string]string{"fw": "2.1"}}.PerEnv("fw", testEnvs)
	if s.IsShared("fw") {
		t.Fatal("still shared")
	}
	for _, e := range testEnvs {
		if s.For(e)["fw"] != "2.1" {
			t.Errorf("%s fw = %q", e, s.For(e)["fw"])
		}
	}
	v, ok := s.SharedValue("fw")
	if !ok || v != "2.1" {
		t.Fatalf("SharedValue = %q, %v", v, ok)
	}
	s = s.WithShared("fw", v, testEnvs)
	if !s.IsShared("fw") || s.Environments != nil {
		t.Errorf("want shared with implicit all, got %+v", s)
	}
}

func TestSharedValueRefusesDifferingValues(t *testing.T) {
	s := Set{ID: "a"}.WithEnvValue("sn", "us", "1", testEnvs).WithEnvValue("sn", "eu", "2", testEnvs)
	if _, ok := s.SharedValue("sn"); ok {
		t.Fatal("differing values must not merge")
	}
}

func TestWithAppliesKeepsLastEnv(t *testing.T) {
	s := Set{ID: "a"}.WithApplies("eu", false, testEnvs)
	if s.Applies("eu") || !s.Applies("us") {
		t.Fatalf("want only us, got %v", s.Environments)
	}
	s = s.WithApplies("us", false, testEnvs)
	if !s.Applies("us") || s.Applies("eu") {
		t.Fatalf("last env must stay on, got %v", s.Environments)
	}
	s = s.WithApplies("eu", true, testEnvs)
	if s.Environments != nil {
		t.Errorf("all on and empty should be implicit, got %v", s.Environments)
	}
}

func TestWithKeyRenamed(t *testing.T) {
	s := Set{ID: "a", Params: map[string]string{"x": "1", "y": "2"}}
	if _, err := s.WithKeyRenamed("x", "y"); err == nil {
		t.Fatal("want clash error")
	}
	s, err := s.WithKeyRenamed("x", "z")
	if err != nil || s.Params["z"] != "1" || s.HasKey("x") {
		t.Fatalf("rename: %v %v", s.Params, err)
	}
}

func TestNewIDSkipsTaken(t *testing.T) {
	if id := NewID([]Set{{ID: "set-2"}, {ID: "x"}}); id != "set-3" {
		t.Errorf("got %s", id)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	sets := []Set{
		{ID: "a", Name: "固件 2.1", Params: map[string]string{"fw": "2.1"}},
		Set{ID: "b"}.WithEnvValue("sn", "us", "SN1", testEnvs).WithApplies("eu", false, testEnvs),
	}
	if err := Save(dir, sets); err != nil {
		t.Fatal(err)
	}
	got, warnings, err := Load(dir)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("load: %v %v", err, warnings)
	}
	if !reflect.DeepEqual(got, sets) {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, sets)
	}
}
