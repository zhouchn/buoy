// Package plan defines named run plans: which cases run against which targets.
//
// 计划只框定「用例 × 环境」。参数集不在计划里：它是每次运行都要换的那一维，
// 放进计划就意味着每换一组参数都得改计划或复制一份计划。一次运行由
// 「计划 × 运行时选中的参数集」共同决定。
package plan

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"

	"github.com/morn/buoy/core/fsutil"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgLoadRead(path string, err error) string {
	return fmt.Sprintf("读取计划文件 %s 失败: %v", path, err)
}

func msgLoadParse(path string, err error) string {
	return fmt.Sprintf("解析计划文件 %s 失败: %v", path, err)
}

func msgMissingID(path string, i int) string {
	return fmt.Sprintf("计划文件 %s 第 %d 个计划缺少 id，已忽略", path, i+1)
}

func msgDuplicateID(path, id string) string {
	return fmt.Sprintf("计划文件 %s 中计划 id %q 重复，只保留第一个", path, id)
}

func msgSaveFailed(err error) string {
	return fmt.Sprintf("计划没有存上：%v", err)
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

// Plan is a named scope of a run.
//
// Cases and Targets list IDs. An empty list means 全部: a plan that wants
// every case should not have to be edited each time a case is added, and the
// list it would otherwise hold is exactly the list that drifts.
type Plan struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	// omitempty：空列表就是「全部」，写回时不落一个 `cases: []`——读回来
	// 它是空切片而不是 nil，同一个计划写一遍就变了样。
	Cases []string `yaml:"cases,omitempty"`
	Envs  []string `yaml:"environments,omitempty"`
}

// All is the built-in plan that every library has: every case against every
// target. Its ID is empty so that the zero value of a 「选中的计划」 field
// selects it.
func All() Plan {
	return Plan{Name: "全部"}
}

// Label is what a picker shows for the plan.
func (p Plan) Label() string {
	if p.Name != "" {
		return p.Name
	}
	return p.ID
}

// IncludesCase reports whether the plan runs the given case.
func (p Plan) IncludesCase(id string) bool { return includes(p.Cases, id) }

// IncludesEnv reports whether the plan runs against the given target.
func (p Plan) IncludesEnv(id string) bool { return includes(p.Envs, id) }

func includes(list []string, id string) bool {
	if len(list) == 0 {
		return true
	}
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Loading
// ---------------------------------------------------------------------------

type plansFile struct {
	Plans []Plan `yaml:"plans"`
}

// Load reads dir/plans.yaml. A missing file is not an error: the library then
// has only the built-in 全部.
//
// A file that cannot be read or parsed is an error, as with the other data files:
// the caller must not save over it — Save would replace every plan the user
// had with none. A plan without an ID and a duplicate ID are warnings; the
// rest of the file still loads.
//
// Load does not check that the listed cases and targets exist; it cannot see
// them. The caller that holds the whole library does that.
//
// source is the file's bytes, for Save.
func Load(dir string) (plans []Plan, source []byte, warnings []string, err error) {
	path := filepath.Join(dir, "plans.yaml")

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, errors.New(msgLoadRead(path, err))
	}

	var f plansFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, nil, nil, errors.New(msgLoadParse(path, err))
	}

	var out []Plan
	seen := make(map[string]bool, len(f.Plans))
	for i, p := range f.Plans {
		// 空 id 留给内置的「全部」：一个没写 id 的计划会和它撞在零值上，
		// 选中哪一个就说不清了。
		if p.ID == "" {
			warnings = append(warnings, msgMissingID(path, i))
			continue
		}
		if seen[p.ID] {
			warnings = append(warnings, msgDuplicateID(path, p.ID))
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	return out, data, warnings, nil
}

// ---------------------------------------------------------------------------
// Saving
// ---------------------------------------------------------------------------

// Save writes plans to dir/plans.yaml, replacing it whole, when the file is
// still loaded: the source Load or the last Save gave. It returns the file's
// new source.
//
// 先写同目录下的临时文件再改名：写到一半崩了，原来的文件还是完整的。
func Save(dir string, plans []Plan, loaded []byte) (source []byte, err error) {
	data, err := yaml.Marshal(plansFile{Plans: plans})
	if err != nil {
		return nil, errors.New(msgSaveFailed(err))
	}
	if err := fsutil.Replace(filepath.Join(dir, "plans.yaml"), loaded, data, 0o644); err != nil {
		return nil, errors.New(msgSaveFailed(err))
	}
	return data, nil
}

// NewID is an ID no plan in plans has: plan-N, N counting up from one past
// how many there are.
func NewID(plans []Plan) string {
	taken := make(map[string]bool, len(plans))
	for _, p := range plans {
		taken[p.ID] = true
	}
	for n := len(plans) + 1; ; n++ {
		id := "plan-" + strconv.Itoa(n)
		if !taken[id] {
			return id
		}
	}
}
