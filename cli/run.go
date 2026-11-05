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
	return fmt.Sprintf("运行: %s（%d 个目标 × %d 条用例）", suiteName, targetCount, caseCount)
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

func msgRunHeaderWithParamSets(suiteName string, targetCount, caseCount, paramSetCount int) string {
	return fmt.Sprintf("运行: %s（%d 个目标 × %d 条用例 × %d 组参数）", suiteName, targetCount, caseCount, paramSetCount)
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

	cfgPath := fs.String("config", "buoy.yaml", "配置文件路径")
	targetFlag := fs.String("target", "", "目标 ID（逗号分隔）")
	allFlag := fs.Bool("all", false, "对所有目标执行")
	tagFlag := fs.String("tag", "", "按标签过滤用例（逗号分隔）")
	unlockFlag := fs.Bool("unlock", false, "允许在受保护目标上执行")
	jsonFlag := fs.String("json", "", "JSON 报告输出路径")
	credsFlag := fs.String("creds", "", "凭证文件路径")

	var inputs inputList
	fs.Var(&inputs, "input", "用例输入参数（key=value，可重复）")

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
	cfg, credStore, ok := loadConfigAndCreds(*cfgPath, *credsFlag, stderr)
	if !ok {
		return exitUsageError
	}

	// Parse tags.
	var tags []string
	if *tagFlag != "" {
		tags = strings.Split(*tagFlag, ",")
	}

	// ---------------------------------------------------------------
	// Load param sets from the workspace (same directory as config).
	// ---------------------------------------------------------------
	workDir := filepath.Dir(*cfgPath)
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
	useAnonymous := false // true → single anonymous set from --input only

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
		// --input overlays on every param set (CI 临时改一个值).
		finalSets = applyInputOverrides(finalSets, inputs.m)
	} else {
		if len(paramSetFilter.ids) > 0 {
			fmt.Fprintln(stderr, msgParamSetNoFile())
			return exitUsageError
		}
		// No param set file → anonymous set from --input (backward compat).
		finalSets = []paramset.Set{{Values: inputs.m}}
		useAnonymous = true
	}

	// Does the final set contain named (non-anonymous) param sets?
	hasNamed := hasNamedParamSets(finalSets)

	// Build options.
	opts := engine.RunOptions{
		TargetIDs: parseTargets(*targetFlag, *allFlag),
		Tags:      tags,
		ParamSets: finalSets,
		Unlock:    *unlockFlag,
	}

	// Pre-check case-authoring errors before dialing any broker. 这些是用法
	// 错误（退出 3），不是基础设施故障（退出 2）——规范 §4 的核心价值就是
	// 「分得清 broker 挂了还是业务逻辑变了」，把 YAML 写错塞进「连不上」那
	// 一桶里正好砸掉这个价值。
	cases := s.FilterByTags(tags)
	targets := selectedTargets(cfg, opts.TargetIDs)
	for _, c := range cases {
		// 缺必填参数：仅在匿名参数集（纯 --input）时预校验。
		//
		// 有具名参数集时，某个参数集缺一个值不该整轮拒绝启动——引擎会把
		// 那一格标为 Blocked + Note，其余格照常跑完。
		if useAnonymous {
			if _, err := c.ResolveInputs(inputs.m); err != nil {
				fmt.Fprintln(stderr, msgMissingInput(c.ID, err))
				return exitUsageError
			}
		}
		// correlation 模式配 3.1.1 目标：和缺参数一样，此刻就能知道。
		for _, t := range targets {
			if err := engine.ProtocolPrecheck(c, t); err != nil {
				fmt.Fprintln(stderr, err)
				return exitUsageError
			}
		}
	}

	// Execute.
	runner := &engine.Runner{Cfg: cfg, Creds: credStore}
	ctx, stop := newContext()
	defer stop()
	rep := runner.Run(ctx, s, opts)

	// Terminal output.
	targetCount := len(cfg.Targets)
	if len(opts.TargetIDs) > 0 {
		targetCount = len(opts.TargetIDs)
	}
	caseCount := len(s.FilterByTags(tags))
	if hasNamed {
		fmt.Fprintln(stdout, msgRunHeaderWithParamSets(s.Name, targetCount, caseCount, len(finalSets)))
	} else {
		fmt.Fprintln(stdout, msgRunHeader(s.Name, targetCount, caseCount))
	}
	fmt.Fprintln(stdout)

	for _, cr := range rep.Cases {
		if hasNamed {
			fmt.Fprintln(stdout, msgCaseResultWithParamSet(cr.TargetID, cr.CaseID, cr.ParamSetID, cr.Status, cr.Elapsed.Round(1e6).String()))
		} else {
			fmt.Fprintln(stdout, msgCaseResult(cr.TargetID, cr.CaseID, cr.Status, cr.Elapsed.Round(1e6).String()))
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
func selectedTargets(cfg *config.Config, ids []string) []config.Target {
	if len(ids) == 0 {
		return cfg.Targets
	}
	var out []config.Target
	for _, id := range ids {
		if t, ok := cfg.Target(id); ok {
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

// applyInputOverrides returns a copy of each param set with --input values
// merged at the highest priority. This ensures --input overrides both the
// param set's global Values and its per-case Cases entries.
func applyInputOverrides(sets []paramset.Set, inputs map[string]string) []paramset.Set {
	if len(inputs) == 0 {
		return sets
	}
	out := make([]paramset.Set, len(sets))
	for i, s := range sets {
		// Values: original + inputs overlay.
		values := make(map[string]string, len(s.Values)+len(inputs))
		for k, v := range s.Values {
			values[k] = v
		}
		for k, v := range inputs {
			values[k] = v
		}

		// Cases: for each existing entry, overlay inputs.
		cases := make(map[string]map[string]string, len(s.Cases))
		for caseID, overrides := range s.Cases {
			merged := make(map[string]string, len(overrides)+len(inputs))
			for k, v := range overrides {
				merged[k] = v
			}
			for k, v := range inputs {
				merged[k] = v
			}
			cases[caseID] = merged
		}

		out[i] = paramset.Set{
			ID:     s.ID,
			Name:   s.Name,
			Values: values,
			Cases:  cases,
		}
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
