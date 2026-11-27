// Package vars resolves {{...}} template expressions against a Scope
// that combines parameters, process environment variables, and step results.
package vars

import (
	"github.com/morn/buoy/core/message"
)

// StepData holds the request/response pair for one completed step.
type StepData struct {
	Request  *message.Message
	Response *message.Message
}

// Scope is the variable resolution context for template rendering.
//
// 只有三个根（spec §7.11）：params 是参数（用例默认值、环境共用参数、参数集
// 的值合并之后的结果）；sysenv 是进程环境变量，必须显式写，不会替缺失的参数
// 兜底；steps 是运行期产生的值。
type Scope struct {
	Params map[string]string
	SysEnv map[string]string
	Steps  []StepData // Steps[0] maps to steps.1 in templates (1-based)
}

// PathError is returned when a template path references data that does not exist.
type PathError struct {
	Path   string
	Reason string
}

func (e *PathError) Error() string {
	return msgPathError(e.Path, e.Reason)
}
