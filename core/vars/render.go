package vars

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/morn/buoy/core/internal/valpath"
	"github.com/morn/buoy/core/message"
)

var templateRe = regexp.MustCompile(`\{\{(.+?)\}\}`)

// builtinRe matches function-call syntax: name(args)
var builtinRe = regexp.MustCompile(`^(\w+)\((.*)\)$`)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgPathError(path, reason string) string {
	return fmt.Sprintf("变量 {{%s}} 解析失败: %s", path, reason)
}

func msgPathTooShort() string {
	return "变量路径至少要有两段（例如 inputs.sn）"
}

func msgUnknownRoot(root string) string {
	return fmt.Sprintf("无法识别的变量来源 %q（可用: params、sysenv、steps）", root)
}

func msgLegacyRoot(path, replacement string) string {
	return fmt.Sprintf("{{%s}} 是旧写法，请改为 {{%s}}", path, replacement)
}

func msgStepIndexRequired() string {
	return "steps 后面需要步骤序号（例如 steps.1）"
}

func msgStepIndexNotNumber(seg string) string {
	return fmt.Sprintf("步骤序号 %q 不是数字", seg)
}

func msgStepNotExist(idx, have int) string {
	return fmt.Sprintf("第 %d 个步骤不存在（当前共有 %d 个步骤）", idx, have)
}

func msgStepFieldRequired() string {
	return "步骤序号后面需要写 request 或 response"
}

func msgUnknownStepField(seg string) string {
	return fmt.Sprintf("无法识别的步骤字段 %q（可用: request、response）", seg)
}

func msgStepNoMessage(idx int, field string) string {
	return fmt.Sprintf("第 %d 个步骤没有 %s 消息", idx, field)
}

func msgMessageFieldRequired() string {
	return "request/response 后面需要写 body、topic 或 properties"
}

func msgKeyRequired() string {
	return "需要指定键名"
}

func msgKeyNotFound(key string) string {
	return fmt.Sprintf("没有找到 %q", key)
}

func msgUnknownBuiltin(name string) string {
	return fmt.Sprintf("无法识别的内置函数 %q（可用: uuid、now、nowms、randint）", name)
}

func msgRandintArgCount() string {
	return "randint 需要两个参数，例如 randint(1,100)"
}

func msgRandintNotInt(which, arg string) string {
	return fmt.Sprintf("randint 的%s个参数 %q 不是整数", which, arg)
}

func msgRandintRange(a, b int) string {
	return fmt.Sprintf("randint 的最小值 %d 必须不大于最大值 %d", a, b)
}

func msgUUIDFailed() string { return "生成 UUID 失败" }

func msgRandomFailed() string { return "生成随机数失败" }

// Lookup resolves a dot-separated path against the Scope.
// Paths start with "params.", "sysenv.", or "steps." followed by field segments.
// For steps, the index is 1-based: "steps.1" refers to Steps[0].
// Array elements use numeric segments: "body.items.0.id".
func Lookup(path string, s Scope) (any, error) {
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return nil, &PathError{Path: path, Reason: msgPathTooShort()}
	}

	if _, repl, ok := LegacyRoot(path); ok {
		return nil, &PathError{Path: path, Reason: msgLegacyRoot(path, repl+path[strings.Index(path, "."):])}
	}

	switch parts[0] {
	case "params":
		return lookupMap(path, parts[1:], toAnyMap(s.Params))
	case "sysenv":
		return lookupMap(path, parts[1:], toAnyMap(s.SysEnv))
	case "steps":
		return lookupStep(path, parts[1:], s)
	default:
		return nil, &PathError{Path: path, Reason: msgUnknownRoot(parts[0])}
	}
}

// LegacyRoot reports whether expr starts with a root that 2026-11-24 retired:
// inputs and env both became params. It returns the old root and its
// replacement so a caller can say exactly what to write instead.
func LegacyRoot(expr string) (old, replacement string, ok bool) {
	root, _, found := strings.Cut(strings.TrimSpace(expr), ".")
	if !found {
		return "", "", false
	}
	switch root {
	case "inputs", "env":
		return root, "params", true
	}
	return "", "", false
}

