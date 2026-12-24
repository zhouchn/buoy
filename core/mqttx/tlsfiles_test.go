package mqttx

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
)

// certPair writes a self-signed certificate and its key as name.crt and
// name.key in dir.
func certPair(t *testing.T, dir, name string) (cert, key string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return writeBlock(t, dir, name+".crt", "CERTIFICATE", der), writeBlock(t, dir, name+".key", "PRIVATE KEY", kd)
}

func writeBlock(t *testing.T, dir, name, typ string, der []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckTLSFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cert, key := certPair(t, dir, "a")
	_, otherKey := certPair(t, dir, "b")
	locked := writeBlock(t, dir, "locked.key", "ENCRYPTED PRIVATE KEY", []byte("x"))
	brokenKey := writeBlock(t, dir, "broken.key", "PRIVATE KEY", []byte("x"))
	brokenCert := writeBlock(t, dir, "broken.crt", "CERTIFICATE", []byte("x"))
	p12 := filepath.Join(dir, "a.p12")
	if err := os.WriteFile(p12, []byte{0x30, 0x82}, 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone")
	for _, tc := range []struct {
		name string
		in   config.TLSParams
		want TLSFileProblems
	}{
		{"都没选", config.TLSParams{}, TLSFileProblems{}},
		{"配对", config.TLSParams{CAFile: cert, CertFile: cert, KeyFile: key}, TLSFileProblems{}},
		{"~/", config.TLSParams{CertFile: "~/a.crt", KeyFile: "~/a.key"}, TLSFileProblems{}},
		{"拖反了", config.TLSParams{CertFile: key, KeyFile: cert}, TLSFileProblems{Cert: msgIsKey(), Key: msgIsCert()}},
		{"CA 选成私钥", config.TLSParams{CAFile: key}, TLSFileProblems{CA: msgIsKey()}},
		{"不配对", config.TLSParams{CertFile: cert, KeyFile: otherKey}, TLSFileProblems{Key: msgKeyMismatch()}},
		{"带密码", config.TLSParams{CertFile: cert, KeyFile: locked}, TLSFileProblems{Key: msgKeyLocked()}},
		{"内容坏了", config.TLSParams{CertFile: brokenCert, KeyFile: brokenKey}, TLSFileProblems{Cert: msgBroken(), Key: msgBroken()}},
		{"p12", config.TLSParams{CertFile: p12, KeyFile: key}, TLSFileProblems{Cert: msgNotPEM()}},
		{"不在", config.TLSParams{CAFile: gone}, TLSFileProblems{CA: msgFileGone()}},
		{"文件夹", config.TLSParams{CAFile: dir}, TLSFileProblems{CA: msgNotAFile()}},
		{"缺私钥", config.TLSParams{CertFile: cert}, TLSFileProblems{Key: msgKeyMissing()}},
		{"缺证书", config.TLSParams{KeyFile: key}, TLSFileProblems{Cert: msgCertMissing()}},
	} {
		if got := CheckTLSFiles(tc.in); got != tc.want {
			t.Errorf("%s: 得到 %+v，想要 %+v", tc.name, got, tc.want)
		}
		// 说没问题的，真连接时也要读得进去；反过来也一样。
		_, err := tlsConfig(config.ConnectParams{Host: "h", TLS: &tc.in})
		if (err == nil) != (tc.want == TLSFileProblems{}) {
			t.Errorf("%s: 检查说 %+v，连接时却是 %v", tc.name, tc.want, err)
		}
	}
}
