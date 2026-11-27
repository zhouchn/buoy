package main

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgSaveAsEnv() string      { return "存成环境" }
func msgRegionRequired() string { return "要填区域：新环境放在矩阵的哪一组" }
func msgRewriteHint() string    { return "可改写成 {{params.x}}，各参数集按环境给值" }
func msgSaveEnvDo() string      { return "保存环境" }

// ---------------------------------------------------------------------------
// 工作台 → 矩阵（主界面改版 spec §6.2、§7）：一条不是从环境来的连接存成新
// 环境。身份与遗嘱四项由人逐项决定改不改写成模板（spec §7.11：不自动猜）。
// ---------------------------------------------------------------------------

// saveEnvDraft is the 存成环境 panel of a session.
type saveEnvDraft struct {
	open                                       bool
	name, region, stage                        string
	protected                                  bool
	clientID, username, willTopic, willPayload string
	err                                        string
}

// startSaveAsEnv opens the panel, the four rewritable fields holding what
// the connection has now.
func (a *app) startSaveAsEnv(s *connSession) {
	name := s.form.Name
	if name == "" {
		name = s.form.host
	}
	s.saveEnv = saveEnvDraft{open: true, name: name, protected: s.form.Protected,
		clientID: s.form.clientID, username: s.form.username,
		willTopic: s.form.willTopic, willPayload: s.form.willPayload}
}

// sessionPasswords hands EnvFromConnection the session's password — typed
// in it, or the one kept for the saved connection — and keeps what it
// writes until the environment itself is saved.
type sessionPasswords struct {
	typed string
	real  interface {
		Get(key string) (string, error)
	}
	mem memPasswords
}

func (p *sessionPasswords) Get(key string) (string, error) {
	if p.typed != "" {
		return p.typed, nil
	}
	return p.real.Get(key)
}

func (p *sessionPasswords) Set(key, pw string, keychainOnly bool) error {
	return p.mem.Set(key, pw, keychainOnly)
}

// commitSaveAsEnv saves s's connection as a new environment, then shows it
// in the matrix's drawer. Nothing is saved when it errors — except a failed
// password write, which comes after the environment is saved: then the
// drawer opens on it with the reason on its password field.
func (a *app) commitSaveAsEnv(s *connSession) error {
	d := &s.saveEnv
	fail := func(err error) error { d.err = err.Error(); return err }
	if strings.TrimSpace(d.region) == "" {
		return fail(errors.New(msgRegionRequired()))
	}
	conn, _, err := s.form.connection()
	if err != nil {
		return fail(err)
	}
	conn.ID = s.id
	var rewrites []engine.Rewrite
	for _, f := range []struct{ field, now, typed string }{
		{"clientId", s.form.clientID, d.clientID},
		{"username", s.form.username, d.username},
		{"will.topic", s.form.willTopic, d.willTopic},
		{"will.payload", s.form.willPayload, d.willPayload},
	} {
		if strings.TrimSpace(f.typed) != strings.TrimSpace(f.now) {
			rewrites = append(rewrites, engine.Rewrite{Field: f.field, Template: strings.TrimSpace(f.typed)})
		}
	}
	name := strings.TrimSpace(d.name)
	if err := a.lib.Cfg.CheckEnvName(name, ""); err != nil {
		return fail(err)
	}
	pw := &sessionPasswords{typed: s.pass, real: a.passwords()}
	taken := func(id string) bool { _, ok := a.lib.Cfg.Environment(id); return ok }
	e, err := engine.EnvFromConnection(conn, name, strings.TrimSpace(d.region), strings.TrimSpace(d.stage),
		rewrites, taken, d.protected, pw)
	if err != nil {
		return fail(err)
	}
	cfg := a.lib.Cfg.Clone()
	cfg.Environments = append(cfg.Environments, e)
	if err := a.saveEnvs(cfg); err != nil {
		return fail(err)
	}
	// 环境存好了才写密码：存不成就不留一把孤零零的密码。
	// keychainOnly 照 EnvFromConnection 说的来：受保护的连接存成不受保护的
	// 环境，密码也只进钥匙串。
	//
	// 密码写不成时环境已经在了：面板再说「失败」，人重点一次只会撞名。照样
	// 去抽屉，原因落在抽屉的密码框上，在那里重输。
	key := paramset.EnvPasswordKey(e.ID)
	var pwErr error
	if v, ok := pw.mem.got[key]; ok {
		pwErr = a.setPassword(key, v, pw.mem.keychainOnly[key])
	}
	s.saveEnv = saveEnvDraft{}
	a.section = "reports"
	if pwErr == nil {
		a.requestDrawer(e.ID)
		return nil
	}
	// 原因跟着换过去的那一刻写（同 requestDrawerNote）：抽屉若要先问「放弃
	// 修改？」，不能写到正开着的那个环境上，更不能先把它的改动盖掉（review I2）。
	msg := msgEnvSavedPasswordFailed(pwErr)
	a.switchDrawer(func() {
		a.drawerEnv = e.ID
		a.envEdit = envEditing{id: e.ID, draft: draftOf(e), orig: draftOf(e), err: msg, errField: "password"}
	})
	return pwErr
}

