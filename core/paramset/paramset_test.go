package paramset

import (
	"os"
	"path/filepath"
	"testing"
)

func TestForMergesCaseOverrideOverGlobal(t *testing.T) {
	s := Set{Values: map[string]string{"sn": "SN123", "fw": "2.1"},
		Cases: map[string]map[string]string{"ota": {"fw": "9.9"}}}
	got := s.For("ota")
	if got["sn"] != "SN123" || got["fw"] != "9.9" {
		t.Errorf("got %v", got)
	}
	if s.Values["fw"] != "2.1" {
		t.Error("For 改写了 Values")
	}
}

func TestForUnknownCaseReturnsGlobalsOnly(t *testing.T) {
	s := Set{Values: map[string]string{"sn": "SN123"},
		Cases: map[string]map[string]string{"ota": {"fw": "9.9"}}}
	got := s.For("nonexistent")
	if got["sn"] != "SN123" {
		t.Errorf("want sn=SN123, got %v", got["sn"])
	}
	if len(got) != 1 {
		t.Errorf("want len 1, got %d: %v", len(got), got)
	}
}

func TestLoadMissingFileIsNotAnError(t *testing.T) {
	dir := t.TempDir()
	sets, warnings, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sets) != 0 {
		t.Errorf("want 0 sets, got %d", len(sets))
	}
	if len(warnings) != 0 {
		t.Errorf("want 0 warnings, got %v", warnings)
	}
}

func TestLoadBadYAMLReturnsWarningNotError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "paramsets.yaml")
	if err := os.WriteFile(path, []byte(":\t:\nbad yaml {{{\n"), 0644); err != nil {
		t.Fatal(err)
	}
	sets, warnings, err := Load(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sets) != 0 {
		t.Errorf("want 0 sets, got %d", len(sets))
	}
	if len(warnings) == 0 {
		t.Fatal("want at least one warning")
	}
	// Warning should mention the file path.
	found := false
	for _, w := range warnings {
		if contains(w, path) {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("warnings should mention file path %s, got %v", path, warnings)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		findSubstring(s, substr))
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
