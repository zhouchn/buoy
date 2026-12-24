package suite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	goyaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"

	"github.com/morn/buoy/core/fsutil"
)

// ---------------------------------------------------------------------------
// 改用例文件：按行切出一条用例的文本，换掉、追加或去掉它，文件其余部分逐字
// 保留（注释、排版、不认识的字段）。
//
// 不走「整个文件重新序列化」：Suite 里没有的字段、锚点、注释会一声不响地没掉。
// 切行靠的是缩进，写法千奇百怪时可能切错，所以改完一律重新解析、和原来逐条
// 比对，对不上就报错，绝不给出一份改坏的。
// ---------------------------------------------------------------------------

func msgCannotEdit(path string) string {
	return fmt.Sprintf("%s 的写法没法在这里改，请用文本编辑器改", filepath.Base(path))
}
func msgFileChanged(path string) string {
	return fmt.Sprintf("%s 在别处被改过，先重新载入再存，免得盖掉那边的修改", filepath.Base(path))
}
func msgCannotMarshal() string { return "这条消息的内容没法原样写进 YAML" }
func msgCaseNeedsID() string   { return "用例要有 id" }
func msgDuplicateID(id string) string {
	return fmt.Sprintf("已经有 id 为 %s 的用例了", id)
}
func msgSaveFailed(path string, err error) string {
	return fmt.Sprintf("写入用例文件 %s 失败: %v", path, err)
}

// MarshalCase is c as the text CaseText gives, fields not set left out.
//
// 写完读回来比一遍：YAML 库遇到制表符、\r\n 会不加引号地写出来，读回来就少了
// 几个字节。那时所有字符串改用双引号转义写，难看但一个字节不差。
func MarshalCase(c Case) (string, error) {
	opts := []goyaml.EncodeOption{goyaml.Indent(2), goyaml.IndentSequence(true)}
	for _, style := range [][]goyaml.EncodeOption{
		{goyaml.UseLiteralStyleIfMultiline(true), goyaml.UseSingleQuote(true)},
		{goyaml.CustomMarshaler(func(s string) ([]byte, error) { return json.Marshal(s) })},
	} {
		b, err := goyaml.MarshalWithOptions(c, append(style, opts...)...)
		if err != nil {
			return "", err
		}
		var back Case
		if err := goyaml.Unmarshal(b, &back); err == nil && reflect.DeepEqual(back, c) {
			return string(b), nil
		}
	}
	return "", errors.New(msgCannotMarshal())
}

// CaseText is the YAML of case i on its own, not indented.
func (s *Suite) CaseText(i int) (string, error) {
	lines, spans, err := s.split()
	if err != nil {
		return "", err
	}
	sp := spans[i]
	first, pad := cutDash(lines[sp.start])
	out := []string{first}
	if first == "" { // 「-」独占一行
		out = nil
	}
	for _, l := range lines[sp.start+1 : sp.end] {
		n := min(indentOf(l), pad)
		out = append(out, l[n:])
	}
	return strings.Join(out, "\n") + "\n", nil
}

// WithCase is s with text as case i, or after the last one when i is how
// many there are. s is left as it was.
func (s *Suite) WithCase(i int, text string) (*Suite, error) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), " \n")
	if text == "" {
		return nil, errors.New(msgCaseNeedsID())
	}
	next, err := s.splice(i, text)
	if err != nil {
		return nil, err
	}
	want := slices.Clone(s.Cases)
	if i == len(want) {
		want = append(want, Case{})
	}
	if len(next.Cases) != len(want) {
		return nil, errors.New(msgCannotEdit(s.Path))
	}
	c := next.Cases[i]
	want[i] = c
	if !reflect.DeepEqual(next.Cases, want) {
		return nil, errors.New(msgCannotEdit(s.Path))
	}
	if strings.TrimSpace(c.ID) == "" {
		return nil, errors.New(msgCaseNeedsID())
	}
	for j, o := range next.Cases {
		if j != i && o.ID == c.ID {
			return nil, errors.New(msgDuplicateID(c.ID))
		}
	}
	return next, nil
}

// WithoutCase is s without case i.
func (s *Suite) WithoutCase(i int) (*Suite, error) {
	next, err := s.splice(i, "")
	if err != nil {
		return nil, err
	}
	want := slices.Delete(slices.Clone(s.Cases), i, i+1)
	if len(next.Cases) != len(want) || len(want) > 0 && !reflect.DeepEqual(next.Cases, want) {
		return nil, errors.New(msgCannotEdit(s.Path))
	}
	return next, nil
}

// Save writes s to its file, which must still hold what old was loaded
// from — or not be there, when old was never in a file.
func (s *Suite) Save(old *Suite) error {
	disk, err := os.ReadFile(s.Path)
	switch {
	case errors.Is(err, os.ErrNotExist) && old.Source == nil:
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return errors.New(msgSaveFailed(s.Path, err))
	case err != nil || old.Source == nil || !bytes.Equal(disk, old.Source):
		return errors.New(msgFileChanged(s.Path))
	}
	if err := fsutil.WriteAtomic(s.Path, s.Source, 0o644); err != nil {
		return errors.New(msgSaveFailed(s.Path, err))
	}
	return nil
}

