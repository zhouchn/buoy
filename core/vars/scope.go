// Package vars resolves {{...}} template expressions against a Scope
// that combines test-case inputs, environment variables, and step results.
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
type Scope struct {
	Inputs map[string]string
	Env    map[string]string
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
