package creds

import (
	"errors"
	"testing"

	"github.com/morn/buoy/core/config"
)

func TestClientPasswordsGet(t *testing.T) {
	p := ClientPasswords{Key: keyOf(1)}
	sealed, _ := p.Seal("secret")
	if got, err := p.Get(config.Client{ID: "dev-a", Password: sealed}); err != nil || got != "secret" {
		t.Errorf("Get = %q, %v", got, err)
	}
	if _, err := p.Get(config.Client{ID: "dev-a"}); !errors.Is(err, ErrMiss) {
		t.Errorf("没密码应 ErrMiss，得到 %v", err)
	}
}

func TestClientPasswordsEnvOverride(t *testing.T) {
	t.Setenv("BUOY_PASSWORD_FW21_TEST_DEVICE", "ci")
	other, _ := Seal(keyOf(9), "x")
	p := ClientPasswords{Key: keyOf(1)}
	if got, err := p.Get(config.Client{ID: "fw21-test-device", Password: other}); err != nil || got != "ci" {
		t.Errorf("环境变量应优先，得到 %q, %v", got, err)
	}
}

func TestClientPasswordsUndecryptable(t *testing.T) {
	other, _ := Seal(keyOf(9), "x")
	p := ClientPasswords{Key: keyOf(1)}
	if _, err := p.Get(config.Client{ID: "dev-a", Password: other}); !errors.Is(err, ErrUndecryptable) {
		t.Errorf("应 ErrUndecryptable，得到 %v", err)
	}
}

func TestPasswordEnvName(t *testing.T) {
	if got := PasswordEnvName("fw21-test-device"); got != "BUOY_PASSWORD_FW21_TEST_DEVICE" {
		t.Errorf("got %q", got)
	}
}
