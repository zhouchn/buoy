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
	cfg := writeFile(t, dir, "environments.yaml", twoEnvYAML(host, port, false))
	suite := writeFile(t, dir, "suite.yaml", suiteYAML("env/req", "env/res"))

	var stdout, stderr bytes.Buffer
	run([]string{"run", suite, "--config", cfg, "--env", "a"}, &stdout, &stderr)
	if lineFor(stdout.String(), "a") == "" || lineFor(stdout.String(), "b") != "" {
		t.Fatalf("只应有 a 的结果:\n%s\n%s", stdout.String(), stderr.String())
	}
}

// --param 只盖参数集的共用值：按环境给的值是那个环境需要的账号、设备，一个
// 命令行值不可能同时对所有环境都对。
func TestRunParamFlagOverridesShared(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "pf/req", "pf/res")
	dir := t.TempDir()
	cfg := writeFile(t, dir, "environments.yaml", twoEnvYAML(host, port, false))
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
	writeFile(t, dir, "paramsets.yaml", `param_sets:
  - id: s
    params: {sn: S, want: P}
    environments:
      a: {sn: X, want: X}
      b: {}
`)
	// 两个环境共用一个 broker 和一对 topic，同一轮里回包会串台：分开跑。
	for _, env := range []string{"a", "b"} {
		var stdout, stderr bytes.Buffer
		run([]string{"run", suite, "--config", cfg, "--env", env, "--param", "sn=P"}, &stdout, &stderr)
		if l := lineFor(stdout.String(), env); !strings.Contains(l, "[通过]") {
			t.Errorf("%s 应通过（a 用按环境的 X，b 用 --param 的 P）: %q\n%s\n%s", env, l, stdout.String(), stderr.String())
		}
	}
}

func TestRunUnlockList(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "ul/req", "ul/res")
	dir := t.TempDir()
	cfg := writeFile(t, dir, "environments.yaml", twoEnvYAML(host, port, true))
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
	cfg := writeFile(t, dir, "environments.yaml", twoEnvYAML(host, port, true))
	suite := writeFile(t, dir, "suite.yaml", suiteYAML("ua/req", "ua/res"))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suite, "--config", cfg, "--unlock", "all"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("--unlock all 应两格都跑通，退出码 %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
}

func TestRunPrintsParamSetWarnings(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "pw/req", "pw/res")
	dir := t.TempDir()
	cfg := writeFile(t, dir, "environments.yaml", configYAML(host, port, "local"))
	suite := writeFile(t, dir, "suite.yaml", suiteWithInput("pw/req", "pw/res"))
	writeFile(t, dir, "paramsets.yaml", "param_sets:\n  - id: s\n    params: {sn: X, SNN: typo}\n")

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suite, "--config", cfg}, &stdout, &stderr)
	if !strings.Contains(stderr.String(), "SNN") {
		t.Errorf("stderr 应警告拼错的键 SNN:\n%s", stderr.String())
	}
	if code != 0 {
		t.Errorf("警告不该改变退出码，得到 %d\n%s", code, stdout.String())
	}
}

func TestRunLegacyTargetsFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "targets.yaml", "targets: []\n")
	suite := writeFile(t, dir, "suite.yaml", suiteYAML("x", "y"))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suite, "--config", dir + "/environments.yaml"}, &stdout, &stderr)
	if code != exitUsageError {
		t.Errorf("退出码 %d，want %d", code, exitUsageError)
	}
	if !strings.Contains(stderr.String(), "environments.yaml") || !strings.Contains(stderr.String(), "targets.yaml") {
		t.Errorf("stderr 应说明改名:\n%s", stderr.String())
	}
}

func TestRunHeaderCountsApplicableCells(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "hc/req", "hc/res")
	dir := t.TempDir()
	cfg := writeFile(t, dir, "environments.yaml", twoEnvYAML(host, port, false))
	suite := writeFile(t, dir, "suite.yaml", suiteWithInput("hc/req", "hc/res"))
	writeFile(t, dir, "paramsets.yaml", "param_sets:\n  - id: s\n    environments:\n      a: {sn: X}\n")

	var stdout, stderr bytes.Buffer
	run([]string{"run", suite, "--config", cfg}, &stdout, &stderr)
	if !strings.Contains(stdout.String(), "实际 1 格") || !strings.Contains(stdout.String(), "共 1 条") {
		t.Errorf("表头应按适用的格子计数:\n%s", stdout.String())
	}
}

// 没有 paramsets.yaml 时，必填参数可以由环境共用参数给：预检要按环境合并，
// 而不是只看 --param。
func TestAnonymousPrecheckUsesEnvParams(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "ap/us/req", "ap/us/res")
	dir := t.TempDir()
	cfg := writeFile(t, dir, "environments.yaml", fmt.Sprintf(`defaultTimeoutMs: 3000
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

// 选中的环境和参数集适用的环境没有交集：一格都不跑，不能报绿。
func TestRunZeroCellsIsNotGreen(t *testing.T) {
	host, port := testbroker.Start(t)
	dir := t.TempDir()
	cfg := writeFile(t, dir, "environments.yaml", twoEnvYAML(host, port, false))
	suite := writeFile(t, dir, "suite.yaml", suiteYAML("z/req", "z/res"))
	writeFile(t, dir, "paramsets.yaml", "param_sets:\n  - id: s\n    environments:\n      b: {}\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suite, "--config", cfg, "--env", "a"}, &stdout, &stderr)
	if code == exitOK {
		t.Fatalf("一格没跑却退出 0\n%s\n%s", stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), msgNothingRan()) {
		t.Errorf("stderr 应说明一格也没跑: %s", stderr.String())
	}
}

// 不给 --config 时读数据目录：桌面版里配好的环境，终端里直接能跑。
func TestRunDefaultsToDataDir(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "dd/req", "dd/res")
	data := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", data)
	writeFile(t, data, "environments.yaml", twoEnvYAML(host, port, false))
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
	writeFile(t, data, "environments.yaml", "environments: []\n")
	cwd := t.TempDir()
	writeFile(t, cwd, "environments.yaml", "environments: []\n")
	t.Chdir(cwd)

	var stdout, stderr bytes.Buffer
	run([]string{"check"}, &stdout, &stderr)
	if !strings.Contains(stderr.String(), filepath.Join(data, "environments.yaml")) {
		t.Errorf("应提示读的是数据目录里的文件:\n%s", stderr.String())
	}
}

// 不给 --config 时参数集也从数据目录读，而不是当前目录。
func TestRunReadsParamSetsFromDataDir(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "dp/req", "dp/res")
	data := t.TempDir()
	t.Setenv("BUOY_DATA_DIR", data)
	writeFile(t, data, "environments.yaml", configYAML(host, port, "local"))
	writeFile(t, data, "paramsets.yaml", "param_sets:\n  - id: s\n    params: {sn: X, SNN: typo}\n")
	suite := writeFile(t, t.TempDir(), "suite.yaml", suiteWithInput("dp/req", "dp/res"))
	t.Chdir(t.TempDir())

	var stdout, stderr bytes.Buffer
	run([]string{"run", suite}, &stdout, &stderr)
	if !strings.Contains(stderr.String(), "SNN") {
		t.Errorf("应读到数据目录里的参数集并警告 SNN:\n%s\n%s", stdout.String(), stderr.String())
	}
}