// UnknownField says which field of s's file means nothing to Buoy, "" when
// none: 多半是拼错了，载入时会被悄悄忽略，断言写错了名字就等于没有断言。
func (s *Suite) UnknownField() string {
	err := goyaml.UnmarshalWithOptions(s.Source, &Suite{}, goyaml.Strict())
	var unknown *goyaml.UnknownFieldError
	if !errors.As(err, &unknown) {
		return ""
	}
	if m := quotedRe.FindStringSubmatch(unknown.Message); m != nil {
		return m[1]
	}
	return unknown.Message
}

// quotedRe finds the name in 「unknown field "x"」.
var quotedRe = regexp.MustCompile(`"(.+?)"`)

// span is the lines [start, end) of one case.
type span struct{ start, end int }

var emptyCasesRe = regexp.MustCompile(`^cases:\s*(\[\s*\]|null|~)?\s*(#.*)?$`)

// splice puts text in place of case i (after the last one when i is how many
// there are; "" takes it out) and parses what comes of it.
func (s *Suite) splice(i int, text string) (*Suite, error) {
	if s.Source == nil {
		head, err := goyaml.Marshal(struct {
			Name string `yaml:"name"`
		}{s.Name})
		if err != nil {
			return nil, err
		}
		return parse(s.Path, []byte(string(head)+"cases:\n"+strings.Join(asItem(text, 2), "\n")+"\n"))
	}
	lines, spans, err := s.split()
	if err != nil {
		return nil, err
	}
	pad, at := 2, span{}
	switch {
	case i < len(spans):
		at, pad = spans[i], indentOf(lines[spans[i].start])
	case len(spans) > 0:
		last := spans[len(spans)-1]
		at, pad = span{last.end, last.end}, indentOf(lines[last.start])
	default:
		k := slices.IndexFunc(lines, emptyCasesRe.MatchString)
		if k >= 0 {
			lines[k] = "cases:"
		} else {
			for k = len(lines); k > 0 && strings.TrimSpace(lines[k-1]) == ""; k-- {
			}
			lines = slices.Insert(lines, k, "cases:")
		}
		at = span{k + 1, k + 1}
	}
	var item []string
	if text != "" {
		item = asItem(text, pad)
	}
	lines = slices.Replace(lines, at.start, at.end, item...)
	if lines[len(lines)-1] != "" {
		lines = append(lines, "")
	}
	eol := "\n"
	if bytes.Contains(s.Source, []byte("\r\n")) {
		eol = "\r\n"
	}
	return parse(s.Path, []byte(strings.Join(lines, eol)))
}

// split is s's file by line, and which lines each case is. 紧挨在一条前面、
// 和「-」对齐的注释不属于任何一条，留在原地。
func (s *Suite) split() ([]string, []span, error) {
	fail := func() ([]string, []span, error) { return nil, nil, errors.New(msgCannotEdit(s.Path)) }
	text := strings.ReplaceAll(string(s.Source), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(s.Cases) == 0 {
		return lines, nil, nil
	}
	seq := casesNode(text)
	if seq == nil || seq.IsFlowStyle {
		return fail()
	}
	from := seq.Start.Position.Line - 1
	if from < 0 || from >= len(lines) || !isDash(strings.TrimLeft(lines[from], " ")) {
		return fail()
	}
	pad := indentOf(lines[from])
	var spans []span
	for n := from; n < len(lines); n++ {
		l := lines[n]
		body := l[indentOf(l):]
		switch {
		case indentOf(l) == pad && isDash(body):
			spans = append(spans, span{n, n + 1})
			continue
		case body == "" || indentOf(l) <= pad && strings.HasPrefix(body, "#"):
			continue // 后面还有更深的内容才算进这一条
		case indentOf(l) <= pad:
			n = len(lines) // cases 到此为止
			continue
		}
		spans[len(spans)-1].end = n + 1
	}
	if len(spans) != len(s.Cases) {
		return fail()
	}
	return lines, spans, nil
}

// casesNode is the list under the top-level cases of text, nil when it is
// not one.
func casesNode(text string) *ast.SequenceNode {
	f, err := parser.ParseBytes([]byte(text), 0)
	if err != nil || len(f.Docs) == 0 {
		return nil
	}
	var kvs []*ast.MappingValueNode
	switch b := f.Docs[0].Body.(type) {
	case *ast.MappingNode:
		kvs = b.Values
	case *ast.MappingValueNode:
		kvs = []*ast.MappingValueNode{b}
	}
	for _, kv := range kvs {
		if kv.Key.String() == "cases" {
			seq, _ := kv.Value.(*ast.SequenceNode)
			return seq
		}
	}
	return nil
}

func indentOf(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }

func isDash(body string) bool { return body == "-" || strings.HasPrefix(body, "- ") }

// cutDash is what follows the 「- 」 on line l, and the column it is at.
func cutDash(l string) (rest string, col int) {
	rest = strings.TrimLeft(l[indentOf(l)+1:], " ")
	if rest == "" {
		return "", indentOf(l) + 2
	}
	return rest, len(l) - len(rest)
}

// asItem is text as a list item whose 「-」 is at column pad.
func asItem(text string, pad int) []string {
	out := strings.Split(text, "\n")
	for i, l := range out {
		switch {
		case i == 0:
			out[i] = strings.Repeat(" ", pad) + "- " + l
		case l != "":
			out[i] = strings.Repeat(" ", pad+2) + l
		}
	}
	return out
}
