package mqttx

import (
	"errors"
	"fmt"

	"github.com/eclipse/paho.mqtt.golang/packets"
)

// Refusal is the broker saying no, with a reason code: a CONNACK refusing
// the connection (Connack), or — MQTT 5 — a DISCONNECT ending one. Reason
// is the ReasonString the broker added, "" for none.
//
// 单独成一个类型，是为了让会话分得清「网络断了」和「broker 不让连」：前者
// 等一会儿再连就好，后者参数不改、连多少次都一样（Permanent）。
type Refusal struct {
	Host    string
	Port    int
	Code    byte
	Connack bool
	Reason  string
}

func (r *Refusal) Error() string {
	reason := msgDisconnectReason(r.Code)
	if r.Connack {
		reason = msgConnackReason(r.Code)
	}
	if r.Reason != "" {
		reason += "（" + r.Reason + "）"
	}
	if r.Connack {
		return fmt.Sprintf("MQTT 握手 %s:%d 失败: %s", r.Host, r.Port, reason)
	}
	return msgServerDisconnect(r.Host, r.Port, reason)
}

// Permanent reports whether connecting again with the same params cannot
// help: 凭据、权限、客户端标识、协议版本、被禁、遗嘱设置不被接受、该换服务器；
// 以及会话被另一个连接接管——再连就是两个客户端互相踢。服务不可用、繁忙、
// 配额、速率限制、未指定的错误是暂时的，等一会儿可能就好。
func (r *Refusal) Permanent() bool {
	codes := permanentDisconnect
	if r.Connack {
		codes = permanentConnack
	}
	return codes[r.Code]
}

var (
	permanentConnack = map[byte]bool{
		// MQTT 3.1.1（0x03 服务不可用是暂时的）
		0x01: true, 0x02: true, 0x04: true, 0x05: true,
		// MQTT 5
		0x81: true, 0x82: true, 0x84: true, 0x85: true, 0x86: true, 0x87: true,
		0x8A: true, 0x8C: true, 0x90: true, 0x95: true, 0x99: true, 0x9A: true,
		0x9B: true, 0x9C: true, 0x9D: true,
	}
	permanentDisconnect = map[byte]bool{
		0x87: true,             // 未授权
		0x8E: true,             // 会话被另一个连接接管
		0x9C: true, 0x9D: true, // 改用其他服务器、服务器已迁移
	}
)

// Permanent reports whether err is a Refusal that trying again unchanged
// cannot get past.
func Permanent(err error) bool {
	var r *Refusal
	return errors.As(err, &r) && r.Permanent()
}

// refusalV311 is the Refusal paho's MQTT 3.1.1 client reports err as, nil
// when err is not a CONNACK refusing the connection.
func refusalV311(host string, port int, err error) *Refusal {
	for code := byte(0x01); code <= 0x05; code++ {
		if want := packets.ConnErrors[code]; want != nil && errors.Is(err, want) {
			return &Refusal{Host: host, Port: port, Code: code, Connack: true}
		}
	}
	return nil
}
