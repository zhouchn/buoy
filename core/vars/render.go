package vars

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/morn/buoy/core/message"
)

var templateRe = regexp.MustCompile(`\{\{(.+?)\}\}`)

// builtinRe matches function-call syntax: name(args)
var builtinRe = regexp.MustCompile(`^(\w+)\((.*)\)$`)

// Lookup resolves a dot-separated path against the Scope.
// Paths start with "inputs.", "env.", or "steps." followed by field segments.
// For steps, the index is 1-based: "steps.1" refers to Steps[0].
// Array elements use numeric segments: "body.items.0.id".
func Lookup(path string, s Scope) (any, error) {
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return nil, &PathError{Path: path, Reason: "path must have at least two segments (e.g. inputs.name)"}
	}

	switch parts[0] {
	case "inputs":
		return lookupMap(path, parts[1:], toAnyMap(s.Inputs))
	case "env":
		return lookupMap(path, parts[1:], toAnyMap(s.Env))
	case "steps":
		return lookupStep(path, parts[1:], s)
	default:
		return nil, &PathError{Path: path, Reason: fmt.Sprintf("unknown root %q (expected inputs, env, or steps)", parts[0])}
	}
}

func lookupStep(fullPath string, parts []string, s Scope) (any, error) {
	if len(parts) < 1 {
		return nil, &PathError{Path: fullPath, Reason: "step index required after 'steps'"}
	}

	idx, err := strconv.Atoi(parts[0])
	if err != nil {
		return nil, &PathError{Path: fullPath, Reason: fmt.Sprintf("step index %q is not a number", parts[0])}
	}

	// 1-based: steps.1 → Steps[0]
	zeroIdx := idx - 1
	if zeroIdx < 0 || zeroIdx >= len(s.Steps) {
		return nil, &PathError{
			Path:   fullPath,
			Reason: fmt.Sprintf("step %d does not exist (have %d step(s))", idx, len(s.Steps)),
		}
	}

	step := s.Steps[zeroIdx]
	if len(parts) < 2 {
		return nil, &PathError{Path: fullPath, Reason: "need request or response after step index"}
	}

	var msg *message.Message
	switch parts[1] {
	case "request":
		msg = step.Request
	case "response":
		msg = step.Response
	default:
		return nil, &PathError{
			Path:   fullPath,
			Reason: fmt.Sprintf("unknown step field %q (expected request or response)", parts[1]),
		}
	}

	if msg == nil {
		return nil, &PathError{
			Path:   fullPath,
			Reason: fmt.Sprintf("step %d has no %s", idx, parts[1]),
		}
	}

	remaining := parts[2:]
	if len(remaining) == 0 {
		return nil, &PathError{Path: fullPath, Reason: "need a field after request/response (e.g. body, topic)"}
	}

	// Resolve the message field
	return lookupMessage(fullPath, remaining, msg)
}

func lookupMessage(fullPath string, parts []string, msg *message.Message) (any, error) {
	switch parts[0] {
	case "topic":
		if len(parts) > 1 {
			return nil, &PathError{Path: fullPath, Reason: "topic is a scalar, cannot descend further"}
		}
		return msg.Topic, nil
	case "body":
		if len(parts) == 1 {
			return msg.Body, nil
		}
		return traverseAny(fullPath, parts[1:], msg.Body)
	case "properties":
		if msg.Properties == nil {
			return nil, &PathError{Path: fullPath, Reason: "message has no properties"}
		}
		return lookupMap(fullPath, parts[1:], toAnyMap(msg.Properties))
	default:
		return nil, &PathError{
			Path:   fullPath,
			Reason: fmt.Sprintf("unknown message field %q (expected topic, body, or properties)", parts[0]),
		}
	}
}

