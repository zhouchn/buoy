// Package assert defines assertion kinds and evaluates them against MQTT messages.
package assert

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/vars"
)

// Kind identifies the type of assertion.
type Kind string

const (
	Equals    Kind = "equals"
	Exists    Kind = "exists"
	IsType    Kind = "type"
	InRange   Kind = "range"
	Matches   Kind = "matches"
	Length    Kind = "length"
	NoMessage Kind = "no_message"
)

// Assertion is a single check to run against a message.
type Assertion struct {
	Path     string   // e.g. "body.ttl"; empty for NoMessage
	Kind     Kind
	Expected string   // template — rendered via vars.Render before comparison
	Min, Max *float64 // for InRange
}

// Result holds the outcome of evaluating an assertion.
type Result struct {
	Assertion        Assertion
	Passed           bool
	Expected, Actual string
	Message          string // human-readable, non-technical conclusion
}

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgNoMessagePass() string                    { return "未收到消息，符合预期" }
func msgNoMessageFail(topic string) string         { return fmt.Sprintf("预期无消息，但收到了 topic %s 的消息", topic) }
func msgNoMessage(path string) string              { return fmt.Sprintf("未收到消息，无法检查 %s", path) }
func msgNotFound(field string) string              { return fmt.Sprintf("%s 在消息中不存在", field) }
func msgEqualsPass(field, val string) string        { return fmt.Sprintf("%s 等于 %s", field, val) }
func msgEqualsFail(field, exp, act string) string   { return fmt.Sprintf("%s 期望 %s，实际 %s", field, exp, act) }
func msgExistsPass(field string) string             { return fmt.Sprintf("%s 存在", field) }
func msgTypePass(field, typ string) string          { return fmt.Sprintf("%s 类型为 %s", field, typ) }
func msgTypeFail(field, exp, act string) string     { return fmt.Sprintf("%s 期望类型 %s，实际类型 %s", field, exp, act) }
func msgNotNumber(field string) string              { return fmt.Sprintf("%s 不是数字，无法检查范围", field) }
func msgRangePass(field, val, rng string) string    { return fmt.Sprintf("%s 值 %s 在范围 %s 内", field, val, rng) }
func msgRangeFail(field, val, rng string) string    { return fmt.Sprintf("%s 值 %s 不在范围 %s 内", field, val, rng) }
func msgMatchPass(field, pat string) string         { return fmt.Sprintf("%s 匹配模式 %s", field, pat) }
func msgMatchFail(field, val, pat string) string    { return fmt.Sprintf("%s 值 %q 不匹配模式 %s", field, val, pat) }
func msgLenPass(field string, n int) string         { return fmt.Sprintf("%s 长度为 %d", field, n) }
func msgLenFail(field string, exp, act int) string  { return fmt.Sprintf("%s 期望长度 %d，实际长度 %d", field, exp, act) }
func msgNoLength(field string, typ any) string      { return fmt.Sprintf("%s 是 %T，没有长度", field, typ) }

// Evaluate runs one assertion against a message in the given scope.
func Evaluate(a Assertion, m *message.Message, s vars.Scope) (Result, error) {
	if a.Kind == NoMessage {
		return evalNoMessage(a, m)
	}

	// All other kinds require a non-nil message.
	if m == nil {
		return Result{}, fmt.Errorf("%s", msgNoMessage(a.Path))
	}

	// Resolve the actual value via lookup against the message.
	actual, lookupErr := lookupInMessage(a.Path, m)

	// Render the expected template.
	expected, err := vars.Render(a.Expected, s)
	if err != nil {
		return Result{}, fmt.Errorf("渲染期望值模板失败: %w", err)
	}

	switch a.Kind {
	case Equals:
		return evalEquals(a, expected, actual, lookupErr)
	case Exists:
		return evalExists(a, actual, lookupErr)
	case IsType:
		return evalIsType(a, expected, actual, lookupErr)
	case InRange:
		return evalInRange(a, actual, lookupErr)
	case Matches:
		return evalMatches(a, expected, actual, lookupErr)
	case Length:
		return evalLength(a, expected, actual, lookupErr)
	default:
		return Result{}, fmt.Errorf("未知的断言类型 %q", a.Kind)
	}
}

