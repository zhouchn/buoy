package testbroker

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func caPool(t *testing.T, c *Certs) *x509.CertPool {
	t.Helper()
	pem, err := os.ReadFile(c.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("CA 文件读不出证书")
	}
	return pool
}

// TestStartOnEachListener 只看握手层：四种监听都能连上。MQTT 层的收发由
// mqttx 的测试覆盖。
func TestStartOnEachListener(t *testing.T) {
	for _, l := range []Listener{TCP, TLS, WS, WSS} {
		host, port, certs := StartOn(t, l)
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		if (l == TLS || l == WSS) != (certs != nil) {
			t.Fatalf("监听 %v 的 certs = %v", l, certs)
		}
		switch l {
		case TCP:
			c, err := net.DialTimeout("tcp", addr, 2*time.Second)
			if err != nil {
				t.Fatalf("TCP: %v", err)
			}
			c.Close()
		case TLS:
			c, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: caPool(t, certs)})
			if err != nil {
				t.Fatalf("TLS: %v", err)
			}
			c.Close()
		case WS, WSS:
			d := websocket.Dialer{Subprotocols: []string{"mqtt"}, HandshakeTimeout: 2 * time.Second}
			scheme := "ws"
			if l == WSS {
				scheme = "wss"
				d.TLSClientConfig = &tls.Config{RootCAs: caPool(t, certs)}
			}
			c, _, err := d.Dial(scheme+"://"+addr+"/mqtt", nil)
			if err != nil {
				t.Fatalf("%s: %v", scheme, err)
			}
			if c.Subprotocol() != "mqtt" {
				t.Errorf("%s 子协议 %q", scheme, c.Subprotocol())
			}
			// 握完 MQTT 再断：只升级不发 CONNECT 的连接，mochi 的 handler 会和
			// 清理时的 Close 在 -race 下撞上（mochi 内部不加锁）；走完握手，
			// 客户端进出 Clients 都持锁，Cleanup 等它走完再关就有了先后。
			connect := []byte("\x10\x0d\x00\x04MQTT\x04\x02\x00\x3c\x00\x01x")
			if err := c.WriteMessage(websocket.BinaryMessage, connect); err != nil {
				t.Fatalf("%s CONNECT: %v", scheme, err)
			}
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			if _, ack, err := c.ReadMessage(); err != nil || len(ack) < 4 || ack[0] != 0x20 || ack[3] != 0 {
				t.Fatalf("%s CONNACK: % x %v", scheme, ack, err)
			}
			_ = c.WriteMessage(websocket.BinaryMessage, []byte{0xe0, 0x00}) // DISCONNECT
			c.Close()
		}
	}
}

func TestRequireClientCert(t *testing.T) {
	host, port, certs := StartOn(t, TLS, RequireClientCert())
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	pool := caPool(t, certs)
	// TLS 1.3 下服务端拒绝客户端证书发生在握手之后的第一次读。
	try := func(cfg *tls.Config) error {
		c, err := tls.Dial("tcp", addr, cfg)
		if err != nil {
			return err
		}
		defer c.Close()
		c.SetReadDeadline(time.Now().Add(time.Second))
		_, err = c.Read(make([]byte, 1))
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			return nil // 连接还开着：证书被接受了
		}
		return err
	}
	if err := try(&tls.Config{RootCAs: pool}); err == nil {
		t.Error("不给客户端证书应当被拒")
	}
	cert, err := tls.LoadX509KeyPair(certs.ClientCertFile, certs.ClientKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := try(&tls.Config{RootCAs: pool, Certificates: []tls.Certificate{cert}}); err != nil {
		t.Errorf("给了客户端证书仍被拒: %v", err)
	}
}
