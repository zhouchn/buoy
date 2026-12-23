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

// 环境挂两个客户端：每个客户端各跑一遍，结果行带客户端名；一个缺必填参数
// 只阻止它那一格。
func TestRunEachClientOfEnv(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "mc/req", "mc/res")
	dir := t.TempDir()
	cfg := writeConfig(t, dir, fmt.Sprintf(`defaultTimeoutMs: 3000
environments:
  - id: a
    clientParams: {sn: SN-1}
    moreClients: {dev-2: {sn: SN-2}, dev-3: {}}
    connect: {host: %s, port: %d, protocol: "5"}
`, host, port))
	suite := writeFile(t, dir, "suite.yaml", suiteWithInput("mc/req", "mc/res"))

	var stdout, stderr bytes.Buffer
	code := run([]string{"run", suite, "--config", cfg}, &stdout, &stderr)
	out := stdout.String()
	for _, want := range []string{"[通过] a / input-case / cl a", "[通过] a / input-case / dev-2", "[阻止] a / input-case / dev-3"} {
		if !strings.Contains(out, want) {
			t.Errorf("缺 %q:\n%s\n%s", want, out, stderr.String())
		}
	}
	if code != exitError {
		t.Errorf("有一格阻止，退出码 %d，想要 %d", code, exitError)
	}
}
