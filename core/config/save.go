package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/fsutil"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgSaveFailed(err error) string { return fmt.Sprintf("保存环境失败: %v", err) }
func msgEnvNameRequired() string     { return "环境要有个名字" }

// ---------------------------------------------------------------------------
// Saving
// ---------------------------------------------------------------------------

// CheckEnvName says why name cannot be the name of environment except (""
// for a new one) next to cfg's, or nil when it can: people tell environments
// apart by name only, so it must be there and be no other's.
func (c *Config) CheckEnvName(name, except string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New(msgEnvNameRequired())
	}
	for _, e := range c.Environments {
		if e.ID != except && e.DisplayName() == name {
			return errors.New(msgDuplicateEnvName(name))
		}
	}
	return nil
}

// Clone is a copy of c whose environment and topic format slices can be
// changed without touching c. 运行在开始时拿走了 *Config：界面改环境时换一份新的，不改它
// 手里那份。
func (c *Config) Clone() *Config {
	out := *c
	out.Endpoints = append([]Endpoint(nil), c.Endpoints...)
	out.Clients = append([]Client(nil), c.Clients...)
	out.Environments = append([]Environment(nil), c.Environments...)
	out.TopicFormats = append([]TopicFormat(nil), c.TopicFormats...)
	return &out
}

// Save validates cfg and writes it to dir/ConfigFile whole, in one atomic
// write: endpoints, clients and environments are never half-saved. Nothing in
// the file is kept but cfg, so a file that is no longer what cfg came from
// (cfg.Source) is left alone, with an error; cfg.Source follows the write.
//
// 先写同目录下的临时文件再改名：写到一半崩了，原来的文件还是完整的。
func Save(dir string, cfg *Config) error {
	if err := validate(cfg); err != nil {
		return err
	}
	data, err := goyaml.Marshal(cfg)
	if err != nil {
		return errors.New(msgSaveFailed(err))
	}
	err = fsutil.Replace(filepath.Join(dir, ConfigFile), cfg.Source, data, 0o600)
	if changed := (*fsutil.ChangedError)(nil); errors.As(err, &changed) {
		return err
	}
	if err != nil {
		return errors.New(msgSaveFailed(err))
	}
	cfg.Source = data
	return nil
}
