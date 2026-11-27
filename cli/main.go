// Command buoy is the CLI entry point for running MQTT business-link tests.
//
//	buoy run <suite.yaml> [flags]    执行测试用例
//	buoy check [flags]               仅检查 broker 连通性
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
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
  buoy run <suite.yaml> [--config environments.yaml] [--env 名字,名字|--all] [--tag smoke]
                        [--param k=v ...] [--param-set id ...] [--unlock 名字,名字|all]
                        [--json out.json] [--creds path]
  buoy check [--config environments.yaml] [--env 名字,名字|--all] [--creds path]

不给 --config 时读数据目录（$BUOY_DATA_DIR，否则 ~/.config/buoy）里的 environments.yaml，
和桌面版是同一份。`
}

func msgUnknownSubcommand(cmd string) string {
	return fmt.Sprintf("未知子命令: %s", cmd)
}

func msgConfigLoad(path string, err error) string {
	return fmt.Sprintf("加载配置文件 %s 失败: %v", path, err)
}

func msgCwdConfigNotUsed(path string) string {
	return fmt.Sprintf("提示：当前目录的 environments.yaml 没有被使用，读的是 %s；要用当前目录的请加 --config environments.yaml", path)
}

func msgCredsLoad(path string, err error) string {
	return fmt.Sprintf("加载凭证文件 %s 失败: %v", path, err)
}

// ---------------------------------------------------------------------------
// paramList implements flag.Value for repeatable --param k=v flags.
// ---------------------------------------------------------------------------

type paramList struct {
	m map[string]string
}

func (il *paramList) String() string { return "" }

func (il *paramList) Set(val string) error {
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

// configPath is the environments file to load: --config when given, else
// the one in the data directory the desktop app uses too (spec §7.12).
//
// 当前目录有 environments.yaml 时不去猜用哪个——两个都说得通，猜错了跑的就
// 是另一套环境——只说一声现在读的是哪里。
func configPath(given string, stderr io.Writer) string {
	if given != "" {
		return given
	}
	dir, notes := config.OpenDataDir()
	for _, n := range notes {
		fmt.Fprintln(stderr, n)
	}
	path := filepath.Join(dir, config.EnvironmentsFile)
	if cwd, err := filepath.Abs(config.EnvironmentsFile); err == nil {
		if abs, err := filepath.Abs(path); err == nil && abs != cwd {
			if _, err := os.Stat(cwd); err == nil {
				fmt.Fprintln(stderr, msgCwdConfigNotUsed(path))
			}
		}
	}
	return path
}

// passwordsFor is where the passwords that go with the environments file at
// cfgPath are kept: credentials.yaml next to it, and the keychain the
// desktop app writes (spec §7.12).
func passwordsFor(cfgPath string) creds.Passwords {
	return creds.Passwords{
		File:     filepath.Join(filepath.Dir(cfgPath), config.CredentialsFile),
		Keychain: creds.NewKeychainStore(creds.KeychainService),
	}
}

// loadConfigAndCreds loads config and builds the credential chain.
func loadConfigAndCreds(cfgPath, credsPath string, stderr io.Writer) (*config.Config, creds.Store, bool) {
	cfg, err := loadConfig(cfgPath)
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

// loadConfig loads the environments file at path. When that file does not
// exist but its directory still has the old targets.yaml, the error says the
// file was renamed rather than just "not found".
func loadConfig(path string) (*config.Config, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if _, lerr := config.LoadDir(filepath.Dir(path)); errors.Is(lerr, config.ErrLegacyTargetsFile) {
			return nil, lerr
		}
	}
	return config.Load(path)
}

// parseEnvs turns --env, a comma-separated list of environments by name or
// ID, into their IDs. Returns nil (meaning all environments) when the string
// is empty or --all is set. A name it does not know is passed on as it is,
// for the engine to report as not found.
//
// 环境 id 是随机串，人只记得名字，所以名字和 id 都认（config.Lookup）。
func parseEnvs(cfg *config.Config, envFlag string, allFlag bool) []string {
	if allFlag || envFlag == "" {
		return nil
	}
	return envIDs(cfg, strings.Split(envFlag, ","))
}

// envIDs maps environments named by name or ID to their IDs.
func envIDs(cfg *config.Config, refs []string) []string {
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = ref
		if e, ok := cfg.Lookup(ref); ok {
			out[i] = e.ID
		}
	}
	return out
}

// envName is the name of environment id, for what the CLI prints.
func envName(cfg *config.Config, id string) string {
	if e, ok := cfg.Environment(id); ok {
		return e.DisplayName()
	}
	return id
}

// parseUnlock turns --unlock into the environment IDs the run may touch even
// though they are protected. "all" means every environment the run selects —
// selected, the ones this run will touch; never more than that.
func parseUnlock(cfg *config.Config, flagVal string, selected []config.Environment) []string {
	if flagVal == "" {
		return nil
	}
	if flagVal == "all" {
		ids := make([]string, len(selected))
		for i, e := range selected {
			ids[i] = e.ID
		}
		return ids
	}
	return envIDs(cfg, strings.Split(flagVal, ","))
}

// newContext returns a context cancelled on Ctrl-C, plus its stop function.
//
// 没有这个处理，Ctrl-C 会直接杀掉进程，已经跑完的那些环境的结果就全丢了。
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
// `--param sn=SN123`) won't be mistaken because it's attached with "=".
// However, if the positional arg appears after a flag's separate value
// (e.g. `buoy run --param sn=SN123 suite.yaml`), this still works because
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
