package main

import (
	"github.com/morn/buoy/core/config"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/morn/buoy/core/engine"
)

// I1：有默认值的必填项被清空之后，那条消息绝不能发出去——
// devices//battery 是「没有设备」这个地址，用例若恰好不依赖这个参数，这一轮
// 会在什么都没测到的情况下报绿。
//
// 守住它的地方现在是引擎而不是这里：ResolveInputs 在拨号之前就把这一格判成
// 阻塞并带上原因，整轮其余格照常跑完。因此这条测试断言的是「那一格阻塞、
// 原因提到这个参数、而且根本没有拨号」，而不是「整轮被拒绝启动」。
func TestClearedRequiredInputBlocksOnlyThatCell(t *testing.T) {
	dir := t.TempDir()
	// alpha 把必填项清空了，beta 没给：同一条用例只有 alpha 那一格被挡。
	writeConfig(t, dir, config.Config{},
		testEnv{ID: "alpha", Host: "b.local", Port: 1883, Protocol: "5", Params: map[string]string{"sn": ""}},
		testEnv{ID: "beta", Host: "b.local", Port: 1883, Protocol: "5"})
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
          topic: devices/{{params.sn}}/battery
          payload: "{}"
        wait:
          mode: subscribe
          topic: devices/{{params.sn}}/battery/reply
`)

	api := &API{}
	openAt(t, api, dir)
	rec := newRecorder()

	if err := launchCases(t, api, rec.sink(), []string{"c1"}, []string{"alpha"}, nil); err != nil {
		t.Fatalf("清空一个必填项不该拒绝整轮: %v", err)
	}
	api.running.Wait()

	rep, _ := rec.snapshot()
	if rep == nil {
		t.Fatal("没有收到运行报告")
	}
	if len(rep.Cases) != 1 {
		t.Fatalf("cases = %d, want 1: %+v", len(rep.Cases), rep.Cases)
	}
	cr := rep.Cases[0]
	// Blocked，不是 Error：这一格确实没跑，但它不是被测系统的故障。
	if cr.Status != engine.Blocked {
		t.Errorf("status = %q, want %q", cr.Status, engine.Blocked)
	}
	if !strings.Contains(cr.Note, "设备编号") {
		t.Errorf("note = %q, want 提到这个参数的标题", cr.Note)
	}
	// 没有拨过号：b.local 并不存在，一次拨号会留下连接层错误而不是 Blocked。
	if cr.Connection.Connected || cr.Connection.Status != engine.Blocked {
		t.Errorf("连接层 = %+v，说明在参数被挡住之前就拨号了", cr.Connection)
	}

	// 键缺席时仍然落到默认值，那一格照常跑（这里会拨号失败，但不是 Blocked）。
	if err := launchCases(t, api, rec.sink(), []string{"c1"}, []string{"beta"}, nil); err != nil {
		t.Errorf("缺席的必填项有默认值，不该被拦: %v", err)
	}
	api.Cancel()
	api.running.Wait()
}
