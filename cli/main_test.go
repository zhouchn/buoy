package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"

	// Force registration of codecs and verifiers.
	_ "github.com/morn/buoy/core/codec"
	_ "github.com/morn/buoy/core/verify"
)

// --------------------------------------------------------------------------
// helpers
// --------------------------------------------------------------------------

// writeFile creates a temporary file with the given content and returns its path.
func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatalf("写文件 %s 失败: %v", p, err)
	}
	return p
}

// configYAML builds a minimal buoy.yaml for one target.
func configYAML(host string, port int, targetID string) string {
	return fmt.Sprintf(`defaultTimeoutMs: 5000
clientIdPrefix: buoy-test
environments:
  - id: %s
    connect:
      host: %s
      port: %d
      protocol: "5"
`, targetID, host, port)
}

// suiteYAML builds a minimal suite with one echo-based case.
func suiteYAML(reqTopic, resTopic string) string {
	return fmt.Sprintf(`name: cli-test
cases:
  - id: echo-case
    steps:
      - name: echo
        publish:
          topic: %s
          payload: '{"v":1}'
        wait:
          mode: subscribe
          topic: %s
        assertions:
          - kind: equals
            path: body.v
            expected: "1"
`, reqTopic, resTopic)
}

// suiteYAMLFailing builds a suite that will fail assertion (expect 999 but echo returns 1).
func suiteYAMLFailing(reqTopic, resTopic string) string {
	return fmt.Sprintf(`name: cli-test-fail
cases:
  - id: fail-case
    steps:
      - name: check-val
        publish:
          topic: %s
          payload: '{"v":1}'
        wait:
          mode: subscribe
          topic: %s
        assertions:
          - kind: equals
            path: body.v
            expected: "999"
`, reqTopic, resTopic)
}

// suiteWithInput builds a suite requiring an input parameter.
func suiteWithInput(reqTopic, resTopic string) string {
	return fmt.Sprintf(`name: cli-test-input
cases:
  - id: input-case
    inputs:
      - name: sn
        label: 设备序列号
        required: true
    steps:
      - name: send
        publish:
          topic: %s
          payload: '{"sn":"{{params.sn}}"}'
        wait:
          mode: subscribe
          topic: %s
`, reqTopic, resTopic)
}

// startEcho subscribes to reqTopic and echoes back on resTopic.
func startEcho(t *testing.T, host string, port int, reqTopic, resTopic string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	c, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("echo-cli")}})
	if err != nil {
		t.Fatalf("echo responder: dial failed: %v", err)
	}
	t.Cleanup(func() { c.Close() })

	if _, err := c.Subscribe(ctx, reqTopic, 0); err != nil {
		t.Fatalf("echo responder: subscribe failed: %v", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-c.Incoming():
				if !ok {
					return
				}
				_ = c.Publish(ctx, mqttx.PublishMsg{
					Topic: resTopic, Payload: msg.Raw, QoS: 0,
				})
			}
		}
	}()
}

// --------------------------------------------------------------------------
// tests
// --------------------------------------------------------------------------

func TestRunExitsZeroOnSuccess(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/zero", "test/res/zero"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteYAML(reqTopic, resTopic))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suitePath, "--config", cfgPath, "--env", "local"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestRunExitsOneOnAssertionFailure(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/one", "test/res/one"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteYAMLFailing(reqTopic, resTopic))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suitePath, "--config", cfgPath, "--env", "local"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("期望退出码 1，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestRunExitsTwoOnConnectionError(t *testing.T) {
	dir := t.TempDir()
	// Point to a port that nothing is listening on.
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML("127.0.0.1", 19999, "dead"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteYAML("a", "b"))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suitePath, "--config", cfgPath, "--env", "dead"}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("期望退出码 2，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestRunExitsThreeOnMissingSuiteFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"run", "/no/such/file.yaml"}, &stdout, &stderr)

	if code != 3 {
		t.Fatalf("期望退出码 3，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "/no/such/file.yaml") {
		t.Fatalf("错误信息应包含文件路径，实际:\n%s", stderr.String())
	}
}

func TestParamFlagParsesKeyValue(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/input", "test/res/input"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteWithInput(reqTopic, resTopic))

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--env", "local",
		"--param", "sn=SN123",
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
}

func TestMissingRequiredInputNamesLabel(t *testing.T) {
	host, port := testbroker.Start(t)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteWithInput("a", "b"))

	var stdout, stderr bytes.Buffer
	// No --param flag: the required input "sn" (label "设备序列号") is missing.
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--env", "local",
	}, &stdout, &stderr)

	// Missing required input is a usage error → exit code 3 (pre-checked in CLI).
	if code != 3 {
		t.Fatalf("期望退出码 3，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "设备序列号") {
		t.Fatalf("错误信息应包含参数标签「设备序列号」，实际:\n%s", stderr.String())
	}
}

