package creds

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

// sealPrefix marks a sealed password; v1 is AES-256-GCM, nonce first.
const sealPrefix = "enc:v1:"

// ErrUndecryptable is a sealed password that cannot be opened: a different
// master key (another machine, a cleared keychain) or a damaged value. The
// UI shows it as 需重新输入, never as a fatal error.
var ErrUndecryptable = errors.New("密码解不开，需重新输入")

func gcm(k MasterKey) cipher.AEAD {
	block, err := aes.NewCipher(k[:])
	if err != nil {
		panic(err) // 32 字节的钥匙不会出错
	}
	a, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return a
}

// Seal encrypts plain with k: enc:v1:<base64(nonce‖ciphertext)>.
func Seal(k MasterKey, plain string) (string, error) {
	a := gcm(k)
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := a.Seal(nonce, nonce, []byte(plain), nil)
	return sealPrefix + base64.StdEncoding.EncodeToString(out), nil
}

// Open decrypts what Seal gave. Anything else is ErrUndecryptable.
func Open(k MasterKey, sealed string) (string, error) {
	rest, ok := strings.CutPrefix(sealed, sealPrefix)
	if !ok {
		return "", ErrUndecryptable
	}
	raw, err := base64.StdEncoding.DecodeString(rest)
	a := gcm(k)
	if err != nil || len(raw) < a.NonceSize() {
		return "", ErrUndecryptable
	}
	plain, err := a.Open(nil, raw[:a.NonceSize()], raw[a.NonceSize():], nil)
	if err != nil {
		return "", ErrUndecryptable
	}
	return string(plain), nil
}
