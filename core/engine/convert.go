package engine

import (
	"errors"
	"fmt"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/vars"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgLegacyCredForConnection(env string) string {
	return fmt.Sprintf("环境 %s 还在用已废弃的凭据别名，先在环境页迁移成用户名和密码，再从它新建连接", env)
}
func msgBadRewriteField(f string) string {
	return fmt.Sprintf("%s 不能改写成参数：只有 clientId、username、will.topic、will.payload 可以", f)
}
func msgRewriteNoWill(f string) string { return fmt.Sprintf("%s：这条连接没有遗嘱", f) }

// PasswordStore is where passwords are kept by key; creds.Passwords is one.
type PasswordStore interface {
	Get(key string) (string, error)
	Set(key, password string, keychainOnly bool) error
}

// ConnectionFromEnv is a connection to poke e by hand as set s would: the
// identity and will rendered for that set (spec §7.11「从环境新建连接」).
// blocked, when not "", is why it cannot be made — a parameter the
// templates read has no value — and then nothing is written.
//
// 新连接的密码从给出用户名的那一层取，存到 ConnPasswordKey(newID)；受保护
// 环境建出的连接也受保护，密码只进钥匙串。
func ConnectionFromEnv(e config.Environment, s paramset.Set, sysenv map[string]string, newID string, pw PasswordStore, clientIDPrefix string) (config.Connection, string, error) {
	who := paramset.Identify(e, s)
	params := overlay(e.Params, s.For(e.ID)) // 与跑用例同一个作用域（runner.go）
	id, blocked := renderConnect(e, who, vars.Scope{Params: params, SysEnv: sysenv})
	if blocked != "" {
		return config.Connection{}, blocked, nil
	}
	if who.Username == "" && id.credRef != "" {
		return config.Connection{}, msgLegacyCredForConnection(e.DisplayName()), nil
	}
	if id.clientID == "" {
		id.clientID = mqttx.NewClientID(clientIDPrefix) // 连接不能是「自动」两个字
	}
	c := config.Connection{
		ID:        newID,
		Name:      e.DisplayName(),
		Protected: e.Protected,
		FromEnv:   e.ID,
		Connect:   dialOptions(e.Connect, id, "", 0).ConnectParams,
	}
	if s.Name != "" {
		c.Name += " · " + s.Name
	}
	if who.Username != "" {
		p, err := pw.Get(who.PasswordKey)
		switch {
		case errors.Is(err, creds.ErrMiss):
		case err != nil:
			return config.Connection{}, "", err
		default:
			if err := pw.Set(paramset.ConnPasswordKey(newID), p, c.Protected); err != nil {
				return config.Connection{}, "", err
			}
		}
	}
	return c, "", nil
}

// Rewrite turns one field of a connection back into a template when it is
// saved as an environment: Template is the field's new text, as the user
// confirmed it (spec §7.11 — 逐项确认，不自动猜).
type Rewrite struct {
	Field    string // clientId, username, will.topic or will.payload
	Template string
}

// EnvFromConnection is c saved as a new environment (spec §7.11「连接存成
// 环境」): rewrites applied, labelled region and stage, its password copied
// to the environment's key — keychain only when protected.
func EnvFromConnection(c config.Connection, name, region, stage string, rewrites []Rewrite, taken func(string) bool, protected bool, pw PasswordStore) (config.Environment, error) {
	p := c.Connect
	if p.Will != nil {
		w := *p.Will
		p.Will = &w
	}
	for _, r := range rewrites {
		switch r.Field {
		case "clientId":
			p.ClientID = r.Template
		case "username":
			p.Username = r.Template
		case "will.topic", "will.payload":
			if p.Will == nil {
				return config.Environment{}, errors.New(msgRewriteNoWill(r.Field))
			}
			if r.Field == "will.topic" {
				p.Will.Topic = r.Template
			} else {
				p.Will.Payload = r.Template
			}
		default:
			return config.Environment{}, errors.New(msgBadRewriteField(r.Field))
		}
	}
	if err := p.Validate(false); err != nil {
		return config.Environment{}, err
	}
	e := config.Environment{ID: config.NewEnvID(taken), Name: name, Protected: protected, Connect: p}
	labels := map[string]string{}
	if region != "" {
		labels["region"] = region
	}
	if stage != "" {
		labels["env"] = stage
	}
	if len(labels) > 0 {
		e.Labels = labels
	}
	if p.Username != "" {
		v, err := pw.Get(paramset.ConnPasswordKey(c.ID))
		switch {
		case errors.Is(err, creds.ErrMiss):
		case err != nil:
			return config.Environment{}, err
		default:
			if err := pw.Set(paramset.EnvPasswordKey(e.ID), v, protected || c.Protected); err != nil { // 来自生产的密码不因换了个不受保护的环境就落进文件
				return config.Environment{}, err
			}
		}
	}
	return e, nil
}