// ParamRefs lists the parameter keys tmpl reads through {{params.KEY…}}, in
// order of first appearance and without repeats. For a nested path only the
// first segment counts: that is the key a parameter set supplies.
func ParamRefs(tmpl string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range templateRe.FindAllStringSubmatch(tmpl, -1) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(m[1]), "params.")
		if !ok {
			continue
		}
		key, _, _ := strings.Cut(rest, ".")
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

func lookupStep(fullPath string, parts []string, s Scope) (any, error) {
	if len(parts) < 1 {
		return nil, &PathError{Path: fullPath, Reason: msgStepIndexRequired()}
	}

	idx, err := strconv.Atoi(parts[0])
	if err != nil {
		return nil, &PathError{Path: fullPath, Reason: msgStepIndexNotNumber(parts[0])}
	}

	// 1-based: steps.1 → Steps[0]
	zeroIdx := idx - 1
	if zeroIdx < 0 || zeroIdx >= len(s.Steps) {
		return nil, &PathError{Path: fullPath, Reason: msgStepNotExist(idx, len(s.Steps))}
	}

	step := s.Steps[zeroIdx]
	if len(parts) < 2 {
		return nil, &PathError{Path: fullPath, Reason: msgStepFieldRequired()}
	}

	var msg *message.Message
	switch parts[1] {
	case "request":
		msg = step.Request
	case "response":
		msg = step.Response
	default:
		return nil, &PathError{Path: fullPath, Reason: msgUnknownStepField(parts[1])}
	}

	if msg == nil {
		return nil, &PathError{Path: fullPath, Reason: msgStepNoMessage(idx, parts[1])}
	}

	remaining := parts[2:]
	if len(remaining) == 0 {
		return nil, &PathError{Path: fullPath, Reason: msgMessageFieldRequired()}
	}

	v, err := valpath.LookupMessage(remaining, msg)
	if err != nil {
		return nil, &PathError{Path: fullPath, Reason: err.Error()}
	}
	return v, nil
}

func lookupMap(fullPath string, parts []string, m map[string]any) (any, error) {
	if len(parts) == 0 {
		return nil, &PathError{Path: fullPath, Reason: msgKeyRequired()}
	}
	key := parts[0]
	v, ok := m[key]
	if !ok {
		return nil, &PathError{Path: fullPath, Reason: msgKeyNotFound(key)}
	}
	if len(parts) == 1 {
		return v, nil
	}
	rest, err := valpath.Traverse(parts[1:], v)
	if err != nil {
		return nil, &PathError{Path: fullPath, Reason: err.Error()}
	}
	return rest, nil
}

func toAnyMap(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Render replaces all {{...}} expressions in tmpl with their resolved values.
// Expressions can be variable paths (params.sn, steps.1.response.body.x)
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
		return valpath.Format(val)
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
			Reason: msgUnknownBuiltin(name),
		}
	}
}

func generateUUID() (string, error) {
	var uuid [16]byte
	if _, err := rand.Read(uuid[:]); err != nil {
		return "", fmt.Errorf("%s: %w", msgUUIDFailed(), err)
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
			Reason: msgRandintArgCount(),
		}
	}
	a, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return "", &PathError{
			Path:   "randint(" + args + ")",
			Reason: msgRandintNotInt("第一", parts[0]),
		}
	}
	b, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return "", &PathError{
			Path:   "randint(" + args + ")",
			Reason: msgRandintNotInt("第二", parts[1]),
		}
	}
	if a > b {
		return "", &PathError{
			Path:   "randint(" + args + ")",
			Reason: msgRandintRange(a, b),
		}
	}
	// [a, b] inclusive
	span := int64(b - a + 1)
	n, err := rand.Int(rand.Reader, big.NewInt(span))
	if err != nil {
		return "", fmt.Errorf("%s: %w", msgRandomFailed(), err)
	}
	return strconv.Itoa(a + int(n.Int64())), nil
}
