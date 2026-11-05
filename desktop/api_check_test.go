package main

import (
	"fmt"
	"net"
	"testing"
	"time"
)

func TestCheckIncludesProtectedTargets(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir+"/targets.yaml", `
targets:
  - id: open-1
    labels:
      region: north
    broker:
      host: 127.0.0.1
      port: 19999
      protocol: "5"
  - id: guarded-1
    labels:
      region: north
    protected: true
    broker:
      host: 127.0.0.1
      port: 19999
      protocol: "5"
defaultTimeoutMs: 1000
connectTimeoutMs: 500
`)

	api := &API{}
	api.Open(dir)

	results, err := api.Check([]string{"open-1", "guarded-1"})
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}

	// Protected target must appear in results and be genuinely probed (not blocked).
	found := false
	for _, r := range results {
		if r.TargetID == "guarded-1" {
			found = true
			if r.Status == "blocked" {
				t.Error("protected target was blocked; health check should probe it regardless")
			}
		}
	}
	if !found {
		t.Error("guarded-1 not in results")
	}
}

func TestCheckBeforeWorkspaceOpen(t *testing.T) {
	api := &API{}
	_, err := api.Check(nil)
	if err == nil {
		t.Fatal("Check should return an error before workspace is open")
	}
}

// I4：巡检并发拨号所有目标，连到一个黑洞主机可以远超 connectTimeoutMs。
// 期间界面上该区域唯一的控件是禁用的，没有取消就等于「进得去出不来」。
func TestCancelCheckStopsProbeInProgress(t *testing.T) {
	// 一个只 accept、永不回应的监听器就是「黑洞主机」：TCP 连上了，握手永远
	// 不会完成，于是拨号悬在 connectTimeoutMs（这里故意设成 60s）上。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)

	dir := t.TempDir()
	writeFile(t, dir+"/targets.yaml", fmt.Sprintf(`
targets:
  - id: blackhole-1
    broker:
      host: 127.0.0.1
      port: %d
      protocol: "5"
defaultTimeoutMs: 1000
connectTimeoutMs: 60000
`, addr.Port))

	api := &API{}
	api.Open(dir)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = api.Check([]string{"blackhole-1"})
	}()

	// 等到巡检确实在跑（cancel 已登记），再取消。
	deadline := time.Now().Add(5 * time.Second)
	for {
		api.mu.Lock()
		started := api.checkCancel != nil
		api.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("巡检没有在 5s 内开始")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancelledAt := time.Now()
	api.CancelCheck()

	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("CancelCheck 没能让巡检返回——用户唯一的出路还是杀掉应用")
	}
	// 握手超时本身就有十几秒；取消必须是「立刻」，而不是「刚好赶上超时」。
	if took := time.Since(cancelledAt); took > 3*time.Second {
		t.Errorf("取消之后巡检还跑了 %v——取消没有传到拨号上", took)
	}
}

func TestCancelCheckWithoutCheckIsNoop(t *testing.T) {
	api := &API{}
	api.CancelCheck()
}
