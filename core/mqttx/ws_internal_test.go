package mqttx

import "testing"

// net/http 的 ProxyFromEnvironment 不代理回环地址，又只读一次环境变量，端到端
// 测不出 WS 走没走代理：直接看拨号器。
func TestWSDialerHasNoProxy(t *testing.T) {
	if wsDialer(nil).Proxy != nil {
		t.Error("WS 拨号器不该读代理环境变量")
	}
}
