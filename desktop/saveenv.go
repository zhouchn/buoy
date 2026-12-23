package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgSaveAsEnv() string { return "存成环境" }
func msgSaveAsEnvHint() string {
	return "新环境连同一个接入点、默认用同一个客户端；地址和身份改在连接信息页，两边一起变"
}
func msgSaveEnvDo() string { return "保存环境" }

// ---------------------------------------------------------------------------
// 工作台 → 矩阵（主界面改版 spec §6.2、§7）：一条不是从环境来的连接存成新
// 环境。连接本来就只是「客户端 @ 接入点」，环境也一样：只要起个名字。原来
// 要逐项决定身份、遗嘱改不改写成模板（spec §7.11），那是因为连接自己带着一
// 份身份；现在身份在客户端上。
// ---------------------------------------------------------------------------

// saveEnvDraft is the 存成环境 panel of a session.
type saveEnvDraft struct {
	open bool
	name string
	err  string
}

// startSaveAsEnv opens the panel, the name a free one after the
// connection's.
func (a *app) startSaveAsEnv(s *connSession) {
	s.parts = partNames{}
	s.saveEnv = saveEnvDraft{open: true, name: a.freeEnvName(connName(s.form.Name, a.connTitleOf(s.liveForm)))}
}

// commitSaveAsEnv saves s as a new environment — its endpoint and its client
// as the only one (none when anonymous), nothing else — then shows it in
// the matrix's drawer. What was typed becomes entries in the same write:
// nothing is saved when it errors.
//
// 存的是连过的那份（liveForm），和保存连接一样：断开后改到一半的表单还没连过，
// 不知道通不通，留在表单上。
func (a *app) commitSaveAsEnv(s *connSession) error {
	d := &s.saveEnv
	fail := func(err error) error { d.err = err.Error(); return err }
	cfg, refs, err := a.buildParts(s.liveForm, s.parts)
	if err != nil {
		return fail(err)
	}
	if cfg == a.lib.Cfg {
		cfg = cfg.Clone()
	}
	if err := cfg.CheckEnvName(d.name, ""); err != nil {
		return fail(err)
	}
	ed := envDraft{name: d.name, endpoint: refs.Endpoint}
	if refs.Client != "" {
		ed.clients = []string{refs.Client}
	}
	e, err := ed.apply(config.Environment{})
	if err != nil {
		return fail(err)
	}
	e.ID = config.NewEnvID(func(id string) bool { _, ok := cfg.Environment(id); return ok })
	cfg.Environments = append(cfg.Environments, e)
	if err := a.storeParts(s, s.liveForm, cfg, refs); err != nil {
		return fail(err)
	}
	s.saveEnv = saveEnvDraft{}
	a.section = "reports"
	a.requestDrawer(e.ID)
	return nil
}

// saveEnvButton is the 存成环境 button of a connection that was up: 没连过的
// 表单上不给，还不知道通不通。For a session with an endpoint and
// not an environment's as it is.
func (a *app) saveEnvButton(c *ui.Context, s *connSession) {
	if (s.fromEnv != "" && !a.partsEdited(s.liveForm)) || !a.hasEndpoint(s.liveForm) || s.saveEnv.open || !a.envsWritable() {
		return
	}
	if widget.Button(c.Key("mk-save-env"), a.t(), msgSaveAsEnv()).Tooltip(msgSaveAsEnvHint()).Clicked() {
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
	a.card(c, ui.Column(c).Gap(8).Padding(12, 14).MaxWidth(connFormW)).Children(func() {
		ui.Text(c, msgSaveAsEnv()).FontSize(a.t().Text.Title).Bold()
		ui.Text(c, msgSaveAsEnvHint()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
		a.connRow(c, msgEnvName(), func() {
			widget.TextInput(c.Key("se-name"), a.t(), &d.name).Grow(1).MinWidth(0).Label(msgEnvName())
		})
		a.partNameRows(c, "se", s.liveForm, &s.parts)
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
