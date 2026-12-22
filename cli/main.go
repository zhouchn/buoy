// Command buoy is the CLI entry point for running MQTT business-link tests.
//
//	buoy run <suite.yaml> [flags]    执行测试用例
//	buoy check [flags]               仅检查 broker 连通性
//	buoy migrate [flags]             旧格式数据目录一次性转换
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
	"sync"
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
                        [--json out.json]
  buoy check [--config environments.yaml] [--env 名字,名字|--all]
  buoy migrate [--config environments.yaml] [--creds path]   把旧格式的数据目录转成接入点与客户端

不给 --config 时读数据目录（$BUOY_DATA_DIR，否则 ~/.config/buoy）里的 environments.yaml，
和桌面版是同一份。`
}

func msgUnknownSubcommand(cmd string) string {
	return fmt.Sprintf("未知子命令: %s", cmd)
}

func msgConfigLoad(path string, err error) string {
	return fmt.Sprintf("加载配置文件 %s 失败: %v", path, err)
}

func msgConfigNotEnvironments(path string) string {
	return fmt.Sprintf("--config 要指向数据目录里的 environments.yaml（接入点、客户端在它旁边），给的是 %s", path)
}

func msgCwdConfigNotUsed(path string) string {
	return fmt.Sprintf("提示：当前目录的 environments.yaml 没有被使用，读的是 %s；要用当前目录的请加 --config environments.yaml", path)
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
	case "migrate":
		return cmdMigrate(args[1:], stdout, stderr)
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

// needsMigrationMsg is what every command but migrate says about a data
// directory still in the old shape.
func msgNeedsMigration() string {
	return "数据目录还是旧格式：用桌面端打开一次，或运行 buoy migrate"
}

// passwords gives clients' passwords: BUOY_PASSWORD_<客户端 id> first (CI has
// no master key), then the sealed value in clients.yaml, opened with this
// installation's master key. The key is read only when a sealed password is
// needed, so a run that has every password in the environment never touches
// the keychain.
//
// 每个环境一个协程同时来要：读主密钥只做一次（sync.Once），不然会并发去
// 读钥匙串、甚至各自生成一把（review I4）。
type passwords struct {
	dir  string
	once sync.Once
	key  creds.MasterKey
	err  error
}

func (p *passwords) Get(c config.Client) (string, error) {
	if v, ok := os.LookupEnv(creds.PasswordEnvName(c.ID)); ok {
		return v, nil
	}
	if c.Password == "" {
		return creds.ClientPasswords{}.Get(c)
	}
	p.once.Do(func() { p.key, _, p.err = loadMasterKey(p.dir) })
	if p.err != nil {
		return "", p.err
	}
	return creds.ClientPasswords{Key: p.key}.Get(c)
}

// loadConfig loads the data directory the environments file at cfgPath is
// in. One in the old shape is exit code 2 with what to do about it.
func loadConfig(cfgPath string, stderr io.Writer) (*config.Config, int, bool) {
	if filepath.Base(cfgPath) != config.EnvironmentsFile {
		fmt.Fprintln(stderr, msgConfigNotEnvironments(cfgPath))
		return nil, exitUsageError, false
	}
	cfg, err := config.LoadDir(filepath.Dir(cfgPath))
	switch {
	case errors.Is(err, config.ErrNeedsMigration):
		fmt.Fprintln(stderr, msgNeedsMigration())
		return nil, exitError, false
	case err != nil:
		fmt.Fprintln(stderr, msgConfigLoad(cfgPath, err))
		return nil, exitUsageError, false
	}
	return cfg, exitOK, true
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
