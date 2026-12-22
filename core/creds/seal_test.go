package creds

import (
	"errors"
	"strings"
	"testing"
)

func keyOf(b byte) MasterKey {
	var k MasterKey
	for i := range k {
		k[i] = b
	}
	return k
}

func TestSealOpenRoundTrip(t *testing.T) {
	k := keyOf(1)
	a, err := Seal(k, "p@ss")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Seal(k, "p@ss")
	if !strings.HasPrefix(a, "enc:v1:") {
		t.Errorf("前缀不对: %q", a)
	}
	if a == b {
		t.Errorf("两次加密结果相同，nonce 没随机")
	}
	if got, err := Open(k, a); err != nil || got != "p@ss" {
		t.Errorf("Open = %q, %v", got, err)
	}
}

func TestOpenWrongKey(t *testing.T) {
	s, _ := Seal(keyOf(1), "p@ss")
	if _, err := Open(keyOf(2), s); !errors.Is(err, ErrUndecryptable) {
		t.Errorf("换钥匙应 ErrUndecryptable，得到 %v", err)
	}
}

func TestOpenMalformed(t *testing.T) {
	for _, s := range []string{"plain", "enc:v1:!!", "enc:v2:AAAA", "enc:v1:AAAA"} {
		if _, err := Open(keyOf(1), s); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("%q 应 ErrUndecryptable，得到 %v", s, err)
		}
	}
}
