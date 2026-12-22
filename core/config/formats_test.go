package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatForFirstMatchWins(t *testing.T) {
	c := &Config{TopicFormats: []TopicFormat{
		{Topic: "dev/+/cmd", Codec: "hex"},
		{Topic: "dev/#", Codec: "text"},
	}}
	cases := map[string]string{
		"dev/SN1/cmd":   "hex",
		"dev/SN1/state": "text",
		"other/x":       "",
	}
	for topic, want := range cases {
		if got := c.CodecFor(topic); got != want {
			t.Errorf("CodecFor(%q) = %q, want %q", topic, got, want)
		}
	}
	if f, ok := c.FormatFor("dev/SN1/cmd"); !ok || f.Topic != "dev/+/cmd" {
		t.Errorf("FormatFor names the rule that matched: %+v %v", f, ok)
	}
	var none *Config
	if got := none.CodecFor("a"); got != "" {
		t.Errorf("nil config CodecFor = %q, want \"\"", got)
	}
}

// loadInline writes yaml as environments.yaml in a fresh directory and loads
// it.
func loadInline(t *testing.T, yaml string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, EnvironmentsFile), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadDir(dir)
}

func TestLoadTopicFormats(t *testing.T) {
	c, err := loadInline(t, `
topicFormats:
  - topic: dev/+/cmd
    codec: hex
environments: []
`)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(c.TopicFormats) != 1 || c.TopicFormats[0] != (TopicFormat{Topic: "dev/+/cmd", Codec: "hex"}) {
		t.Errorf("TopicFormats = %+v", c.TopicFormats)
	}
}

func TestRejectsBadTopicFormats(t *testing.T) {
	for yaml, want := range map[string]string{
		"topicFormats:\n  - topic: a/#/b\n    codec: hex\n": "a/#/b",
		"topicFormats:\n  - topic: a\n    codec: nope\n":    "nope",
		"topicFormats:\n  - topic: a\n":                     "第 1 条",
		"topicFormats:\n  - topic: ''\n    codec: hex\n":    "第 1 条",
	} {
		_, err := loadInline(t, yaml)
		if err == nil {
			t.Errorf("%q: want error", yaml)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %q should name %q", yaml, err, want)
		}
	}
}
