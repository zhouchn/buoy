package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/morn/buoy/core/engine"
)

// ---------------------------------------------------------------------------
// User-facing message templates for `buoy check`
// ---------------------------------------------------------------------------

func msgCheckHeader(targetCount int) string {
	return fmt.Sprintf("健康检查: %d 个目标", targetCount)
}

func msgCheckResult(targetID string, status engine.Status, elapsed string) string {
	return fmt.Sprintf("  [%s] %s（%s）", msgStatusLabel(status), targetID, elapsed)
}

func msgCheckError(errMsg string) string {
	return fmt.Sprintf("         %s", errMsg)
}

func msgCheckSummary(total, ok, fail int) string {
	if fail == 0 {
		return fmt.Sprintf("全部 %d 个目标连接正常", total)
	}
	return fmt.Sprintf("%d 个目标连接正常，%d 个失败", ok, fail)
}

// ---------------------------------------------------------------------------
// cmdCheck implements `buoy check`.
// ---------------------------------------------------------------------------

func cmdCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	cfgPath := fs.String("config", "buoy.yaml", "配置文件路径")
	targetFlag := fs.String("target", "", "目标 ID（逗号分隔）")
	allFlag := fs.Bool("all", false, "检查所有目标")
	credsFlag := fs.String("creds", "", "凭证文件路径")

	if err := fs.Parse(args); err != nil {
		return exitUsageError
	}

	cfg, credStore, ok := loadConfigAndCreds(*cfgPath, *credsFlag, stderr)
	if !ok {
		return exitUsageError
	}

	targetIDs := parseTargets(*targetFlag, *allFlag)

	runner := &engine.Runner{Cfg: cfg, Creds: credStore}
	ctx, stop := newContext()
	defer stop()
	results := runner.Check(ctx, targetIDs)

	// Compute target count for header.
	targetCount := len(cfg.Targets)
	if len(targetIDs) > 0 {
		targetCount = len(targetIDs)
	}

	fmt.Fprintln(stdout, msgCheckHeader(targetCount))
	fmt.Fprintln(stdout)

	okCount := 0
	failCount := 0
	for _, cr := range results {
		fmt.Fprintln(stdout, msgCheckResult(cr.TargetID, cr.Status, cr.Elapsed.Round(1e6).String()))
		if cr.Status == engine.Pass {
			okCount++
		} else {
			failCount++
			if cr.Error != "" {
				fmt.Fprintln(stdout, msgCheckError(cr.Error))
			}
		}
	}

	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, msgCheckSummary(okCount+failCount, okCount, failCount))

	if failCount > 0 {
		return exitError
	}
	return exitOK
}