// fieldName extracts the last segment of a dot path for human-readable messages.
func fieldName(path string) string {
	parts := strings.Split(path, ".")
	return parts[len(parts)-1]
}

// formatValue renders a value for display in human-readable messages.
// For float64 values that are whole numbers, it omits the decimal point.
func formatValue(v any) string {
	if f, ok := v.(float64); ok {
		if f == float64(int64(f)) {
			return strconv.FormatInt(int64(f), 10)
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprintf("%v", v)
}

// lookupInMessage resolves a dot-path against a message's body/topic/properties.
func lookupInMessage(path string, m *message.Message) (any, error) {
	parts := strings.SplitN(path, ".", 2)
	switch parts[0] {
	case "body":
		if len(parts) == 1 {
			return m.Body, nil
		}
		return traverseAny(parts[1], m.Body)
	case "topic":
		return m.Topic, nil
	case "properties":
		if len(parts) < 2 {
			return nil, fmt.Errorf("properties requires a key name")
		}
		if m.Properties == nil {
			return nil, fmt.Errorf("message has no properties")
		}
		v, ok := m.Properties[parts[1]]
		if !ok {
			return nil, fmt.Errorf("property %q not found", parts[1])
		}
		return v, nil
	default:
		return nil, fmt.Errorf("unknown field %q (expected body, topic, or properties)", parts[0])
	}
}

// traverseAny walks into nested map[string]any / []any.
func traverseAny(path string, current any) (any, error) {
	parts := strings.Split(path, ".")
	for _, seg := range parts {
		if current == nil {
			return nil, fmt.Errorf("field %q not found", seg)
		}
		switch c := current.(type) {
		case map[string]any:
			v, ok := c[seg]
			if !ok {
				return nil, fmt.Errorf("field %q not found", seg)
			}
			current = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return nil, fmt.Errorf("array index %q is not a number", seg)
			}
			if idx < 0 || idx >= len(c) {
				return nil, fmt.Errorf("array index %d out of range (length %d)", idx, len(c))
			}
			current = c[idx]
		default:
			return nil, fmt.Errorf("cannot descend into %T at %q", current, seg)
		}
	}
	return current, nil
}

func evalNoMessage(a Assertion, m *message.Message) (Result, error) {
	if m == nil {
		return Result{
			Assertion: a,
			Passed:    true,
			Message:   msgNoMessagePass(),
		}, nil
	}
	return Result{
		Assertion: a,
		Passed:    false,
		Actual:    m.Topic,
		Message:   msgNoMessageFail(m.Topic),
	}, nil
}

func evalEquals(a Assertion, expected string, actual any, lookupErr error) (Result, error) {
	field := fieldName(a.Path)
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   msgNotFound(field),
		}, nil
	}

	actualStr := formatValue(actual)
	passed := false

	// Numeric comparison: if actual is float64, try parsing expected as a number.
	if af, ok := actual.(float64); ok {
		if ef, err := strconv.ParseFloat(expected, 64); err == nil {
			passed = af == ef
		}
	}

	// Fall back to string comparison.
	if !passed {
		passed = actualStr == expected
	}

	r := Result{
		Assertion: a,
		Passed:    passed,
		Expected:  expected,
		Actual:    actualStr,
	}
	if passed {
		r.Message = msgEqualsPass(field, expected)
	} else {
		r.Message = msgEqualsFail(field, expected, actualStr)
	}
	return r, nil
}

