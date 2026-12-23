package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/mqttx/testbroker"
)

// twoEnvYAML builds environments.yaml with environments a and b on one broker.
func twoEnvYAML(host string, port int, protected bool) string {
	return fmt.Sprintf(`defaultTimeoutMs: 3000
clientIdPrefix: buoy-test
environments:
  - id: a
    protected: %[3]v
    connect: {host: %[1]s, port: %[2]d, protocol: "5"}
  - id: b
    protected: %[3]v
    connect: {host: %[1]s, port: %[2]d, protocol: "5"}
`, host, port, protected)
}

// lineFor returns the result line for environment env, or "".
func lineFor(out, env string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "] "+env+" / ") {
			return l
		}
	}
	return ""
}

func TestRunEnvFlag(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "env/req", "env/res")
	dir := t.TempDir()
	cfg := writeConfig(t, dir, twoEnvYAML(host, port, false))
	suite := writeFile(t, dir, "suite.yaml", suiteYAML("env/req", "env/res"))

	var stdout, stderr bytes.Buffer
	run([]string{"run", suite, "--config", cfg, "--env", "a"}, &stdout, &stderr)
	if lineFor(stdout.String(), "a") == "" || lineFor(stdout.String(), "b") != "" {
		t.Fatalf("只应有 a 的结果:\n%s\n%s", stdout.String(), stderr.String())
	}
}

// 参数的优先级：--param > 客户端 params > 环境 params。
func TestRunParamFlagOverrides(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "pf/req", "pf/res")
	dir := t.TempDir()
	cfg := writeConfig(t, dir, fmt.Sprintf(`defaultTimeoutMs: 3000
environments:
  - id: a
    params: {sn: E}
    clientParams: {sn: C}
    connect: {host: %s, port: %d, protocol: "5"}
`, host, port))
	suite := writeFile(t, dir, "suite.yaml", fmt.Sprintf(`name: pf
cases:
  - id: c
    inputs: [{name: sn, label: sn, required: true}, {name: want, label: want}]
    steps:
      - name: send
        publish: {topic: pf/req, payload: '{"sn":"{{params.sn}}"}'}
        wait: {mode: subscribe, topic: pf/res}
        assertions:
          - {kind: equals, path: body.sn, expected: "{{params.want}}"}
`))
	// 不给 --param：客户端的值盖过环境的；给了 --param：它盖过两者。
	for _, c := range []struct {
		args []string
		why  string
	}{
		{[]string{"--param", "want=C"}, "客户端的 C 盖过环境的 E"},
		{[]string{"--param", "sn=P", "--param", "want=P"}, "--param 的 P 盖过客户端的 C"},
	} {
		var stdout, stderr bytes.Buffer
		run(append([]string{"run", suite, "--config", cfg, "--env", "a"}, c.args...), &stdout, &stderr)
		if l := lineFor(stdout.String(), "a"); !strings.Contains(l, "[通过]") {
			t.Errorf("%s: %q\n%s\n%s", c.why, l, stdout.String(), stderr.String())
		}
	}
}

func TestRunUnlockList(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "ul/req", "ul/res")
	dir := t.TempDir()
	cfg := writeConfig(t, dir, twoEnvYAML(host, port, true))
	suite := writeFile(t, dir, "suite.yaml", suiteYAML("ul/req", "ul/res"))

	var stdout, stderr bytes.Buffer
	run([]string{"run", suite, "--config", cfg, "--unlock", "a"}, &stdout, &stderr)
	out := stdout.String()
	if l := lineFor(out, "a"); !strings.Contains(l, "[通过]") {
		t.Errorf("a 已解锁应通过: %q\n%s", l, out)
	}
	if l := lineFor(out, "b"); !strings.Contains(l, "[阻止]") {
		t.Errorf("b 未解锁应阻止: %q\n%s", l, out)
	}
}

func TestRunUnlockAll(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "ua/req", "ua/res")
	dir := t.TempDir()
	cfg := writeConfig(t, dir, twoEnvYAML(host, port, true))
	suite := writeFile(t, dir, "suite.yaml", suiteYAML("ua/req", "ua/res"))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suite, "--config", cfg, "--unlock", "all"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("--unlock all 应两格都跑通，退出码 %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

// 必填参数可以由环境共用参数给。
func TestAnonymousPrecheckUsesEnvParams(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "ap/us/req", "ap/us/res")
	dir := t.TempDir()
	cfg := writeConfig(t, dir, fmt.Sprintf(`defaultTimeoutMs: 3000
environments:
  - id: us
    params: {prefix: ap/us}
    connect: {host: %s, port: %d, protocol: "5"}
`, host, port))
	suite := writeFile(t, dir, "suite.yaml", `name: ap
cases:
  - id: c1
    inputs: [{name: prefix, label: 前缀, required: true}]
    steps:
      - name: send
        publish: {topic: "{{params.prefix}}/req", payload: '{}'}
        wait: {mode: subscribe, topic: "{{params.prefix}}/res"}
`)
	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suite, "--config", cfg}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("环境 params 给了 prefix，应当跑通；退出码 %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

// 不给 --config 时读数据目录：桌面版里配好的环境，终端里直接能跑。
func TestRunDefaultsToDataDir(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "dd/req", "dd/res")
	data := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", data)
	writeConfig(t, data, twoEnvYAML(host, port, false))
	suite := writeFile(t, t.TempDir(), "suite.yaml", suiteYAML("dd/req", "dd/res"))

	var stdout, stderr bytes.Buffer
	run([]string{"run", suite, "--env", "a"}, &stdout, &stderr)
	if lineFor(stdout.String(), "a") == "" {
		t.Fatalf("应读到数据目录里的环境 a:\n%s\n%s", stdout.String(), stderr.String())
	}
}

// 当前目录有 environments.yaml 却没给 --config：不去猜，但说一声现在读的是哪里。
func TestRunHintsWhenCwdHasConfig(t *testing.T) {
	data := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", data)
	writeConfig(t, data, "environments: []\n")
	cwd := t.TempDir()
	writeConfig(t, cwd, "environments: []\n")
	t.Chdir(cwd)

	var stdout, stderr bytes.Buffer
	run([]string{"check"}, &stdout, &stderr)
	if !strings.Contains(stderr.String(), filepath.Join(data, "environments.yaml")) {
		t.Errorf("应提示读的是数据目录里的文件:\n%s", stderr.String())
	}
}
