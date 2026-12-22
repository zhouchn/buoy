package engine

import (
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
)

// checkOptions is o adjusted for a health check (buoy check), which only
// asks whether the broker can be reached:
//
//   - 随机 clientId：用环境写死的 clientId 会把正在用它的连接踢下线。
//   - clean 会话、会话过期 0：巡检不在 broker 上留持久会话。
//   - 不带遗嘱：巡检正常断开，遗嘱本来就不会发出。
//
// 传输、地址、证书、协议与 v5 连接属性照用——它们决定能不能连上。
func checkOptions(o mqttx.Options, clientIDPrefix string) mqttx.Options {
	o.ClientID = mqttx.NewClientID(clientIDPrefix)
	clean := true
	s := config.SessionParams{}
	if o.Session != nil {
		s = *o.Session
	}
	s.Clean, s.ExpirySec = &clean, 0
	o.Session = &s
	o.Will = nil
	return o
}
