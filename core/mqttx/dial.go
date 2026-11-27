package mqttx

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"

	"github.com/morn/buoy/core/config"
)

// dialBroker opens the byte stream to p's broker — TCP, TLS, or a
// WebSocket — for both protocol versions. 两个版本走同一个拨号：paho 3.1.1
// 自己拨号时 tcp / ssl 读 all_proxy、ws 读 HTTP(S)_PROXY，v5 一个都不读，
// 同一个环境换个协议版本就走了另一条网络路径。MQTT 客户端不读代理环境变量。
func dialBroker(ctx context.Context, p config.ConnectParams) (net.Conn, error) {
	addr := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	var tlsCfg *tls.Config
	if p.Secure() {
		var err error
		if tlsCfg, err = tlsConfig(p); err != nil {
			return nil, err
		}
	}
	var conn net.Conn
	var err error
	switch {
	case p.IsWS():
		scheme := "ws"
		if p.Secure() {
			scheme = "wss"
		}
		conn, err = dialWS(ctx, scheme+"://"+addr+p.WSPath(), tlsCfg)
	case p.Secure():
		conn, err = (&tls.Dialer{Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	default:
		var d net.Dialer
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", msgDialFailed(p.Host, p.Port), err)
	}
	return conn, nil
}