// saveEnvButton is the 存成环境 button, for a session not made from an
// environment.
func (a *app) saveEnvButton(c *ui.Context, s *connSession) {
	if s.form.FromEnv != "" || s.saveEnv.open || !a.envsWritable() {
		return
	}
	if widget.Button(c.Key("mk-save-env"), a.t(), msgSaveAsEnv()).Clicked() {
		a.startSaveAsEnv(s)
	}
}

// saveEnvPanel is the open 存成环境 panel.
func (a *app) saveEnvPanel(c *ui.Context, s *connSession) {
	d := &s.saveEnv
	if !d.open {
		return
	}
	t := c.Theme()
	a.card(c, ui.Column(c).Gap(8).Padding(10).MaxWidth(560)).Children(func() {
		ui.Text(c, msgSaveAsEnv()).FontSize(a.t().Text.Title).Bold()
		a.connRow(c, msgEnvName(), func() { widget.TextInput(c.Key("se-name"), a.t(), &d.name).Grow(1).MinWidth(0).Label(msgEnvName()) })
		a.connRow(c, msgEnvRegion(), func() {
			widget.TextInput(c.Key("se-region"), a.t(), &d.region).Grow(1).MinWidth(0).Placeholder(msgRequired()).Label(msgEnvRegion())
			ui.Text(c, msgEnvStage()).TextColor(t.TextMuted)
			widget.TextInput(c.Key("se-stage"), a.t(), &d.stage).Grow(1).MinWidth(0).Label(msgEnvStage())
		})
		a.connRow(c, msgEnvProtected(), func() { ui.Checkbox(c.Key("se-protected"), &d.protected, msgProtectedHint()) })
		ui.Text(c, msgRewriteHint()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		for _, f := range []struct {
			key, label string
			v          *string
		}{
			{"se-cid", msgEnvClientID(), &d.clientID},
			{"se-user", msgEnvUsername(), &d.username},
			{"se-will-topic", "遗嘱主题", &d.willTopic},
			{"se-will-body", "遗嘱内容", &d.willPayload},
		} {
			a.connRow(c, f.label, func() { widget.TextInput(c.Key(f.key), a.t(), f.v).Grow(1).MinWidth(0).Label(f.label) })
		}
		if d.err != "" {
			ui.Text(c, d.err).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
		ui.Row(c).Gap(8).Children(func() {
			if widget.PrimaryButton(c.Key("se-do"), a.t(), msgSaveEnvDo()).Clicked() {
				_ = a.commitSaveAsEnv(s)
			}
			if widget.Button(c.Key("se-cancel"), a.t(), msgCancelNewEnv()).Clicked() {
				s.saveEnv = saveEnvDraft{}
			}
		})
	})
}