func TestJSONFlagWritesReport(t *testing.T) {
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/json", "test/res/json"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))
	suitePath := writeFile(t, dir, "suite.yaml", suiteYAML(reqTopic, resTopic))
	jsonPath := filepath.Join(dir, "report.json")

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"run", suitePath,
		"--config", cfgPath,
		"--env", "local",
		"--json", jsonPath,
	}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("读取 JSON 报告失败: %v", err)
	}

	var rep map[string]any
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatalf("JSON 报告不是合法 JSON: %v", err)
	}
	if _, ok := rep["summary"]; !ok {
		t.Fatal("JSON 报告缺少 summary 字段")
	}
	if _, ok := rep["cases"]; !ok {
		t.Fatal("JSON 报告缺少 cases 字段")
	}
}

func TestExitCodeTwoPrioritizedOverOne(t *testing.T) {
	// When both assertion failures (exit 1) and connection errors (exit 2) exist,
	// exit code 2 must win — it signals infrastructure issues.
	host, port := testbroker.Start(t)
	reqTopic, resTopic := "test/req/prio", "test/res/prio"
	startEcho(t, host, port, reqTopic, resTopic)

	dir := t.TempDir()
	// Two targets: one real (will fail assertion), one dead (connection error).
	cfgContent := fmt.Sprintf(`defaultTimeoutMs: 2000
clientIdPrefix: buoy-test
environments:
  - id: ok-target
    connect:
      host: %s
      port: %d
      protocol: "5"
  - id: dead-target
    connect:
      host: 127.0.0.1
      port: 19999
      protocol: "5"
`, host, port)
	cfgPath := writeFile(t, dir, "buoy.yaml", cfgContent)
	suitePath := writeFile(t, dir, "suite.yaml", suiteYAMLFailing(reqTopic, resTopic))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suitePath, "--config", cfgPath}, &stdout, &stderr)

	if code != 2 {
		t.Fatalf("期望退出码 2（错误优先于失败），实际 %d\nstdout:\n%s\nstderr:\n%s",
			code, stdout.String(), stderr.String())
	}
}

func TestCheckDoesNotPublish(t *testing.T) {
	host, port, counter := testbroker.StartWithCounter(t)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAML(host, port, "local"))

	var stdout, stderr bytes.Buffer
	code := run([]string{"check", "--config", cfgPath, "--env", "local"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("期望退出码 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	// The publish count must be zero — check connects but never publishes.
	if c := counter.Count(); c != 0 {
		t.Fatalf("check 不应发布消息，但 broker 计数器为 %d", c)
	}

	// Positive control: verify the counter can detect publishes by actually
	// publishing through the same broker. This ensures the hook is working.
	ctx := context.Background()
	client, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{Host: host, Port: port, Protocol: "5", ClientID: mqttx.NewClientID("verify-counter")}})
	if err != nil {
		t.Fatalf("验证计数器: 连接失败: %v", err)
	}
	defer client.Close()
	if err := client.Publish(ctx, mqttx.PublishMsg{
		Topic: "test/verify-counter", Payload: []byte("x"),
	}); err != nil {
		t.Fatalf("验证计数器: 发布失败: %v", err)
	}
	// Poll until broker has processed the publish (no bare time.Sleep).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if counter.Count() > 0 {
			return // positive control passed
		}
		runtime.Gosched()
	}
	t.Fatal("阳性对照失败: 计数器 hook 未工作")
}

