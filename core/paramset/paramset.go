// Package paramset defines named parameter sets for reusable test-case inputs.
package paramset

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/core/vars"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgLoadRead(path string, err error) string {
	return fmt.Sprintf("读取参数集文件 %s 失败: %v", path, err)
}

func msgLoadParse(path string, err error) string {
	return fmt.Sprintf("解析参数集文件 %s 失败: %v", path, err)
}

func msgMissingID(path string, i int) string {
	return fmt.Sprintf("参数集文件 %s 第 %d 个参数集缺少 id，已忽略", path, i+1)
}

func msgDuplicateID(path, id string) string {
	return fmt.Sprintf("参数集文件 %s 中参数集 id %q 重复，只保留第一个", path, id)
}

func msgUnusedKey(setID, key string) string {
	return fmt.Sprintf("参数集 %s 的参数 %s 没有被任何用例或环境用到，是不是拼错了", setID, key)
}

func msgUnknownEnv(setID, envID string) string {
	return fmt.Sprintf("参数集 %s 列出的环境 %s 不存在", setID, envID)
}

func msgNoApplicableEnv(setID string) string {
	return fmt.Sprintf("参数集 %s 列出的环境一个也不存在，它什么都不会跑", setID)
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

// Set is a test scenario (spec §7.11): the values every environment shares,
// and per environment the values that differ there — the account to connect
// as, the device to talk to.
//
// 一个参数集列出了哪些环境，就只在这些环境上跑；完全不写 Environments 表示
// 适用全部环境。没有「按用例覆盖」这一层：某条用例独有的参数用它独有的键名
// 放进 Params。
type Set struct {
	ID           string                       `yaml:"id"`
	Name         string                       `yaml:"name,omitempty"`
	Params       map[string]string            `yaml:"params,omitempty"`
	Environments map[string]map[string]string `yaml:"environments,omitempty"`
	// Connect is who the set connects as on every environment, and
	// ConnectByEnv on one (see Identify). 身份单独成块、不塞进 Environments：
	// 后者的键就是「在哪些环境上跑」，混进去会让一个身份值改变适用范围。
	Connect      Identity            `yaml:"connect,omitempty"`
	ConnectByEnv map[string]Identity `yaml:"connect_by_env,omitempty"`
}

// Applies reports whether the set runs on the environment envID.
func (s Set) Applies(envID string) bool {
	if len(s.Environments) == 0 {
		return true
	}
	_, ok := s.Environments[envID]
	return ok
}

// For returns the set's values on envID: Params overlaid with
// Environments[envID]. The returned map is always new; the set is never
// modified.
func (s Set) For(envID string) map[string]string {
	out := make(map[string]string, len(s.Params)+len(s.Environments[envID]))
	for k, v := range s.Params {
		out[k] = v
	}
	for k, v := range s.Environments[envID] {
		out[k] = v
	}
	return out
}

// ---------------------------------------------------------------------------
// Loading
// ---------------------------------------------------------------------------

// paramSetsFile is the on-disk YAML shape.
type paramSetsFile struct {
	ParamSets []Set `yaml:"param_sets"`
}

// Load reads dir/paramsets.yaml and returns the parameter sets found there.
// If the file does not exist, it returns an empty slice and no error.
//
// A file that cannot be read or parsed is an error: the caller must not run
// with nothing in its place, and must not save over it — Save would replace
// every set the user had with none. A set without an ID and a duplicate ID
// are warnings; the rest of the file still loads.
func Load(dir string) ([]Set, []string, error) {
	path := filepath.Join(dir, "paramsets.yaml")

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, errors.New(msgLoadRead(path, err))
	}

	var f paramSetsFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, nil, errors.New(msgLoadParse(path, err))
	}

	// 缺 id 与重复 id 和计划一样处理：一个参数集 ID 是格子键的一维，两个参数集
	// 撞在同一个 ID 上，报告就把两组结果排进同一行。
	var out []Set
	var warnings []string
	seen := make(map[string]bool, len(f.ParamSets))
	for i, ps := range f.ParamSets {
		if ps.ID == "" {
			warnings = append(warnings, msgMissingID(path, i))
			continue
		}
		if seen[ps.ID] {
			warnings = append(warnings, msgDuplicateID(path, ps.ID))
			continue
		}
		seen[ps.ID] = true
		out = append(out, ps)
	}
	return out, warnings, nil
}