// traverseAny walks into map[string]any or []any containers.
func traverseAny(fullPath string, parts []string, current any) (any, error) {
	for i, seg := range parts {
		if current == nil {
			consumed := strings.Join(parts[:i], ".")
			return nil, &PathError{
				Path:   fullPath,
				Reason: fmt.Sprintf("value at %q is nil, cannot look up %q", consumed, seg),
			}
		}
		switch c := current.(type) {
		case map[string]any:
			v, ok := c[seg]
			if !ok {
				return nil, &PathError{
					Path:   fullPath,
					Reason: fmt.Sprintf("field %q not found in object", seg),
				}
			}
			current = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return nil, &PathError{
					Path:   fullPath,
					Reason: fmt.Sprintf("array index %q is not a number", seg),
				}
			}
			if idx < 0 || idx >= len(c) {
				return nil, &PathError{
					Path:   fullPath,
					Reason: fmt.Sprintf("array index %d out of range (length %d)", idx, len(c)),
				}
			}
			current = c[idx]
		default:
			return nil, &PathError{
				Path:   fullPath,
				Reason: fmt.Sprintf("cannot descend into %T at segment %q", current, seg),
			}
		}
	}
	return current, nil
}

func lookupMap(fullPath string, parts []string, m map[string]any) (any, error) {
	if len(parts) == 0 {
		return nil, &PathError{Path: fullPath, Reason: "key name required"}
	}
	key := parts[0]
	v, ok := m[key]
	if !ok {
		return nil, &PathError{
			Path:   fullPath,
			Reason: fmt.Sprintf("key %q not found", key),
		}
	}
	if len(parts) == 1 {
		return v, nil
	}
	return traverseAny(fullPath, parts[1:], v)
}

func toAnyMap(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Render replaces all {{...}} expressions in tmpl with their resolved values.
// Expressions can be variable paths (inputs.sn, steps.1.response.body.x)
// or built-in functions (uuid(), now(), nowms(), randint(a,b)).
// Returns an error if any expression cannot be resolved.
func Render(tmpl string, s Scope) (string, error) {
	if !strings.Contains(tmpl, "{{") {
		return tmpl, nil
	}

	var renderErr error
	result := templateRe.ReplaceAllStringFunc(tmpl, func(match string) string {
		if renderErr != nil {
			return ""
		}
		// Strip {{ and }}
		expr := strings.TrimSpace(match[2 : len(match)-2])

		// Check for built-in function
		if m := builtinRe.FindStringSubmatch(expr); m != nil {
			val, err := callBuiltin(m[1], m[2])
			if err != nil {
				renderErr = err
				return ""
			}
			return val
		}

		// Variable lookup
		val, err := Lookup(expr, s)
		if err != nil {
			renderErr = err
			return ""
		}
		return fmt.Sprintf("%v", val)
	})

	if renderErr != nil {
		return "", renderErr
	}
	return result, nil
}

func callBuiltin(name, args string) (string, error) {
	switch name {
	case "uuid":
		return generateUUID()
	case "now":
		return time.Now().UTC().Format(time.RFC3339), nil
	case "nowms":
		return strconv.FormatInt(time.Now().UnixMilli(), 10), nil
	case "randint":
		return evalRandint(args)
	default:
		return "", &PathError{
			Path:   name + "(" + args + ")",
			Reason: fmt.Sprintf("unknown built-in function %q", name),
		}
	}
}

func generateUUID() (string, error) {
	var uuid [16]byte
	if _, err := rand.Read(uuid[:]); err != nil {
		return "", fmt.Errorf("generating UUID: %w", err)
	}
	// Set version 4 and variant bits
	uuid[6] = (uuid[6] & 0x0f) | 0x40
	uuid[8] = (uuid[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16]), nil
}

func evalRandint(args string) (string, error) {
	parts := strings.Split(args, ",")
	if len(parts) != 2 {
		return "", &PathError{
			Path:   "randint(" + args + ")",
			Reason: "randint requires exactly 2 arguments: randint(min,max)",
		}
	}
	a, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return "", &PathError{
			Path:   "randint(" + args + ")",
			Reason: fmt.Sprintf("first argument %q is not an integer", parts[0]),
		}
	}
	b, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return "", &PathError{
			Path:   "randint(" + args + ")",
			Reason: fmt.Sprintf("second argument %q is not an integer", parts[1]),
		}
	}
	if a > b {
		return "", &PathError{
			Path:   "randint(" + args + ")",
			Reason: fmt.Sprintf("min (%d) must be <= max (%d)", a, b),
		}
	}
	// [a, b] inclusive
	span := int64(b - a + 1)
	n, err := rand.Int(rand.Reader, big.NewInt(span))
	if err != nil {
		return "", fmt.Errorf("generating random int: %w", err)
	}
	return strconv.Itoa(a + int(n.Int64())), nil
}
