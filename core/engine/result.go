// Package engine executes a single test case against one target and produces
// structured, two-layer results: connection layer + business layer.
package engine

import (
	"errors"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/message"
)

// Status is the outcome status for a connection, step, or case.
type Status string

const (
	Pass    Status = "pass"
	Fail    Status = "fail"
	Timeout Status = "timeout"
	Error   Status = "error"
	Blocked Status = "blocked"
	Skipped Status = "skipped"
)

// DetailedError 是「一句结论 + 它的技术细节」。
//
// 同一个失败有两个受众：桌面端的 QA 只该看到结论，CLI 的开发者要看到全部。
// 把两者并在一个字符串里，就只能二选一——这正是 topic、payload、
// correlation-data 和 --unlock 出现在界面上的原因。
type DetailedError struct {
	Msg    string
	Detail string
}

func (e *DetailedError) Error() string {
	if e.Detail == "" {
		return e.Msg
	}
	return e.Msg + ": " + e.Detail
}

// splitDetail 取出 err 的结论与细节。不是 *DetailedError 的错误整条当作结论，
// 这样调用方不必分两条路径写。
func splitDetail(err error) (msg, detail string) {
	var de *DetailedError
	if errors.As(err, &de) {
		return de.Msg, de.Detail
	}
	return err.Error(), ""
}

// ConnResult captures the connection-layer outcome: can we reach the broker,
// complete TLS/auth, and subscribe to the required topics?
type ConnResult struct {
	EnvID string
	// Dialed 是「这一格真的发起过拨号尝试吗」。它和 Connected（拨号成没成功）
	// 是两件事：拨号失败是 Dialed==true, Connected==false，而受保护未解锁、
	// 协议预检失败、参数渲染失败、凭证解析失败都是 Dialed==false。
	//
	// 少了它，消费方就只能靠「有没有收到过 Connected 事件」来分辨这两者——
	// 那个事实只存在于实时事件流里，从磁盘重建的历史报告拿不到，于是每一格
	// 都会被当成「从未拨号」。泳道必须分得出：花了 300ms 连不上的环境按这段
	// 耗时画，根本没拨号的环境才铺满整条轴。
	//
	// 设置它的位置就是决定发不发 Connected 事件的那个位置：两者是同一个判断
	// 的两种表达，不允许分叉。
	Dialed     bool
	Connected  bool
	Subscribed bool
	Elapsed    time.Duration
	Status     Status
	// Error 是一句面向 QA 的结论，直接上屏。
	Error string
	// Detail 是同一件事的技术细节（原始错误、具体地址、协议名词）。
	// 界面只在「详细信息」折叠里展示它。
	Detail string
}

// StepRun captures one publish-wait-assert cycle in the business layer.
type StepRun struct {
	Name               string
	Sent               *message.Message
	Received           *message.Message
	Assertions         []assert.Result
	Elapsed            time.Duration
	Error              string // 面向 QA 的结论，直接上屏
	Detail             string // 技术细节，仅在「详细信息」折叠里展示
	Status             Status
	SkippedUndecodable int // 等待期间跳过的无法解码的消息数量
}

// CaseRun is the complete result of running one case against one target.
// Status derivation:
//   - Connection.Status == Error → CaseRun.Status = Error, Steps is empty
//   - Any step Timeout           → CaseRun.Status = Timeout
//   - Any step Fail              → CaseRun.Status = Fail
//   - Status == Blocked          → 这一格被有意跳过，没有发生网络 I/O：
//     环境受保护且未解锁，或这一格缺必填参数。原因在 Note 里，
//     Connection.Status 同样是 Blocked，Steps 为空。
//   - Otherwise                  → CaseRun.Status = Pass
type CaseRun struct {
	EnvID string
	// EnvName 是环境给人看的名字（config.Environment.DisplayName）。ID 是
	// 稳定的机器键，界面和报告上不出现；名字必须一路带到报告和归因结论里。
	EnvName string
	// EnvLabels 是这一格的区域/阶段等分类信息，供分组与归因。
	EnvLabels map[string]string
	CaseID    string
	// Client 是这一格用的客户端 ID（config.Client.ID，不是 MQTT 的 Client
	// ID）；空串是匿名。格子的键是 (EnvID, CaseID, Client)。
	Client string
	// ClientName 是客户端给人看的名字，和 EnvName 一样一路带到报告里。
	ClientName string
	// ClientRole 是客户端在这一轮的测试角色，空串是没设。归因按它分组；
	// 之后在配置里改角色，不影响这份结果的结论。
	ClientRole string
	Connection ConnResult
	Steps      []StepRun
	Status     Status
	Elapsed    time.Duration
	Note       string // 非错误的说明文字（受保护未解锁、缺必填参数的原因）
}

// EnvDisplay is the environment as people see it: its name, or its ID for
// a run that carried none (a report written before environments had names).
func (c CaseRun) EnvDisplay() string {
	if c.EnvName != "" {
		return c.EnvName
	}
	return c.EnvID
}
