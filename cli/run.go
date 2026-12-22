package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/report"
	"github.com/morn/buoy/core/suite"
)

// ---------------------------------------------------------------------------
// User-facing message templates for `buoy run`
// ---------------------------------------------------------------------------

func msgSuiteLoad(path string, err error) string {
	return fmt.Sprintf("加载用例文件 %s 失败: %v", path, err)
}

func msgMissingSuiteArg() string {
	return "请指定用例文件路径，例如: buoy run suite.yaml"
}

func msgMissingInput(caseID string, err error) string {
	return fmt.Sprintf("用例 %s: %v", caseID, err)
}

func msgRunHeader(suiteName string, targetCount, caseCount int) string {
	return fmt.Sprintf("运行: %s（%d 个环境 × %d 条用例）", suiteName, targetCount, caseCount)
}

func msgCaseResult(targetID, caseID string, status engine.Status, elapsed string) string {
	return fmt.Sprintf("  [%s] %s / %s（%s）", msgStatusLabel(status), targetID, caseID, elapsed)
}

func msgStepDetail(stepName string, status engine.Status, errMsg string) string {
	if errMsg != "" {
		return fmt.Sprintf("         步骤 %q: %s — %s", stepName, msgStatusLabel(status), errMsg)
	}
	return fmt.Sprintf("         步骤 %q: %s", stepName, msgStatusLabel(status))
}

func msgSummaryLine(s engine.Summary) string {
	parts := []string{fmt.Sprintf("共 %d 条", s.Total)}
	if s.Passed > 0 {
		parts = append(parts, fmt.Sprintf("通过 %d", s.Passed))
	}
	if s.Failed > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d", s.Failed))
	}
	if s.TimedOut > 0 {
		parts = append(parts, fmt.Sprintf("超时 %d", s.TimedOut))
	}
	if s.Errored > 0 {
		parts = append(parts, fmt.Sprintf("错误 %d", s.Errored))
	}
	if s.Blocked > 0 {
		parts = append(parts, fmt.Sprintf("阻止 %d", s.Blocked))
	}
	return strings.Join(parts, "，")
}

func msgDivergenceHeader() string {
	return "归因分析:"
}

func msgDivergenceLine(summary string) string {
	return "  ⚠ " + summary
}

func msgRunHeaderWithParamSets(suiteName string, envCount, caseCount, paramSetCount, cells int) string {
	return fmt.Sprintf("运行: %s（%d 个环境 × %d 条用例 × %d 组参数，实际 %d 格）", suiteName, envCount, caseCount, paramSetCount, cells)
}

func msgCaseResultWithParamSet(targetID, caseID, paramSetID string, status engine.Status, elapsed string) string {
	return fmt.Sprintf("  [%s] %s / %s / %s（%s）", msgStatusLabel(status), targetID, caseID, paramSetID, elapsed)
}

func msgDivergenceLineWithParamSet(paramSetID, summary string) string {
	return fmt.Sprintf("  ⚠ [%s] %s", paramSetID, summary)
}

func msgParamSetNotFound(ids []string) string {
	return fmt.Sprintf("参数集 %s 未在 paramsets.yaml 中找到", strings.Join(ids, "、"))
}

func msgParamSetNoFile() string {
	return "指定了 --param-set 但未找到 paramsets.yaml 文件"
}

func msgNothingRan() string {
	return "选中的环境里没有一个是所选参数集适用的，一格也不会跑"
}

func msgJSONWriteError(path string, err error) string {
	return fmt.Sprintf("写入 JSON 报告 %s 失败: %v", path, err)
}

func msgStatusLabel(s engine.Status) string {
	switch s {
	case engine.Pass:
		return "通过"
	case engine.Fail:
		return "失败"
	case engine.Timeout:
		return "超时"
	case engine.Error:
		return "错误"
	case engine.Blocked:
		return "阻止"
	case engine.Skipped:
		return "跳过"
	default:
		return string(s)
	}
}

