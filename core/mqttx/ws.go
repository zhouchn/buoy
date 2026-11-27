package mqttx

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// dialWS opens a WebSocket to url (subprotocol mqtt) and wraps it as a
// net.Conn for paho.golang, which only takes a net.Conn. 3.1.1 不走这里：
// paho.mqtt.golang 原生支持 ws/wss。
//
// 照着 paho.golang v0.23 autopaho/net.go 里未导出的 websocketConnector 写。
func dialWS(ctx context.Context, url string, tlsCfg *tls.Config) (net.Conn, error) {
	ws, _, err := wsDialer(tlsCfg).DialContext(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	return &wsConn{Conn: ws}, nil
}

// wsDialer is the WebSocket dialer for tlsCfg, subprotocol mqtt.
func wsDialer(tlsCfg *tls.Config) *websocket.Dialer {
	d := *websocket.DefaultDialer
	d.TLSClientConfig = tlsCfg
	d.Subprotocols = []string{"mqtt"}
	d.Proxy = nil // 不读 HTTP(S)_PROXY：见 dialBroker
	return &d
}

// wsConn is a WebSocket as a byte stream: every Write is one binary frame,
// Read runs across frame boundaries.
type wsConn struct {
	*websocket.Conn
	r   io.Reader
	rmu sync.Mutex
	wmu sync.Mutex
}

func (c *wsConn) Read(p []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	for {
		if c.r == nil {
			var err error
			if _, c.r, err = c.NextReader(); err != nil {
				return 0, err
			}
		}
		n, err := c.r.Read(p)
		if err == io.EOF {
			c.r = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (c *wsConn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// SetDeadline sets both deadlines. 截止时间一到 WebSocket 连接就废了，这与
// net.Conn 的语义不完全一样；paho 只在拨号与关闭时用它。
func (c *wsConn) SetDeadline(t time.Time) error {
	if err := c.SetReadDeadline(t); err != nil {
		return err
	}
	return c.SetWriteDeadline(t)
}
