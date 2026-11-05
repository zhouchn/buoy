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
	TargetID   string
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
//   - Status == Blocked          → target was protected and not unlocked
//   - Otherwise                  → CaseRun.Status = Pass
type CaseRun struct {
	TargetID string
	// TargetLabels 是这一格的区域/环境等分类信息。ID 是稳定的机器键，
	// labels 才是人看得懂的那一面，必须一路带到报告和归因结论里。
	TargetLabels map[string]string
	CaseID       string
	Connection   ConnResult
	Steps        []StepRun
	Status       Status
	Elapsed      time.Duration
	Note         string // 非错误的说明文字（如受保护目标被跳过的原因）
}