// --------------------------------------------------------------------------
// I3: 用例写法错误不能报成连接层故障
//
// 规范 §4 的核心价值就是「连接层 / 业务层」分得清。correlation 模式配
// 3.1.1 环境是 YAML 写法问题，和「broker 挂了」是两回事；而且 CLI 拿着
// suite 和 config 的那一刻就知道，和缺参数完全对称，应当同样退出 3。
// --------------------------------------------------------------------------

// configYAMLProtocol builds a buoy.yaml for one target with a given protocol.
func configYAMLProtocol(host string, port int, targetID, protocol string) string {
	return fmt.Sprintf(`defaultTimeoutMs: 5000
clientIdPrefix: buoy-test
environments:
  - id: %s
    connect:
      host: %s
      port: %d
      protocol: "%s"
`, targetID, host, port, protocol)
}

func TestCorrelationOn311TargetExitsThree(t *testing.T) {
	host, port := testbroker.Start(t)

	dir := t.TempDir()
	cfgPath := writeFile(t, dir, "buoy.yaml", configYAMLProtocol(host, port, "legacy", "3.1.1"))
	suitePath := writeFile(t, dir, "suite.yaml", `name: cli-test-corr
cases:
  - id: corr-case
    steps:
      - name: 查询
        publish:
          topic: cmd/x/query
          payload: '{}'
        wait:
          mode: correlation
          topic: reply/x/query
`)

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suitePath, "--config", cfgPath, "--env", "legacy"}, &stdout, &stderr)

	if code != 3 {
		t.Fatalf("期望退出码 3（用法错误），实际 %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	out := stderr.String()
	for _, want := range []string{"corr-case", "查询", "legacy", "3.1.1"} {
		if !strings.Contains(out, want) {
			t.Errorf("错误信息里应当点名 %q，实际:\n%s", want, out)
		}
	}
}

// 环境 id 是随机串，人记不住：--env 和 --unlock 也认名字。
func TestEnvFlagsAcceptNames(t *testing.T) {
	cfg := &config.Config{Environments: []config.Environment{
		{ID: "e7f3a9", Name: "线上欧洲"},
		{ID: "pre"},
	}}
	got := parseEnvs(cfg, "线上欧洲,pre,没有这个", false)
	if strings.Join(got, ",") != "e7f3a9,pre,没有这个" {
		t.Errorf("--env 应把名字换成 id，认不出的原样交给引擎报错，得到 %v", got)
	}
	if parseEnvs(cfg, "", false) != nil || parseEnvs(cfg, "pre", true) != nil {
		t.Error("不指定或 --all 应表示全部")
	}
	if got := parseUnlock(cfg, "线上欧洲", nil); strings.Join(got, ",") != "e7f3a9" {
		t.Errorf("--unlock 应把名字换成 id，得到 %v", got)
	}
}

// TestCheckSaysWhatItSkips: 巡检的三条例外要说出来，不是静默忽略。
func TestCheckSaysWhatItSkips(t *testing.T) {
	host, port := testbroker.Start(t)
	cfgPath := writeFile(t, t.TempDir(), "buoy.yaml", configYAML(host, port, "local"))
	var stdout, stderr bytes.Buffer
	run([]string{"check", "--config", cfgPath, "--env", "local"}, &stdout, &stderr)
	for _, want := range []string{"随机 clientId", "clean 会话", "不带遗嘱"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("check 输出缺 %q:\n%s", want, stdout.String())
		}
	}
	var help bytes.Buffer
	run([]string{"check", "-h"}, &help, &help)
	if !strings.Contains(help.String(), "不带遗嘱") {
		t.Errorf("check -h 缺巡检例外说明:\n%s", help.String())
	}
}
