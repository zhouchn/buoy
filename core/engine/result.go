// Package engine executes a single test case against one target and produces
// structured, two-layer results: connection layer + business layer.
package engine

import (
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

// ConnResult captures the connection-layer outcome: can we reach the broker,
// complete TLS/auth, and subscribe to the required topics?
type ConnResult struct {
	TargetID   string
	Connected  bool
	Subscribed bool
	Elapsed    time.Duration
	Status     Status
	Error      string
}

// StepRun captures one publish-wait-assert cycle in the business layer.
type StepRun struct {
	Name               string
	Sent               *message.Message
	Received           *message.Message
	Assertions         []assert.Result
	Elapsed            time.Duration
	Status             Status
	Error              string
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
