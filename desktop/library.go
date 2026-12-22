package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/plan"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgSuiteLoadFailed(path string) string {
	return fmt.Sprintf("加载用例文件 %s 失败", path)
}

func msgSuitesDirReadFailed() string {
	return "读取 suites 目录失败"
}

func msgPlanUnknownCase(planID, caseID string) string {
	return fmt.Sprintf("计划 %q 引用了不存在的用例 %q，已忽略", planID, caseID)
}

func msgPlanUnknownEnv(planID, targetID string) string {
	return fmt.Sprintf("计划 %q 引用了不存在的环境 %q，已忽略", planID, targetID)
}

// Library is everything the app knows: targets, cases, parameter sets and
// plans. It lives in one fixed data directory (see dataDir) — there is no
// workspace to pick, open or switch.
//
// 磁盘布局与原先的工作区相同：environments.yaml、suites/*.yaml、paramsets.yaml，
// 再加 plans.yaml。只是目录不再由用户选择，而是应用自己的数据目录。
type Library struct {
	Dir       string
	Cfg       *config.Config
	Suites    []*suite.Suite
	ParamSets []paramset.Set
	// ParamSetsErr is why paramsets.yaml could not be loaded, nil when it
	// loaded (or is not there yet). While it is set the 参数 view does not
	// save: saving would replace the file it could not read with nothing.
	ParamSetsErr error
	// Plans are the plans defined in plans.yaml, in file order and as the
	// file has them — IDs of cases or targets that no longer exist included
	// (see checkPlans). The built-in 全部 is not in this slice; PlanList puts
	// it in front.
	Plans []plan.Plan
	// PlansErr is why plans.yaml could not be loaded, nil when it loaded or
	// is missing. While it is set the plans are read-only: saving would
	// replace the file the user has with what little was loaded.
	PlansErr error
	// Workbench is the 工作台's saved connections (workbench.yaml).
	Workbench []config.WorkbenchConn
	// WorkbenchErr is why workbench.yaml could not be loaded; while it is
	// set the 工作台 does not save over it.
	WorkbenchErr error
	// Passwords opens and seals clients' passwords with this installation's
	// master key.
	Passwords creds.ClientPasswords
	// KeyProtected is false when the master key sits in the data directory
	// rather than the system keychain.
	KeyProtected bool
}

// HasCase returns true if any loaded suite contains a case with the given ID.
func (l *Library) HasCase(id string) bool {
	_, ok := l.FindCase(id)
	return ok
}

// FindCase looks up a case by ID across all loaded suites.
func (l *Library) FindCase(id string) (suite.Case, bool) {
	for _, s := range l.Suites {
		if c, ok := s.Case(id); ok {
			return c, true
		}
	}
	return suite.Case{}, false
}

// PlanList is every plan a picker offers: the built-in 全部 first, then the
// plans from plans.yaml.
func (l *Library) PlanList() []plan.Plan {
	out := make([]plan.Plan, 0, len(l.Plans)+1)
	out = append(out, plan.All())
	return append(out, l.Plans...)
}

// FindPlan looks up a plan by ID. The empty ID is 全部. An ID that is no
// longer defined (plans.yaml was edited and reloaded) also falls back to
// 全部, and ok reports that it did.
func (l *Library) FindPlan(id string) (p plan.Plan, ok bool) {
	if id == "" {
		return plan.All(), true
	}
	for _, p := range l.Plans {
		if p.ID == id {
			return p, true
		}
	}
	return plan.All(), false
}

// PlanCases is the cases the plan runs, in library order.
func (l *Library) PlanCases(p plan.Plan) []suite.Case {
	var out []suite.Case
	for _, s := range l.Suites {
		for _, c := range s.Cases {
			if p.IncludesCase(c.ID) {
				out = append(out, c)
			}
		}
	}
	return out
}

// PlanEnvs is the targets the plan runs against, in environments.yaml order.
func (l *Library) PlanEnvs(p plan.Plan) []config.Environment {
	if l.Cfg == nil {
		return nil
	}
	var out []config.Environment
	for _, t := range l.Cfg.Environments {
		if p.IncludesEnv(t.ID) {
			out = append(out, t)
		}
	}
	return out
}

