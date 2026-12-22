package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/migrate"
)

func msgMigrateFailed(err error) string { return fmt.Sprintf("转换失败: %v", err) }
func msgMasterKey(err error) string     { return fmt.Sprintf("读取主密钥失败: %v", err) }

// loadMasterKey and keychain are this installation's; tests replace them to
// stay off the login keychain.
var (
	loadMasterKey = creds.LoadOrCreateMasterKey
	keychain      = func() creds.Store { return creds.NewKeychainStore(creds.KeychainService) }
)

// cmdMigrate converts the data directory from the old shape and prints the
// report.
func cmdMigrate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "环境配置文件路径（默认是数据目录里的 environments.yaml）")
	credsFlag := fs.String("creds", "", "旧凭据别名的凭证文件路径（以前给 run/check 的 --creds）")
	if err := fs.Parse(args); err != nil {
		return exitUsageError
	}
	path := configPath(*cfgPath, stderr)
	if filepath.Base(path) != config.EnvironmentsFile {
		fmt.Fprintln(stderr, msgConfigNotEnvironments(path))
		return exitUsageError
	}
	dir := filepath.Dir(path)
	key, _, err := loadMasterKey(dir)
	if err != nil {
		fmt.Fprintln(stderr, msgMasterKey(err))
		return exitError
	}
	rep, err := migrate.Run(dir, key, migrate.Sources{
		Keychain:  keychain(),
		AliasFile: *credsFlag,
	})
	if err != nil {
		fmt.Fprintln(stderr, msgMigrateFailed(err))
		return exitError
	}
	fmt.Fprint(stdout, rep.Text())
	return exitOK
}
