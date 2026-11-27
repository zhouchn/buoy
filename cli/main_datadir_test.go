package main

import (
	"os"
	"testing"
)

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
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