// ---------------------------------------------------------------------------
// cmdRun implements `buoy run`.
// ---------------------------------------------------------------------------

func cmdRun(args []string, stdout, stderr io.Writer) int {
	// Extract the positional suite path: the first arg that doesn't start
	// with "-". Standard flag stops at the first non-flag arg, so we pull
	// it out before parsing.
	suitePath, flagArgs := extractPositional(args)
	if suitePath == "" {
		fmt.Fprintln(stderr, msgMissingSuiteArg())
		return exitUsageError
	}

	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	cfgPath := fs.String("config", "", "环境配置文件路径（默认是数据目录里的 environments.yaml）")
	envFlag := fs.String("env", "", "环境，写名字或 id（逗号分隔）")
	allFlag := fs.Bool("all", false, "对所有环境执行")
	tagFlag := fs.String("tag", "", "按标签过滤用例（逗号分隔）")
	unlockFlag := fs.String("unlock", "", "允许执行的受保护环境，写名字或 id（逗号分隔，all 表示本次选中的全部）")
	jsonFlag := fs.String("json", "", "JSON 报告输出路径")

	var inputs paramList
	fs.Var(&inputs, "param", "参数（key=value，可重复；盖过参数集里各环境同值的参数；参数集按环境给的值仍然优先）")

	var paramSetFilter paramSetList
	fs.Var(&paramSetFilter, "param-set", "参数集 ID（可重复）")

	if err := fs.Parse(flagArgs); err != nil {
		return exitUsageError
	}

	// Load suite.
	s, err := suite.Load(suitePath)
	if err != nil {
		fmt.Fprintln(stderr, msgSuiteLoad(suitePath, err))
		return exitUsageError
	}

	// Load config + creds.
	cfgFile := configPath(*cfgPath, stderr)
	cfg, code, ok := loadConfig(cfgFile, stderr)
	if !ok {
		return code
	}

	// Parse tags.
	var tags []string
	if *tagFlag != "" {
		tags = strings.Split(*tagFlag, ",")
	}

	// ---------------------------------------------------------------
	// Load param sets from the workspace (same directory as config).
	// ---------------------------------------------------------------
	workDir := filepath.Dir(cfgFile)
	loadedSets, psWarnings, err := paramset.Load(workDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUsageError
	}
	for _, w := range psWarnings {
		fmt.Fprintln(stderr, w)
	}

	// Determine which param sets to use.
	var finalSets []paramset.Set
	useAnonymous := false // true → single anonymous set from --param only

	if len(loadedSets) > 0 {
		if len(paramSetFilter.ids) > 0 {
			finalSets, err = filterParamSets(loadedSets, paramSetFilter.ids)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return exitUsageError
			}
		} else {
			finalSets = loadedSets
		}
		// --param overlays on every param set (CI 临时改一个值).
		finalSets = applyInputOverrides(finalSets, inputs.m)
	} else {
		if len(paramSetFilter.ids) > 0 {
			fmt.Fprintln(stderr, msgParamSetNoFile())
			return exitUsageError
		}
		// No param set file → anonymous set from --param (backward compat).
		finalSets = []paramset.Set{{Params: inputs.m}}
		useAnonymous = true
	}

	// Does the final set contain named (non-anonymous) param sets?
	hasNamed := hasNamedParamSets(finalSets)

	// Build options.
	opts := engine.RunOptions{
		EnvIDs:    parseEnvs(cfg, *envFlag, *allFlag),
		Tags:      tags,
		ParamSets: finalSets,
	}

	// Pre-check case-authoring errors before dialing any broker. 这些是用法
	// 错误（退出 3），不是基础设施故障（退出 2）——规范 §4 的核心价值就是
	// 「分得清 broker 挂了还是业务逻辑变了」，把 YAML 写错塞进「连不上」那
	// 一桶里正好砸掉这个价值。
	cases := s.FilterByTags(tags)
	targets := selectedTargets(cfg, opts.EnvIDs)
	opts.Unlock = parseUnlock(cfg, *unlockFlag, targets)

	// 参数集里多半是拼错的地方：警告，不拦。
	for _, w := range append(paramset.Check(finalSets, cfg.Environments), paramset.CheckKeys(cfg, finalSets, s.Cases)...) {
		fmt.Fprintln(stderr, w)
	}
	for _, c := range cases {
		// 缺必填参数：仅在匿名参数集（纯 --param）时预校验。
		//
		// 有具名参数集时，某个参数集缺一个值不该整轮拒绝启动——引擎会把
		// 那一格标为 Blocked + Note，其余格照常跑完。
		// 预检按环境合并：必填参数可以由环境共用参数给，和引擎同一口径。
		if useAnonymous {
			for _, t := range targets {
				params := make(map[string]string, len(t.Params)+len(inputs.m))
				for k, v := range t.Params {
					params[k] = v
				}
				for k, v := range inputs.m {
					params[k] = v
				}
				if _, err := c.ResolveInputs(params); err != nil {
					fmt.Fprintln(stderr, msgMissingInput(c.ID, err))
					return exitUsageError
				}
			}
		}
		// correlation 模式配 3.1.1 客户端：和缺参数一样，此刻就能知道。协议
		// 跟着这一格选中的客户端走，所以按「参数集 × 环境」逐格看。
		for _, set := range finalSets {
			for _, t := range targets {
				if !set.Applies(t.ID) {
					continue
				}
				protocol := "3.1.1"
				if cl, ok := cfg.Client(paramset.Identify(cfg, t, set).ClientID); ok {
					protocol = cl.Protocol
				}
				if err := engine.ProtocolPrecheck(c, t, protocol); err != nil {
					fmt.Fprintln(stderr, err)
					return exitUsageError
				}
			}
		}
	}

	// 一格都不跑就报绿，是 CI 上最容易被忽略的一种「通过」：参数集只列了
	// 别的环境时就会这样。在拨号之前说清楚，按用法错误退出。
	cells := 0
	for _, set := range finalSets {
		for _, t := range targets {
			if set.Applies(t.ID) {
				cells += len(cases)
			}
		}
	}
	if cells == 0 && len(cases) > 0 && len(targets) > 0 {
		fmt.Fprintln(stderr, msgNothingRan())
		return exitUsageError
	}

	// Execute.
	runner := &engine.Runner{Cfg: cfg, Passwords: &passwords{dir: filepath.Dir(cfgFile)}}
	ctx, stop := newContext()
	defer stop()
	rep := runner.Run(ctx, s, opts)

	// Terminal output.
	targetCount := len(cfg.Environments)
	if len(opts.EnvIDs) > 0 {
		targetCount = len(opts.EnvIDs)
	}
	caseCount := len(s.FilterByTags(tags))
	if hasNamed {
		fmt.Fprintln(stdout, msgRunHeaderWithParamSets(s.Name, targetCount, caseCount, len(finalSets), cells))
	} else {
		fmt.Fprintln(stdout, msgRunHeader(s.Name, targetCount, caseCount))
	}
	fmt.Fprintln(stdout)

	for _, cr := range rep.Cases {
		if hasNamed {
			fmt.Fprintln(stdout, msgCaseResultWithParamSet(cr.EnvDisplay(), cr.CaseID, cr.ParamSetID, cr.Status, cr.Elapsed.Round(1e6).String()))
		} else {
			fmt.Fprintln(stdout, msgCaseResult(cr.EnvDisplay(), cr.CaseID, cr.Status, cr.Elapsed.Round(1e6).String()))
		}
		if cr.Status != engine.Pass {
			// Show step details for non-passing cases.
			for _, step := range cr.Steps {
				if step.Status == engine.Skipped {
					continue
				}
				if step.Status != engine.Pass {
					fmt.Fprintln(stdout, msgStepDetail(step.Name, step.Status, step.Error))
				}
			}
			// Show connection error if present.
			if cr.Connection.Error != "" {
				fmt.Fprintln(stdout, "         "+cr.Connection.Error)
			}
			// Show blocked note.
			if cr.Note != "" {
				fmt.Fprintln(stdout, "         "+cr.Note)
			}
		}
	}

	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, msgSummaryLine(rep.Summary))

	// Attribution (divergence analysis).
	divs := report.Attribute(rep)
	if len(divs) > 0 {
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, msgDivergenceHeader())
		for _, d := range divs {
			if hasNamed && d.ParamSetID != "" {
				fmt.Fprintln(stdout, msgDivergenceLineWithParamSet(d.ParamSetID, d.Summary))
			} else {
				fmt.Fprintln(stdout, msgDivergenceLine(d.Summary))
			}
		}
	}

	// JSON report.
	if *jsonFlag != "" {
		if err := writeJSONReport(*jsonFlag, rep, divs); err != nil {
			fmt.Fprintln(stderr, msgJSONWriteError(*jsonFlag, err))
			return exitUsageError
		}
	}

	return exitCodeFromSummary(rep.Summary)
}

