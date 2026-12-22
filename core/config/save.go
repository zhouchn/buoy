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

// Save validates cfg and writes its endpoints, clients and environments to
// dir, replacing each file whole — endpoints first, so that every file on
// disk only names what an earlier one already has. The file is the app's storage, not something people edit, so
// nothing in it is kept but cfg.
//
// 先写同目录下的临时文件再改名：写到一半崩了，原来的文件还是完整的。
func Save(dir string, cfg *Config) error {
	if err := validate(cfg); err != nil {
		return err
	}
	if err := SaveEndpoints(dir, cfg.Endpoints); err != nil {
		return err
	}
	if err := SaveClients(dir, cfg.Clients, cfg.Endpoints); err != nil {
		return err
	}
	data, err := goyaml.Marshal(cfg)
	if err != nil {
		return errors.New(msgSaveFailed(err))
	}
	if err := fsutil.WriteAtomic(filepath.Join(dir, EnvironmentsFile), data, 0o644); err != nil {
		return errors.New(msgSaveFailed(err))
	}
	return nil
}