func evalExists(a Assertion, actual any, lookupErr error) (Result, error) {
	field := fieldName(a.Path)
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Actual:    "(not found)",
			Message:   msgNotFound(field),
		}, nil
	}
	return Result{
		Assertion: a,
		Passed:    true,
		Actual:    formatValue(actual),
		Message:   msgExistsPass(field),
	}, nil
}

func evalIsType(a Assertion, expected string, actual any, lookupErr error) (Result, error) {
	field := fieldName(a.Path)
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   msgNotFound(field),
		}, nil
	}

	actualType := goTypeToName(actual)
	passed := actualType == expected

	r := Result{
		Assertion: a,
		Passed:    passed,
		Expected:  expected,
		Actual:    actualType,
	}
	if passed {
		r.Message = msgTypePass(field, expected)
	} else {
		r.Message = msgTypeFail(field, expected, actualType)
	}
	return r, nil
}

func goTypeToName(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	case nil:
		return "null"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func evalInRange(a Assertion, actual any, lookupErr error) (Result, error) {
	field := fieldName(a.Path)
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Message:   msgNotFound(field),
		}, nil
	}

	af, ok := actual.(float64)
	if !ok {
		return Result{
			Assertion: a,
			Passed:    false,
			Actual:    formatValue(actual),
			Message:   msgNotNumber(field),
		}, nil
	}

	rangeStr := formatRange(a.Min, a.Max)
	actualStr := formatValue(actual)

	passed := true
	if a.Min != nil && af < *a.Min {
		passed = false
	}
	if a.Max != nil && af > *a.Max {
		passed = false
	}

	r := Result{
		Assertion: a,
		Passed:    passed,
		Expected:  rangeStr,
		Actual:    actualStr,
	}
	if passed {
		r.Message = msgRangePass(field, actualStr, rangeStr)
	} else {
		r.Message = msgRangeFail(field, actualStr, rangeStr)
	}
	return r, nil
}

func formatRange(min, max *float64) string {
	lo := "-inf"
	hi := "+inf"
	if min != nil {
		lo = formatValue(*min)
	}
	if max != nil {
		hi = formatValue(*max)
	}
	return fmt.Sprintf("[%s, %s]", lo, hi)
}

func evalMatches(a Assertion, expected string, actual any, lookupErr error) (Result, error) {
	field := fieldName(a.Path)
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   msgNotFound(field),
		}, nil
	}

	actualStr := formatValue(actual)
	re, err := regexp.Compile(expected)
	if err != nil {
		return Result{}, fmt.Errorf("正则表达式 %q 无效: %w", expected, err)
	}

	passed := re.MatchString(actualStr)
	r := Result{
		Assertion: a,
		Passed:    passed,
		Expected:  expected,
		Actual:    actualStr,
	}
	if passed {
		r.Message = msgMatchPass(field, expected)
	} else {
		r.Message = msgMatchFail(field, actualStr, expected)
	}
	return r, nil
}

func evalLength(a Assertion, expected string, actual any, lookupErr error) (Result, error) {
	field := fieldName(a.Path)
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   msgNotFound(field),
		}, nil
	}

	expectedLen, err := strconv.Atoi(expected)
	if err != nil {
		return Result{}, fmt.Errorf("期望长度 %q 不是数字", expected)
	}

	var actualLen int
	switch c := actual.(type) {
	case []any:
		actualLen = len(c)
	case string:
		actualLen = utf8.RuneCountInString(c)
	case map[string]any:
		actualLen = len(c)
	default:
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    fmt.Sprintf("%T", actual),
			Message:   msgNoLength(field, actual),
		}, nil
	}

	actualStr := strconv.Itoa(actualLen)
	passed := actualLen == expectedLen

	r := Result{
		Assertion: a,
		Passed:    passed,
		Expected:  expected,
		Actual:    actualStr,
	}
	if passed {
		r.Message = msgLenPass(field, actualLen)
	} else {
		r.Message = msgLenFail(field, expectedLen, actualLen)
	}
	return r, nil
}