// selectedTargets returns the targets this run will touch. An empty id list
// means all targets; unknown ids are left to the engine, which reports them
// as a named "target not found" result.
func selectedTargets(cfg *config.Config, ids []string) []config.Environment {
	if len(ids) == 0 {
		return cfg.Environments
	}
	var out []config.Environment
	for _, id := range ids {
		if t, ok := cfg.Environment(id); ok {
			out = append(out, t)
		}
	}
	return out
}

// writeJSONReport creates the file, writes the report, and checks Close.
func writeJSONReport(path string, rep engine.RunReport, divs []report.Divergence) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := report.WriteJSON(f, rep, divs); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// exitCodeFromSummary maps a run summary to an exit code.
func exitCodeFromSummary(s engine.Summary) int {
	if s.Errored > 0 || s.Blocked > 0 {
		return exitError
	}
	if s.Failed > 0 || s.TimedOut > 0 {
		return exitFail
	}
	return exitOK
}

// ---------------------------------------------------------------------------
// Param-set helpers
// ---------------------------------------------------------------------------

// filterParamSets returns only the sets whose IDs match the given filter list.
// Returns an error naming any IDs not found in the loaded sets.
func filterParamSets(loaded []paramset.Set, ids []string) ([]paramset.Set, error) {
	byID := make(map[string]paramset.Set, len(loaded))
	for _, s := range loaded {
		byID[s.ID] = s
	}

	var result []paramset.Set
	var missing []string
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue // deduplicate
		}
		seen[id] = true
		if s, ok := byID[id]; ok {
			result = append(result, s)
		} else {
			missing = append(missing, id)
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("%s", msgParamSetNotFound(missing))
	}
	return result, nil
}

// applyInputOverrides returns a copy of each param set with --param values
// overlaid on its shared Params. Per-environment values still win: they are
// the account and device that environment needs, and a single command-line
// value cannot be right for every environment at once.
func applyInputOverrides(sets []paramset.Set, inputs map[string]string) []paramset.Set {
	if len(inputs) == 0 {
		return sets
	}
	out := make([]paramset.Set, len(sets))
	for i, s := range sets {
		params := make(map[string]string, len(s.Params)+len(inputs))
		for k, v := range s.Params {
			params[k] = v
		}
		for k, v := range inputs {
			params[k] = v
		}
		s.Params = params
		out[i] = s
	}
	return out
}

// hasNamedParamSets returns true if any set in the slice has a non-empty ID.
func hasNamedParamSets(sets []paramset.Set) bool {
	for _, s := range sets {
		if s.ID != "" {
			return true
		}
	}
	return false
}
