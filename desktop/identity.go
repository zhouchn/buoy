package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// 参数集表格最上面的一行：客户端
//
// 原来是 Client ID、用户名、密码三行，各自按层合并，密码跟着用户名走。三样
// 拆开分层，就会出现「A 层的用户名配 B 层的密码」。现在身份是一个客户端（连接
// 信息页里定义），整个按层取：环境默认 → 参数集所有环境 → 参数集按环境。和参
// 数一样，横跨的一格是「所有环境」那一层，一列一格是按环境点名，悬停时切换。
// 每一格是一个下拉，只列允许这个环境接入点的客户端。
// ---------------------------------------------------------------------------

func msgClientRowLabel() string { return "客户端" }
func msgClientRowHint() string {
	return "连 broker 用哪个客户端（连接信息页里定义）。三层都没给就匿名连接、自动生成 Client ID"
}
func msgFromAllEnvs() string   { return "所有环境" }
func msgAnonymousCell() string { return "匿名" }
func msgNoSetClient() string   { return "不指定（用下一层的）" }
func msgPasswordLabel() string { return "密码" }
func msgPickClient(env string) string {
	if env == "" {
		return "所有环境的客户端"
	}
	return env + " 的客户端"
}
func msgProtectedSkipsShared(envs []string) string {
	return "受保护环境 " + strings.Join(envs, "、") + " 不用这一格：生产身份要按环境点名给"
}
func msgClientsDiffer() string {
	return "各环境点名的客户端不一样，合并不了：先把它们改成一样"
}

// applicable is the environments set runs on, in column order.
func applicable(envs []config.Environment, set paramset.Set) []config.Environment {
	var out []config.Environment
	for _, e := range envs {
		if set.Applies(e.ID) {
			out = append(out, e)
		}
	}
	return out
}

// clientShared reports whether the client row is one cell spanning every
// column: the set names no client on any environment by itself.
func clientShared(set paramset.Set, envs []config.Environment) bool {
	for _, e := range applicable(envs, set) {
		if set.ClientsByEnv[e.ID] != "" {
			return false
		}
	}
	return true
}

// clientName is client id as shown, the ID itself when there is no such
// client (a reference the checks already report).
func clientName(cfg *config.Config, id string) string {
	if cl, ok := cfg.Client(id); ok {
		return cl.DisplayName()
	}
	return id
}

// pickText is what a client cell shows for p: the client, muted and tagged
// with its layer when it falls back from below 这个环境 — or 匿名.
func pickText(cfg *config.Config, p paramset.Pick) cellText {
	switch p.From {
	case paramset.FromNone:
		return cellText{text: msgAnonymousCell(), tone: toneMuted}
	case paramset.FromEnv:
		return cellText{text: clientName(cfg, p.ClientID), tone: toneMuted, tag: msgFromEnv()}
	case paramset.FromSet:
		return cellText{text: clientName(cfg, p.ClientID), tone: toneMuted, tag: msgFromAllEnvs()}
	}
	return cellText{text: clientName(cfg, p.ClientID)}
}

