// Package assert defines assertion kinds and evaluates them against MQTT messages.
package assert

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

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

// Evaluate runs one assertion against a message in the given scope.
func Evaluate(a Assertion, m *message.Message, s vars.Scope) (Result, error) {
	if a.Kind == NoMessage {
		return evalNoMessage(a, m)
	}

	// All other kinds require a non-nil message.
	if m == nil {
		return Result{}, fmt.Errorf("no message received, cannot evaluate %s assertion on %s", a.Kind, a.Path)
	}

	// Resolve the actual value via vars.Lookup using the message.
	actual, lookupErr := lookupInMessage(a.Path, m)

	// Render the expected template.
	expected, err := vars.Render(a.Expected, s)
	if err != nil {
		return Result{}, fmt.Errorf("rendering expected value template: %w", err)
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
		return Result{}, fmt.Errorf("unknown assertion kind %q", a.Kind)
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
			Message:   "no message received, as expected",
		}, nil
	}
	return Result{
		Assertion: a,
		Passed:    false,
		Actual:    m.Topic,
		Message:   fmt.Sprintf("expected no message, but received one on topic %s", m.Topic),
	}, nil
}

func evalEquals(a Assertion, expected string, actual any, lookupErr error) (Result, error) {
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   fmt.Sprintf("%s not found in message", fieldName(a.Path)),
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
		r.Message = fmt.Sprintf("%s equals %s", fieldName(a.Path), expected)
	} else {
		r.Message = fmt.Sprintf("%s expected %s, actual %s", fieldName(a.Path), expected, actualStr)
	}
	return r, nil
}

func evalExists(a Assertion, actual any, lookupErr error) (Result, error) {
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Actual:    "(not found)",
			Message:   fmt.Sprintf("%s not found in message", fieldName(a.Path)),
		}, nil
	}
	return Result{
		Assertion: a,
		Passed:    true,
		Actual:    formatValue(actual),
		Message:   fmt.Sprintf("%s exists", fieldName(a.Path)),
	}, nil
}

func evalIsType(a Assertion, expected string, actual any, lookupErr error) (Result, error) {
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   fmt.Sprintf("%s not found in message", fieldName(a.Path)),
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
		r.Message = fmt.Sprintf("%s is %s", fieldName(a.Path), expected)
	} else {
		r.Message = fmt.Sprintf("%s expected type %s, actual type %s", fieldName(a.Path), expected, actualType)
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
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Message:   fmt.Sprintf("%s not found in message", fieldName(a.Path)),
		}, nil
	}

	af, ok := actual.(float64)
	if !ok {
		return Result{
			Assertion: a,
			Passed:    false,
			Actual:    formatValue(actual),
			Message:   fmt.Sprintf("%s is not a number, cannot check range", fieldName(a.Path)),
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
		r.Message = fmt.Sprintf("%s value %s is within %s", fieldName(a.Path), actualStr, rangeStr)
	} else {
		r.Message = fmt.Sprintf("%s value %s is outside %s", fieldName(a.Path), actualStr, rangeStr)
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
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   fmt.Sprintf("%s not found in message", fieldName(a.Path)),
		}, nil
	}

	actualStr := formatValue(actual)
	re, err := regexp.Compile(expected)
	if err != nil {
		return Result{}, fmt.Errorf("invalid regex %q: %w", expected, err)
	}

	passed := re.MatchString(actualStr)
	r := Result{
		Assertion: a,
		Passed:    passed,
		Expected:  expected,
		Actual:    actualStr,
	}
	if passed {
		r.Message = fmt.Sprintf("%s matches pattern %s", fieldName(a.Path), expected)
	} else {
		r.Message = fmt.Sprintf("%s value %q does not match pattern %s", fieldName(a.Path), actualStr, expected)
	}
	return r, nil
}

func evalLength(a Assertion, expected string, actual any, lookupErr error) (Result, error) {
	if lookupErr != nil {
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    "(not found)",
			Message:   fmt.Sprintf("%s not found in message", fieldName(a.Path)),
		}, nil
	}

	expectedLen, err := strconv.Atoi(expected)
	if err != nil {
		return Result{}, fmt.Errorf("expected length %q is not a number", expected)
	}

	var actualLen int
	switch c := actual.(type) {
	case []any:
		actualLen = len(c)
	case string:
		actualLen = len(c)
	case map[string]any:
		actualLen = len(c)
	default:
		return Result{
			Assertion: a,
			Passed:    false,
			Expected:  expected,
			Actual:    fmt.Sprintf("%T", actual),
			Message:   fmt.Sprintf("%s is %T, has no length", fieldName(a.Path), actual),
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
		r.Message = fmt.Sprintf("%s length is %d", fieldName(a.Path), actualLen)
	} else {
		r.Message = fmt.Sprintf("%s expected length %d, actual length %d", fieldName(a.Path), expectedLen, actualLen)
	}
	return r, nil
}
