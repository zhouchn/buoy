package mqttx_test

import (
	"testing"

	"github.com/morn/buoy/core/config"
)

// MQTT 客户端不读代理环境变量：v5 的 TCP/TLS 本来就不读，3.1.1 的 paho 却在
// mqtts 上读 all_proxy、在 ws 上读 HTTP(S)_PROXY——同一个环境换个协议版本就
// 走了另一条网络路径。指向一个没人听的代理，照样要连得上。
func TestDialIgnoresProxyEnv(t *testing.T) {
	for _, k := range []string{"all_proxy", "ALL_PROXY"} {
		t.Setenv(k, "socks5://127.0.0.1:1")
	}
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(k, "http://127.0.0.1:1")
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	for _, proto := range []string{"3.1.1", "5"} {
		for _, tr := range []string{config.TransportMQTT, config.TransportMQTTS, config.TransportWS, config.TransportWSS} {
			roundTrip(t, proto, tr)
		}
	}
}
