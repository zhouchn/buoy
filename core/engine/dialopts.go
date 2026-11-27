package engine

import (
	"time"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
)

// dialOptions is how a cell dials: the environment's connect params as they
// are, with the fields that may read parameters replaced by their rendered
// values. 这是引擎里唯一一处把连接参数交给 mqttx 的地方——跑用例和巡检都经它，
// 不再各拼一份字段。
func dialOptions(p config.ConnectParams, id rendered, password string, timeout time.Duration) mqttx.Options {
	p.ClientID, p.Username, p.CredentialRef = id.clientID, id.username, ""
	if p.Will != nil {
		w := *p.Will
		w.Topic, w.Payload = id.willTopic, id.willPayload
		p.Will = &w
	}
	return mqttx.Options{ConnectParams: p, Password: password, ConnectTimeout: timeout}
}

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
