// Command buoy is the CLI entry point for running MQTT business-link tests.
//
//	buoy run <suite.yaml> [flags]    执行测试用例
//	buoy check [flags]               仅检查 broker 连通性
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
)

// ---------------------------------------------------------------------------
// Exit codes
// ---------------------------------------------------------------------------

const (
	exitOK         = 0 // 全部通过
	exitFail       = 1 // 有失败或超时
	exitError      = 2 // 有连接层错误或被阻止
	exitUsageError = 3 // 用法/加载错误
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgUsage() string {
	return `用法:
  buoy run <suite.yaml> [--config buoy.yaml] [--target id,id|--all] [--tag smoke]
                        [--input k=v ...] [--param-set id ...] [--unlock]
                        [--json out.json] [--creds path]
  buoy check [--config buoy.yaml] [--target id,id|--all] [--creds path]`
}

func msgUnknownSubcommand(cmd string) string {
	return fmt.Sprintf("未知子命令: %s", cmd)
}

func msgConfigLoad(path string, err error) string {
	return fmt.Sprintf("加载配置文件 %s 失败: %v", path, err)
}

func msgCredsLoad(path string, err error) string {
	return fmt.Sprintf("加载凭证文件 %s 失败: %v", path, err)
}

// ---------------------------------------------------------------------------
// inputList implements flag.Value for repeatable --input k=v flags.
// ---------------------------------------------------------------------------

type inputList struct {
	m map[string]string
}

func (il *inputList) String() string { return "" }

func (il *inputList) Set(val string) error {
	k, v, ok := strings.Cut(val, "=")
	if !ok {
		return fmt.Errorf("格式错误: %q（应为 key=value）", val)
	}
	if il.m == nil {
		il.m = make(map[string]string)
	}
	il.m[k] = v
	return nil
}

// ---------------------------------------------------------------------------
// paramSetList implements flag.Value for repeatable --param-set flags.
// ---------------------------------------------------------------------------

type paramSetList struct {
	ids []string
}

func (pl *paramSetList) String() string { return "" }

func (pl *paramSetList) Set(val string) error {
	pl.ids = append(pl.ids, val)
	return nil
}

// ---------------------------------------------------------------------------
// run is the testable entry point. main() only calls os.Exit(run(...)).
// ---------------------------------------------------------------------------

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, msgUsage())
		return exitUsageError
	}

	subcmd := args[0]
	switch subcmd {
	case "run":
		return cmdRun(args[1:], stdout, stderr)
	case "check":
		return cmdCheck(args[1:], stdout, stderr)
	default:
		fmt.Fprintln(stderr, msgUnknownSubcommand(subcmd))
		fmt.Fprintln(stderr, msgUsage())
		return exitUsageError
	}
}

// loadConfigAndCreds loads config and builds the credential chain.
func loadConfigAndCreds(cfgPath, credsPath string, stderr io.Writer) (*config.Config, creds.Store, bool) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintln(stderr, msgConfigLoad(cfgPath, err))
		return nil, nil, false
	}

	chain := creds.Chain{creds.NewEnvStore("BUOY_CRED")}
	if credsPath != "" {
		fs, err := creds.NewFileStore(credsPath)
		if err != nil {
			fmt.Fprintln(stderr, msgCredsLoad(credsPath, err))
			return nil, nil, false
		}
		chain = append(chain, fs)
	}

	return cfg, chain, true
}

// parseTargets splits a comma-separated target string into a slice.
// Returns nil (meaning all targets) when the string is empty or --all is set.
func parseTargets(targetFlag string, allFlag bool) []string {
	if allFlag || targetFlag == "" {
		return nil
	}
	return strings.Split(targetFlag, ",")
}

// newContext returns a context cancelled on Ctrl-C, plus its stop function.
//
// 没有这个处理，Ctrl-C 会直接杀掉进程，已经跑完的那些目标的结果就全丢了。
// 取消后 Run 会收束并照常打印报告——这正是「等了半天不知道卡在哪」时用户
// 最需要的东西。
func newContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// extractPositional removes the first non-flag argument from args and returns
// it separately. This allows `buoy run <suite.yaml> --flag ...` to work with
// the standard flag package, which stops parsing at the first non-flag arg.
//
// Limitation: a flag value that doesn't start with "-" (e.g. the "SN123" in
// `--input sn=SN123`) won't be mistaken because it's attached with "=".
// However, if the positional arg appears after a flag's separate value
// (e.g. `buoy run --input sn=SN123 suite.yaml`), this still works because
// "sn=SN123" starts with a letter, not "-", and would be picked as the
// positional — producing a confusing "file not found: sn=SN123" error.
// The documented usage puts the suite path first, which avoids this.
func extractPositional(args []string) (positional string, rest []string) {
	found := false
	for _, a := range args {
		if !found && !strings.HasPrefix(a, "-") {
			positional = a
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return positional, rest
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
