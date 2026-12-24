package mqttx

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/morn/buoy/core/config"
)

func msgFileGone() string    { return "找不到这个文件，可能移走或改名了" }
func msgNotAFile() string    { return "这不是一个文件" }
func msgNotPEM() string      { return "不是 PEM 格式，读不了（.p12、.pfx 要先转换）" }
func msgIsKey() string       { return "这是私钥，不是证书" }
func msgIsCert() string      { return "这是证书，不是私钥" }
func msgKeyLocked() string   { return "这个私钥带密码，目前不支持" }
func msgKeyMismatch() string { return "这个私钥和上面的证书不是一对" }
func msgBroken() string      { return "文件内容不完整或已损坏" }
func msgKeyMissing() string  { return "还要选和证书配对的私钥" }
func msgCertMissing() string { return "还要选和私钥配对的证书" }
func msgUnreadable(err error) string {
	return "读不了这个文件：" + err.Error()
}

// TLSFileProblems is what is wrong with each file of a config.TLSParams, in
// words for the person who picked it; "" for nothing.
type TLSFileProblems struct{ CA, Cert, Key string }

// maxPEM is more than any certificate file holds: 误选一个大文件时不整个读进来。
const maxPEM = 1 << 20

// CheckTLSFiles reads t's files the way connecting will and says what would
// fail then. A client certificate and its key go together: one without the
// other is a problem of the one missing.
func CheckTLSFiles(t config.TLSParams) TLSFileProblems {
	var out TLSFileProblems
	if t.CAFile != "" {
		_, out.CA = readCert(t.CAFile)
	}
	if t.CertFile == "" && t.KeyFile == "" {
		return out
	}
	var cert, key []byte
	if t.CertFile == "" {
		out.Cert = msgCertMissing()
	} else {
		cert, out.Cert = readCert(t.CertFile)
	}
	if t.KeyFile == "" {
		out.Key = msgKeyMissing()
	} else {
		key, out.Key = readKey(t.KeyFile)
	}
	if out.Cert == "" && out.Key == "" {
		if _, err := tls.X509KeyPair(cert, key); err != nil {
			out.Key = msgKeyMismatch()
		}
	}
	return out
}

// readPEM is the PEM file at path and its blocks, or why it is not one.
func readPEM(path string) (data []byte, blocks []*pem.Block, problem string) {
	path = ExpandHome(path)
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil, msgFileGone()
	case err != nil:
		return nil, nil, msgUnreadable(err)
	case !fi.Mode().IsRegular():
		return nil, nil, msgNotAFile()
	case fi.Size() > maxPEM:
		return nil, nil, msgNotPEM()
	}
	if data, err = os.ReadFile(path); err != nil {
		return nil, nil, msgUnreadable(err)
	}
	for rest := data; ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		blocks = append(blocks, b)
	}
	if len(blocks) == 0 {
		return nil, nil, msgNotPEM()
	}
	return data, blocks, ""
}

func isKeyBlock(b *pem.Block) bool { return strings.HasSuffix(b.Type, "PRIVATE KEY") }

func readCert(path string) ([]byte, string) {
	data, blocks, problem := readPEM(path)
	if problem != "" {
		return nil, problem
	}
	key := false
	for _, b := range blocks {
		if b.Type == "CERTIFICATE" {
			if _, err := x509.ParseCertificate(b.Bytes); err != nil {
				return nil, msgBroken()
			}
			return data, ""
		}
		key = key || isKeyBlock(b)
	}
	if key {
		return nil, msgIsKey()
	}
	return nil, msgBroken()
}

func readKey(path string) ([]byte, string) {
	data, blocks, problem := readPEM(path)
	if problem != "" {
		return nil, problem
	}
	cert := false
	for _, b := range blocks {
		if isKeyBlock(b) {
			switch {
			case b.Type == "ENCRYPTED PRIVATE KEY" || b.Headers["DEK-Info"] != "":
				return nil, msgKeyLocked()
			case !parsesAsKey(b.Bytes):
				return nil, msgBroken()
			}
			return data, ""
		}
		cert = cert || b.Type == "CERTIFICATE"
	}
	if cert {
		return nil, msgIsCert()
	}
	return nil, msgBroken()
}

// parsesAsKey tries the encodings crypto/tls takes.
func parsesAsKey(der []byte) bool {
	if _, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return true
	}
	if _, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return true
	}
	_, err := x509.ParseECPrivateKey(der)
	return err == nil
}