// LoadLibrary loads the library from dir. The second return value contains
// per-file warnings for files that failed to load; those files are skipped
// rather than failing the entire load. An empty or missing directory is a
// legal (empty) library.
func LoadLibrary(dir string) (*Library, []string, error) {
	cfg, err := loadEnvironments(dir)
	if err != nil {
		return nil, nil, err
	}

	suites, warnings := loadSuites(dir)

	paramSets, psWarnings, psErr := paramset.Load(dir)
	warnings = append(warnings, psWarnings...)
	if psErr != nil {
		warnings = append(warnings, psErr.Error())
	}

	plans, planWarnings, plansErr := plan.Load(dir)
	warnings = append(warnings, planWarnings...)
	if plansErr != nil {
		warnings = append(warnings, plansErr.Error())
	}

	wb, wbErr := config.LoadWorkbench(dir, cfg)
	if wbErr != nil {
		warnings = append(warnings, wbErr.Error())
	}

	key, protected, err := loadMasterKey(dir)
	if err != nil {
		return nil, nil, err
	}
	if !protected {
		warnings = append(warnings, msgKeyNotProtected())
	}

	lib := &Library{Dir: dir, Cfg: cfg, Suites: suites, ParamSets: paramSets, ParamSetsErr: psErr,
		Plans: plans, PlansErr: plansErr, Workbench: wb, WorkbenchErr: wbErr,
		Passwords: creds.ClientPasswords{Key: key}, KeyProtected: protected}
	warnings = append(warnings, lib.checkPlans(plans)...)
	// 没用到的键不在这里报：参数视图逐行实时标出（paramRow）。
	warnings = append(warnings, paramset.Check(lib.ParamSets, cfg.Environments)...)
	refs := make([]config.SetRefs, len(lib.ParamSets))
	for i, s := range lib.ParamSets {
		refs[i] = s.Refs()
	}
	if err := cfg.ValidateRefs(refs, wb); err != nil {
		warnings = append(warnings, err.Error())
	}
	return lib, warnings, nil
}

// allCases is every case of every suite, in load order.
func (l *Library) allCases() []suite.Case {
	var out []suite.Case
	for _, s := range l.Suites {
		out = append(out, s.Cases...)
	}
	return out
}

// checkPlans says which plans name cases and targets that do not exist.
//
// 只出警告，不改计划：计划会被写回 plans.yaml（改名、删除、存成计划），
// 在内存里丢掉的 ID 写回去就从文件里永远没了；只列了拼错 ID 的计划，列表
// 被丢空还会变成「全部」，跑起它本想避开的用例。留着不存在的 ID 无害——
// PlanCases、PlanEnvs 只挑存在的。
func (l *Library) checkPlans(plans []plan.Plan) []string {
	var warnings []string
	for _, p := range plans {
		for _, id := range p.Cases {
			if !l.HasCase(id) {
				warnings = append(warnings, msgPlanUnknownCase(p.ID, id))
			}
		}
		for _, id := range p.Envs {
			if _, ok := l.Cfg.Environment(id); !ok {
				warnings = append(warnings, msgPlanUnknownEnv(p.ID, id))
			}
		}
	}
	return warnings
}

// loadEnvironments loads dir/environments.yaml; see config.LoadDir.
func loadEnvironments(dir string) (*config.Config, error) {
	return config.LoadDir(dir)
}

// loadSuites loads all *.yaml files from dir/suites/. Files that fail to
// parse are reported as warnings; successfully loaded suites are returned.
func loadSuites(dir string) ([]*suite.Suite, []string) {
	suitesDir := filepath.Join(dir, "suites")
	entries, err := os.ReadDir(suitesDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", msgSuitesDirReadFailed(), err)}
	}

	// Sort for deterministic order.
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var suites []*suite.Suite
	var warnings []string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		path := filepath.Join(suitesDir, e.Name())
		s, err := suite.Load(path)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", msgSuiteLoadFailed(path), err))
			continue
		}
		suites = append(suites, s)
	}
	return suites, warnings
}
