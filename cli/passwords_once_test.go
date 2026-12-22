package main

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

// 每个环境一个协程同时要密码：主密钥只读一次（review I4，-race 下也要干净）。
func TestPasswordsLoadKeyOnce(t *testing.T) {
	key := creds.MasterKey{7}
	sealed, err := creds.Seal(key, "pw")
	if err != nil {
		t.Fatal(err)
	}
	var loads atomic.Int32
	prev := loadMasterKey
	loadMasterKey = func(string) (creds.MasterKey, bool, error) {
		loads.Add(1)
		return key, false, nil
	}
	t.Cleanup(func() { loadMasterKey = prev })
	p := &passwords{dir: t.TempDir()}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := p.Get(config.Client{ID: "c", Username: "u", Password: sealed}); err != nil || got != "pw" {
				t.Errorf("Get = %q %v", got, err)
			}
		}()
	}
	wg.Wait()
	if n := loads.Load(); n != 1 {
		t.Errorf("主密钥读了 %d 次", n)
	}
}
