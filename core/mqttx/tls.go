package mqttx

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/morn/buoy/core/config"
)

func msgTLSFile(field, path string, err error) string {
	return fmt.Sprintf("读取 %s %s 失败: %v", field, path, err)
}
func msgTLSNoCert(field, path string) string {
	return fmt.Sprintf("%s %s 里没有可用的证书", field, path)
}

// tlsConfig is the TLS setup for p, shared by both protocols. A CA file is
// added to the system roots, not put in their place: a broker with a public
// certificate keeps working when someone also names a private CA.
func tlsConfig(p config.ConnectParams) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: p.Host}
	t := p.TLS
	if t == nil {
		return cfg, nil
	}
	cfg.InsecureSkipVerify = t.Insecure
	if t.CAFile != "" {
		path := expandHome(t.CAFile)
		pem, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s", msgTLSFile("caFile", t.CAFile, err))
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s", msgTLSNoCert("caFile", t.CAFile))
		}
		cfg.RootCAs = pool
	}
	if t.CertFile != "" || t.KeyFile != "" {
		cert, err := tls.LoadX509KeyPair(expandHome(t.CertFile), expandHome(t.KeyFile))
		if err != nil {
			return nil, fmt.Errorf("%s", msgTLSFile("certFile / keyFile", t.CertFile+" / "+t.KeyFile, err))
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

// expandHome turns a leading ~/ into the home directory.
func expandHome(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}
