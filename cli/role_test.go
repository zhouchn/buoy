package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/morn/buoy/core/mqttx/testbroker"
)

// 两个环境各用各的客户端、角色相同：归因行标出角色，每个环境只有一个客户端
// 时也标——不标就看不出为什么两个不同的账号放在一起比。
func TestRunDivergenceShowsRole(t *testing.T) {
	host, port := testbroker.Start(t)
	startEcho(t, host, port, "mc/req", "mc/res")
	dir := t.TempDir()
	cfg := writeFile(t, dir, "buoy.yaml", fmt.Sprintf(`defaultTimeoutMs: 3000
endpoints:
  - {id: ep-ok, host: %s, port: %d}
  - {id: ep-down, host: 127.0.0.1, port: 1}
clients:
  - {id: cn, protocol: "5", role: 设备, endpoints: [ep-ok], params: {sn: A}}
  - {id: eu, protocol: "5", role: 设备, endpoints: [ep-down], params: {sn: B}}
environments:
  - {id: a, endpoint: ep-ok, clients: [cn]}
  - {id: b, endpoint: ep-down, clients: [eu]}
`, host, port))
	suite := writeFile(t, dir, "suite.yaml", suiteWithInput("mc/req", "mc/res"))
	var stdout, stderr bytes.Buffer
	run([]string{"run", suite, "--config", cfg}, &stdout, &stderr)
	if out := stdout.String(); !strings.Contains(out, "⚠ [设备] b 连接失败") {
		t.Errorf("归因行没有标出角色:\n%s\n%s", out, stderr.String())
	}
}