// protectedNote is the note on a spanning cell whose value the protected
// environments among envs do not take; "" when none of them is protected.
func (a *app) protectedNote(set paramset.Set, envs []config.Environment) string {
	var names []string
	for _, e := range applicable(envs, set) {
		if a.lib.Cfg.Protected(e) {
			names = append(names, envHeaderLabel(a.lib.Cfg, e))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return msgProtectedSkipsShared(names)
}

// clientsFor is the clients that may connect to the endpoint of every one
// of envs, by name order of the file.
func clientsFor(cfg *config.Config, envs []config.Environment) []config.Client {
	var out []config.Client
	for _, cl := range cfg.Clients {
		ok := true
		for _, e := range envs {
			if !cl.Allows(e.Endpoint) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, cl)
		}
	}
	return out
}

// identityRows is the client row at the top of set's table, followed by a
// divider.
func (a *app) identityRows(c *ui.Context, set paramset.Set, editable bool, envs []config.Environment, divider func()) {
	a.clientRow(c, set, editable, envs)
	divider()
}

// identityLabel is an identity row's name, explained on hover.
func (a *app) identityLabel(c *ui.Context, label, hint string) {
	ui.Text(c, label).Width(paramKeyColumnWidth).PaddingX(cellBox.padX).PaddingY(cellBox.padY).
		FontSize(a.t().Text.Body).SingleLine().Tooltip(hint).Shrink(0)
}

// notApplicableCell is the cell of an environment the set does not run on.
func (a *app) notApplicableCell(c *ui.Context) {
	ui.Text(c, msgNotApplicable()).Width(paramEnvColumnWidth).
		PaddingX(cellBox.padX).PaddingY(cellBox.padY).
		FontSize(a.t().Text.Body).TextColor(c.Theme().TextMuted).SingleLine()
}

// clientRow is the 客户端 row.
func (a *app) clientRow(c *ui.Context, set paramset.Set, editable bool, envs []config.Environment) {
	cfg := a.lib.Cfg
	shared := clientShared(set, envs)
	row := ui.Row(c).AlignItems(ui.Center)
	gives := set.Client != "" || !shared
	showSwitch := editable && gives && row.Hovered()
	row.Children(func() {
		a.identityLabel(c, msgClientRowLabel(), msgClientRowHint())
		a.colLine(c)
		if shared {
			var open []config.Environment
			for _, e := range applicable(envs, set) {
				if !cfg.Protected(e) {
					open = append(open, e)
				}
			}
			show := cellText{}
			if set.Client != "" {
				show = cellText{text: clientName(cfg, set.Client), note: a.protectedNote(set, envs)}
			} else if on := applicable(envs, set); len(on) > 0 {
				show = pickText(cfg, paramset.Identify(cfg, on[0], set))
			}
			a.clientCell(c, set, "", show, clientsFor(cfg, open), sharedWidth(len(envs)), editable)
		} else {
			for i, e := range envs {
				if i > 0 {
					a.colLine(c)
				}
				if !set.Applies(e.ID) {
					a.notApplicableCell(c)
					continue
				}
				show := pickText(cfg, paramset.Identify(cfg, e, set))
				a.clientCell(c, set, e.ID, show, clientsFor(cfg, []config.Environment{e}), paramEnvColumnWidth, editable)
			}
		}
		colGap(c)
		if showSwitch {
			a.modeSwitch(c, "id-mode-client", msgClientRowLabel(), shared, false, func(toShared bool) {
				a.switchClient(set, toShared, envs)
			})
			ui.Column(c).Width(paramColumnGap + paramMenuWidth).Shrink(0)
		} else {
			ui.Column(c).Width(paramModeWidth + paramColumnGap + paramMenuWidth).Shrink(0)
		}
	})
}

// clientCell is one client cell: a dropdown of choices, the first of which
// names nothing on this layer.
func (a *app) clientCell(c *ui.Context, set paramset.Set, env string, show cellText, choices []config.Client, w float32, editable bool) {
	t := c.Theme()
	if !editable {
		a.displayCell(c, "id-client@"+env, msgPickClient(env), show, w, false, nil)
		return
	}
	current := set.Client
	if env != "" {
		current = set.ClientsByEnv[env]
	}
	pick := func(id string) func() {
		return func() {
			if id != current {
				a.saveSet(set.WithClient(env, id))
			}
		}
	}
	items := []widget.MenuItem{{Key: "none", Label: msgNoSetClient(), Checked: current == "", Do: pick("")}}
	for _, cl := range choices {
		items = append(items, widget.MenuItem{Key: cl.ID, Label: cl.DisplayName(), Checked: cl.ID == current, Do: pick(cl.ID)})
	}
	key := "id-client@" + env
	b := widget.QuietButton(c.Key(key), a.t(), "").Width(w).Label(msgPickClient(env))
	b.Children(func() { a.cellContent(c, show, t) })
	widget.MenuButton(c, a.t(), &a.dropdownState, key, b, widget.MenuSpec{Title: msgPickClient(env), KeyPrefix: key + "-item-", Items: items})
}

// switchClient turns the client row between one client for every
// environment and one per environment. Protected environments are left as
// they are: the every-environment layer is not theirs.
//
// 按环境 → 共用只在各环境点名的客户端一样时做：不一样就得扔掉别的，那要
// 用户自己先改成一样。
func (a *app) switchClient(set paramset.Set, toShared bool, envs []config.Environment) {
	var open []config.Environment
	for _, e := range applicable(envs, set) {
		if !a.lib.Cfg.Protected(e) {
			open = append(open, e)
		}
	}
	next := set
	if !toShared {
		for _, e := range open {
			next = next.WithClient(e.ID, set.Client)
		}
		a.saveSet(next.WithClient("", ""))
		return
	}
	if len(open) == 0 {
		return
	}
	v := set.ClientsByEnv[open[0].ID]
	for _, e := range open {
		if set.ClientsByEnv[e.ID] != v {
			a.paramSets.saveErr = msgClientsDiffer()
			return
		}
		next = next.WithClient(e.ID, "")
	}
	a.saveSet(next.WithClient("", v))
}

// reportErr shows err over the table, if there is one.
func (a *app) reportErr(err error) {
	if err != nil {
		a.paramSets.saveErr = err.Error()
	}
}

// cellContent is a cell's text, tone, note and tag.
func (a *app) cellContent(c *ui.Context, show cellText, t *ui.Theme) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
		tx := ui.Text(c, show.text).FontSize(a.t().Text.Body).SingleLine().Shrink(1).MinWidth(0)
		switch show.tone {
		case toneMuted:
			tx.TextColor(t.TextMuted)
		case toneWarn:
			tx.TextColor(t.Warning)
		}
		if show.note != "" {
			ui.Column(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Accent).
				Label(show.note).Tooltip(show.note)
		}
		if show.tag != "" {
			ui.Spacer(c)
			ui.Text(c, show.tag).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
		}
	})
}

// displayCell is a cell as it reads while not being typed in: show's text,
// tone, note and tag, a button that calls click while editable.
func (a *app) displayCell(c *ui.Context, key, label string, show cellText, w float32, editable bool, click func()) ui.Element {
	t := c.Theme()
	if !editable {
		return ui.Row(c).Width(w).PaddingX(cellBox.padX).PaddingY(cellBox.padY).Radius(t.Radius).Children(func() {
			a.cellContent(c, show, t)
		})
	}
	b := a.cellButton(c, key, label, w)
	b.Children(func() { a.cellContent(c, show, t) })
	if b.Clicked() {
		click()
	}
	return b
}
