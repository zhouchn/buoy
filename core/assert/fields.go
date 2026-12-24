package assert

import (
	"slices"
	"strconv"
	"strings"
)

// Field is one single value inside a message body: the path an Assertion
// checks it by, and the value as Equals expects it.
type Field struct{ Path, Value string }

// Fields is every single value in body (no objects or arrays), objects by
// key order. A key a dotted path cannot name is left out.
func Fields(body any) []Field {
	var out []Field
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(v))
			for k := range v {
				if k != "" && !strings.Contains(k, ".") {
					keys = append(keys, k)
				}
			}
			slices.Sort(keys)
			for _, k := range keys {
				walk(path+"."+k, v[k])
			}
		case []any:
			for i, e := range v {
				walk(path+"."+strconv.Itoa(i), e)
			}
		default:
			out = append(out, Field{path, formatValue(v)})
		}
	}
	walk("body", body)
	return out
}