// Check reports the environments sets refer to that are not there, as
// warnings — the library still opens:
//
//   - an environment a set lists that does not exist;
//   - a set none of whose listed environments exist: it runs nothing.
//
// Keys no case reads are not here: see UnusedKeys and CheckKeys. 两者分开是
// 因为桌面端在参数集表格里逐行实时标出没用到的键，载入时的一次性警告既会
// 过时（改名、删掉之后还挂着），又会在还没有用例时把每个键都报一遍。
func Check(sets []Set, envs []config.Environment) []string {
	envIDs := map[string]bool{}
	for _, e := range envs {
		envIDs[e.ID] = true
	}
	var warnings []string
	for _, s := range sets {
		applicable := 0
		for _, envID := range sortedKeys(s.Environments) {
			if envIDs[envID] {
				applicable++
			} else {
				warnings = append(warnings, msgUnknownEnv(s.ID, envID))
			}
		}
		if len(s.Environments) > 0 && applicable == 0 {
			warnings = append(warnings, msgNoApplicableEnv(s.ID))
		}
	}
	return warnings
}

// Need is what the library says about one parameter before any set gives
// it. 一个键出现在 Needs 里，就说明运行时有东西会读它。
type Need struct {
	// Default is the first non-empty default a case declares for it.
	Default string
	// Required: some case declares it required with no default.
	Required bool
	// About is the label and description of the first case that declares it.
	About string
	// Undeclared is the cases, sorted, whose steps read it through
	// {{params.KEY}} without declaring it as an input. 什么都没给时这些用例的
	// 步骤渲染不出来，会出错——它们没声明默认值可以回落。
	Undeclared []string
	// Connects is the environments whose connection reads it: required
	// there, and only there.
	Connects map[string]bool
}

// Needs is every parameter the library reads when it runs s, by key: the
// inputs cases declare, the {{params.KEY}} their steps read, and the ones
// the identity s connects as reads on each environment it runs on. 这是「库会读哪些参数」唯一的答案：参数集表格列哪些行、
// 哪个键算没用到，都从这里来。
//
// 环境 params 给的键不在里面：环境给了值不等于有人读它。
func Needs(envs []config.Environment, cases []suite.Case, s Set) map[string]Need {
	out := map[string]Need{}
	for _, c := range cases {
		declared := map[string]bool{}
		for _, in := range c.Inputs {
			declared[in.Name] = true
			n := out[in.Name]
			if n.Default == "" {
				n.Default = in.Default
			}
			n.Required = n.Required || (in.Required && in.Default == "")
			if n.About == "" {
				n.About = strings.TrimSpace(in.Label + " " + in.Description)
			}
			out[in.Name] = n
		}
		for _, tmpl := range c.Templates() {
			for _, k := range vars.ParamRefs(tmpl) {
				n := out[k]
				if !declared[k] && !slices.Contains(n.Undeclared, c.ID) {
					n.Undeclared = append(n.Undeclared, c.ID)
				}
				out[k] = n
			}
		}
	}
	for k, n := range out {
		sort.Strings(n.Undeclared)
		out[k] = n
	}
	for _, e := range envs {
		if !s.Applies(e.ID) {
			continue
		}
		who := Identify(e, s)
		tmpls := []string{who.ClientID, who.Username}
		if who.Username == "" {
			tmpls = append(tmpls, e.Connect.CredentialRef) // 旧的凭据别名，见 spec §7.12
		}
		if w := e.Connect.Will; w != nil {
			tmpls = append(tmpls, w.Topic, w.Payload) // 遗嘱常带设备 SN
		}
		for _, tmpl := range tmpls {
			for _, k := range vars.ParamRefs(tmpl) {
				n := out[k]
				if n.Connects == nil {
					n.Connects = map[string]bool{}
				}
				n.Connects[e.ID] = true
				out[k] = n
			}
		}
	}
	return out
}

// UnusedKeys is the keys of s that are not in needs (see Needs), sorted:
// most likely a typo — nothing reads them.
func UnusedKeys(s Set, needs map[string]Need) []string {
	keys := map[string]bool{}
	for k := range s.Params {
		keys[k] = true
	}
	for _, vals := range s.Environments {
		for k := range vals {
			keys[k] = true
		}
	}
	var out []string
	for _, k := range sortedKeys(keys) {
		if _, ok := needs[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// CheckKeys is UnusedKeys of every set as warnings, for the command line,
// where the files are written by hand and a typo is likely.
func CheckKeys(sets []Set, envs []config.Environment, cases []suite.Case) []string {
	var warnings []string
	for _, s := range sets {
		for _, k := range UnusedKeys(s, Needs(envs, cases, s)) {
			warnings = append(warnings, msgUnusedKey(s.ID, k))
		}
	}
	return warnings
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
