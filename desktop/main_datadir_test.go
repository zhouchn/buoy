package main

import (
	"os"
	"testing"

	"github.com/morn/buoy/core/creds"
)

// testMasterKey is the master key every test runs with.
var testMasterKey = creds.MasterKey{42}

// TestMain points the data directory at a throwaway one unless a test sets
// its own: a test that loads the library without saying where must never
// read — or, through the one-time move of the old directory, move — the
// data of whoever runs the tests.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "buoy-test-data-")
	if err != nil {
		panic(err)
	}
	os.Setenv("BUOY_DATA_DIR", dir)
	// 画矩阵不自动巡检：否则每个打开报告页的测试都在后台拨测试库里的假地址
	// （.local 在 macOS 上还要走 mDNS），拖慢整套测试、和改 Cfg 的测试抢数据。
	// 测巡检本身的测试显式调 startHealthCheck，测自动巡检的那条自己打开它。
	autoHealthCheckEnabled = false
	// 主密钥用固定的假钥匙：测试不碰登录钥匙串。
	loadMasterKey = func(string) (creds.MasterKey, bool, error) { return testMasterKey, true, nil }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
