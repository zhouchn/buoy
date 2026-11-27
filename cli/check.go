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
	return fmt.Sprintf("健康检查: %d 个环境", targetCount)
}

// msgCheckNote says what a health check leaves out of an environment's
// connect params, so it is not mistaken for silently ignoring them.
func msgCheckNote() string {
	return "巡检只连不发：用随机 clientId、clean 会话、不带遗嘱；传输、证书、协议与 v5 连接属性照环境配置"
}

func msgCheckResult(targetID string, status engine.Status, elapsed string) string {
	return fmt.Sprintf("  [%s] %s（%s）", msgStatusLabel(status), targetID, elapsed)
}

func msgCheckError(errMsg string) string {
	return fmt.Sprintf("         %s", errMsg)
}

func msgCheckSummary(total, ok, fail int) string {
	if fail == 0 {
		return fmt.Sprintf("全部 %d 个环境连接正常", total)
	}
	return fmt.Sprintf("%d 个环境连接正常，%d 个失败", ok, fail)
}

// ---------------------------------------------------------------------------
// cmdCheck implements `buoy check`.
// ---------------------------------------------------------------------------

func cmdCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	cfgPath := fs.String("config", "", "环境配置文件路径（默认是数据目录里的 environments.yaml）")
	envFlag := fs.String("env", "", "环境，写名字或 id（逗号分隔）")
	allFlag := fs.Bool("all", false, "检查所有环境")
	credsFlag := fs.String("creds", "", "旧凭据别名的凭证文件路径")

	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "用法: buoy check [--env 名字 | --all] [--config 文件]")
		fmt.Fprintln(fs.Output(), msgCheckNote())
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitUsageError
	}

	cfgFile := configPath(*cfgPath, stderr)
	cfg, credStore, ok := loadConfigAndCreds(cfgFile, *credsFlag, stderr)
	if !ok {
		return exitUsageError
	}

	targetIDs := parseEnvs(cfg, *envFlag, *allFlag)

	runner := &engine.Runner{Cfg: cfg, Creds: credStore, Passwords: passwordsFor(cfgFile)}
	ctx, stop := newContext()
	defer stop()
	results := runner.Check(ctx, targetIDs)

	// Compute target count for header.
	targetCount := len(cfg.Environments)
	if len(targetIDs) > 0 {
		targetCount = len(targetIDs)
	}

	fmt.Fprintln(stdout, msgCheckHeader(targetCount))
	fmt.Fprintln(stdout, msgCheckNote())
	fmt.Fprintln(stdout)

	okCount := 0
	failCount := 0
	for _, cr := range results {
		fmt.Fprintln(stdout, msgCheckResult(envName(cfg, cr.EnvID), cr.Status, cr.Elapsed.Round(1e6).String()))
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
