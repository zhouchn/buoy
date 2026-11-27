package mqttx_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/mqttx/testbroker"
)

// broker 不让连（认证失败）两种协议都报成 Refusal、而且是 Permanent：会话
// 靠它决定不再重连。错误信息照旧是中文的原因。
func TestRefusedLoginIsPermanent(t *testing.T) {
	for _, proto := range []string{"5", "3.1.1"} {
		g := &testbroker.Gate{}
		g.Close()
		host, port, _ := testbroker.StartOn(t, testbroker.TCP, testbroker.Gated(g))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := mqttx.Dial(ctx, mqttx.Options{ConnectParams: config.ConnectParams{
			Transport: config.TransportMQTT, Host: host, Port: port, Protocol: proto,
			ClientID: mqttx.NewClientID("refused")}})
		cancel()
		var r *mqttx.Refusal
		if !errors.As(err, &r) || !r.Connack {
			t.Fatalf("%s: 想要 CONNACK 拒绝，得到 %v", proto, err)
		}
		if !mqttx.Permanent(err) {
			t.Errorf("%s: 认证失败（%#x）该是 Permanent", proto, r.Code)
		}
		// 先是中文原因；broker 自己附的 ReasonString（英文）跟在括号里。
		if msg := err.Error(); !strings.Contains(msg, "用户名或密码错误") && !strings.Contains(msg, "未授权") {
			t.Errorf("%s: 错误信息 %q 没有中文原因", proto, msg)
		}
	}
}

// 哪些拒绝是暂时的：服务不可用、繁忙、配额、速率、未指定，等一会儿可能就好，
// 照旧重连。断开里只有未授权、会话被接管、换服务器才算永久。
func TestRefusalPermanence(t *testing.T) {
	for _, tc := range []struct {
		code    byte
		connack bool
		want    bool
	}{
		{0x04, true, true}, {0x05, true, true}, {0x03, true, false},
		{0x86, true, true}, {0x87, true, true}, {0x8A, true, true}, {0x85, true, true},
		{0x88, true, false}, {0x89, true, false}, {0x97, true, false}, {0x9F, true, false}, {0x80, true, false},
		{0x8E, false, true}, {0x87, false, true}, {0x9C, false, true},
		{0x8B, false, false}, {0x8D, false, false}, {0x89, false, false}, {0x00, false, false},
	} {
		r := &mqttx.Refusal{Host: "h", Port: 1, Code: tc.code, Connack: tc.connack}
		if got := mqttx.Permanent(fmt.Errorf("wrapped: %w", r)); got != tc.want {
			t.Errorf("code %#x connack=%v: Permanent = %v，想要 %v", tc.code, tc.connack, got, tc.want)
		}
	}
	if mqttx.Permanent(errors.New("connection reset")) {
		t.Error("网络错误不该算 Permanent")
	}
}
