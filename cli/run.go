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

func msgCaseResultWithClient(env, caseID, client string, status engine.Status, elapsed string) string {
	return fmt.Sprintf("  [%s] %s / %s / %s（%s）", msgStatusLabel(status), env, caseID, client, elapsed)
}

// msgDivergenceLineWithClient marks a conclusion with who it holds for: a
// role, or a client.
func msgDivergenceLineWithClient(who, summary string) string {
	return fmt.Sprintf("  ⚠ [%s] %s", who, summary)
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

	cfgPath := fs.String("config", "", "配置文件路径（默认是数据目录里的 buoy.yaml）")
	envFlag := fs.String("env", "", "环境，写名字或 id（逗号分隔）")
	allFlag := fs.Bool("all", false, "对所有环境执行")
	tagFlag := fs.String("tag", "", "按标签过滤用例（逗号分隔）")
	unlockFlag := fs.String("unlock", "", "允许执行的受保护环境，写名字或 id（逗号分隔，all 表示本次选中的全部）")
	jsonFlag := fs.String("json", "", "JSON 报告输出路径")

	var inputs paramList
	fs.Var(&inputs, "param", "参数（key=value，可重复；盖过环境和客户端里同名的参数）")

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

	// --param 是这一轮临时改的值：盖在环境和客户端的参数上（只改内存里这份）。
	overrideParams(cfg, inputs.m)

	opts := engine.RunOptions{
		EnvIDs: parseEnvs(cfg, *envFlag, *allFlag),
		Tags:   tags,
	}

	// Pre-check case-authoring errors before dialing any broker. 这些是用法
	// 错误（退出 3），不是基础设施故障（退出 2）——规范 §4 的核心价值就是
	// 「分得清 broker 挂了还是业务逻辑变了」，把 YAML 写错塞进「连不上」那
	// 一桶里正好砸掉这个价值。缺必填参数不在此列：那只是某一格没给值，引擎
	// 把那一格标成阻止，其余格照跑。
	cases := s.FilterByTags(tags)
	targets := selectedTargets(cfg, opts.EnvIDs)
	opts.Unlock = parseUnlock(cfg, *unlockFlag, targets)
	multi := false
	for _, t := range targets {
		multi = multi || len(t.Clients) > 1
	}
	for _, c := range cases {
		// correlation 模式配 3.1.1 客户端：此刻就能知道。协议跟着客户端走，
		// 所以逐个客户端看。
		for _, t := range targets {
			for _, protocol := range envProtocols(cfg, t) {
				if err := engine.ProtocolPrecheck(c, t, protocol); err != nil {
					fmt.Fprintln(stderr, err)
					return exitUsageError
				}
			}
		}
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
	fmt.Fprintln(stdout, msgRunHeader(s.Name, targetCount, len(cases)))
	fmt.Fprintln(stdout)

	for _, cr := range rep.Cases {
		if multi && cr.ClientName != "" {
			fmt.Fprintln(stdout, msgCaseResultWithClient(cr.EnvDisplay(), cr.CaseID, cr.ClientName, cr.Status, cr.Elapsed.Round(1e6).String()))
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
			if d.Role != "" {
				fmt.Fprintln(stdout, msgDivergenceLineWithClient(d.Role, d.Summary))
			} else if multi && d.Client != "" {
				fmt.Fprintln(stdout, msgDivergenceLineWithClient(clientName(cfg, d.Client), d.Summary))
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

// overrideParams puts params over every environment's and client's own.
func overrideParams(cfg *config.Config, params map[string]string) {
	if len(params) == 0 {
		return
	}
	over := func(m map[string]string) map[string]string {
		out := make(map[string]string, len(m)+len(params))
		for k, v := range m {
			out[k] = v
		}
		for k, v := range params {
			out[k] = v
		}
		return out
	}
	for i := range cfg.Environments {
		cfg.Environments[i].Params = over(cfg.Environments[i].Params)
	}
	for i := range cfg.Clients {
		cfg.Clients[i].Params = over(cfg.Clients[i].Params)
	}
}

// envProtocols are the protocols t is run with: each client's, or 3.1.1
// for the anonymous run.
func envProtocols(cfg *config.Config, t config.Environment) []string {
	if len(t.Clients) == 0 {
		return []string{"3.1.1"}
	}
	var out []string
	for _, id := range t.Clients {
		if cl, ok := cfg.Client(id); ok {
			out = append(out, cl.Protocol)
		}
	}
	return out
}

// clientName is client id's display name.
func clientName(cfg *config.Config, id string) string {
	if cl, ok := cfg.Client(id); ok {
		return cl.DisplayName()
	}
	return id
}
