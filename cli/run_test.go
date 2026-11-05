package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/morn/buoy/core/mqttx/testbroker"

	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// --------------------------------------------------------------------------
// param-set tests
// --------------------------------------------------------------------------

func TestRunWithParamSetFlagSelectsOnlyThatSet(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/ps-select", "test/res/ps-select"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteWithInput(reqTopic, resTopic))
	writeFile(t, dir, "paramsets.yaml", `param_sets:
  - id: set-a
    name: 参数集A
    values:
      sn: "SN-A"
  - id: set-b
    name: 参数集B
    values:
      sn: "SN-B"
`)

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--target", "local",
		"--param-set", "set-a",
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	out := stdout.String()
	// Only set-a should run → 1 case result total.
	if !strings.Contains(out, "共 1 条") {
		t.Fatalf("期望 '共 1 条'（仅 set-a），实际:\n%s", out)
	}
	if !strings.Contains(out, "set-a") {
		t.Fatalf("输出应包含 'set-a'，实际:\n%s", out)
	}
	if strings.Contains(out, "set-b") {
		t.Fatalf("输出不应包含 'set-b'，实际:\n%s", out)
	}
}

func TestRunWithoutParamSetFlagUsesAll(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/ps-all", "test/res/ps-all"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteWithInput(reqTopic, resTopic))
	writeFile(t, dir, "paramsets.yaml", `param_sets:
  - id: set-a
    name: 参数集A
    values:
      sn: "SN-A"
  - id: set-b
    name: 参数集B
    values:
      sn: "SN-B"
`)

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--target", "local",
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	out := stdout.String()
	// Both sets should run → 2 case results total.
	if !strings.Contains(out, "共 2 条") {
		t.Fatalf("期望 '共 2 条'（两个参数集），实际:\n%s", out)
	}
	if !strings.Contains(out, "set-a") {
		t.Fatalf("输出应包含 'set-a'，实际:\n%s", out)
	}
	if !strings.Contains(out, "set-b") {
		t.Fatalf("输出应包含 'set-b'，实际:\n%s", out)
	}
}

func TestInputFlagOverridesParamSetValue(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/ps-override", "test/res/ps-override"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	// Suite asserts body.sn == "OVERRIDE": param set has "ORIGINAL",
	// so the assertion only passes if --input wins.
	suitePath := writeFile(t, dir, "suite.yaml", fmt.Sprintf(`name: cli-test-override
cases:
  - id: override-case
    inputs:
      - name: sn
        label: 设备序列号
        required: true
    steps:
      - name: send
        publish:
          topic: %s
          payload: '{"sn":"{{inputs.sn}}"}'
        wait:
          mode: subscribe
          topic: %s
        assertions:
          - kind: equals
            path: body.sn
            expected: "OVERRIDE"
`, reqTopic, resTopic))
	writeFile(t, dir, "paramsets.yaml", `param_sets:
  - id: set-x
    values:
      sn: "ORIGINAL"
    cases:
      override-case:
        sn: "PER-CASE"
`)

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--target", "local",
		"--param-set", "set-x",
		"--input", "sn=OVERRIDE",
	}, &stdout, &stderr)

	// --input overrides param set → assertion passes → exit 0.
	if code != 0 {
		t.Fatalf("期望退出码 0（--input 应覆盖参数集的值），实际 %d\nstdout:\n%s\nstderr:\n%s",
			code, stdout.String(), stderr.String())
	}
}

// TestParamSetOutputShowsIDWhenNamed verifies that case result lines include
// the param set ID when named param sets are in use.
func TestParamSetOutputShowsIDWhenNamed(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/ps-show", "test/res/ps-show"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteWithInput(reqTopic, resTopic))
	writeFile(t, dir, "paramsets.yaml", `param_sets:
  - id: alpha
    values:
      sn: "SN-ALPHA"
`)

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--target", "local",
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	out := stdout.String()
	// Case result line should show the param set ID.
	found := false
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "input-case") && strings.Contains(line, "alpha") {
			found = true
			// Should have 2 " / " separators: target / case / paramSet.
			if strings.Count(line, " / ") != 2 {
				t.Fatalf("具名参数集时应有两个 ' / ' 分隔符，实际:\n%s", line)
			}
			break
		}
	}
	if !found {
		t.Fatalf("输出应包含带参数集 ID 'alpha' 的用例行，实际:\n%s", out)
	}
}

// TestAnonymousParamSetOutputUnchanged verifies that output format does not
// change when running without named param sets (backward compatibility).
func TestAnonymousParamSetOutputUnchanged(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/ps-anon", "test/res/ps-anon"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteWithInput(reqTopic, resTopic))
	// No paramsets.yaml — purely anonymous from --input.

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--target", "local",
		"--input", "sn=SN123",
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	out := stdout.String()
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "input-case") {
			// Classic format: exactly 1 " / " separator (target / case).
			if strings.Count(line, " / ") != 1 {
				t.Fatalf("匿名参数集时不应增加参数集列，实际:\n%s", line)
			}
			break
		}
	}
}
