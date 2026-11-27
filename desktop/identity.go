package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/paramset"
)

// ---------------------------------------------------------------------------
// 参数集表格最上面的三行：连接身份（spec §7.12）
//
// Client ID、用户名、密码每个参数集都有，不靠环境写模板才冒出来。前两行和
// 参数一样分层（环境 → 参数集所有环境 → 参数集按环境），交互也一样：横跨的
// 一格是「所有环境」那一层，一列一格是按环境的值，悬停时切换。密码跟着用户名
// 走：哪一层给了用户名，就用哪一层存的密码；它的格子从不显示明文。
// ---------------------------------------------------------------------------

func msgIdentityLabel(f paramset.IdentityField) string {
	if f == paramset.UsernameField {
		return "用户名"
	}
	return "Client ID"
}
func msgIdentityHint(f paramset.IdentityField) string {
	if f == paramset.UsernameField {
		return "连 broker 用的用户名，可写 {{params.x}}；三层都没给就匿名连接"
	}
	return "连 broker 用的 Client ID，可写 {{params.sn}}-buoy；三层都没给就自动生成"
}
func msgPasswordLabel() string { return "密码" }
func msgFromAllEnvs() string   { return "所有环境" }
func msgPasswordHint() string {
	return "跟着用户名走：哪一层给了用户名，就用哪一层的密码。只存在本机，不进参数集文件"
}
func msgAutoClientIDCell() string  { return "自动生成" }
func msgAnonymousCell() string     { return "匿名" }
func msgPasswordSetCell() string   { return "•••• 已设置" }
func msgPasswordUnsetCell() string { return "未设置" }
func msgPasswordInDrawer() string {
	return "用户名是环境给的，密码在环境抽屉里设置"
}
func msgProtectedSkipsShared(envs []string) string {
	return "受保护环境 " + strings.Join(envs, "、") + " 不用这一格：生产身份要按环境点名给"
}
func msgPasswordsDiffer() string {
	return "各环境的密码不一样，合并不了：先把它们改成一样"
}
func msgEditIdentity(f paramset.IdentityField, env string) string {
	return msgEditCell(msgIdentityLabel(f), env)
}
func msgEditPassword(env string) string {
	if env == "" {
		return "设置密码"
	}
	return "设置 " + env + " 的密码"
}

// idRow is one of the three identity rows.
type idRow int

const (
	rowClientID idRow = iota
	rowUsername
	rowPassword
)

// idRef is one identity cell: a row and an environment, env "" for the
// cell that spans every column.
type idRef struct {
	row idRow
	env string
}

func fieldOf(r idRow) paramset.IdentityField {
	if r == rowUsername {
		return paramset.UsernameField
	}
	return paramset.ClientIDField
}

func rowOf(f paramset.IdentityField) idRow {
	if f == paramset.UsernameField {
		return rowUsername
	}
	return rowClientID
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

// whoField is field f of w and the layer it came from.
func whoField(w paramset.Who, f paramset.IdentityField) (string, paramset.Layer) {
	if f == paramset.UsernameField {
		return w.Username, w.UsernameFrom
	}
	return w.ClientID, w.ClientIDFrom
}

// identityShared reports whether row f is one cell spanning every column:
// the set gives f on every environment and on none by itself, or gives it
// nowhere and every environment falls back to the same.
func identityShared(set paramset.Set, f paramset.IdentityField, envs []config.Environment) bool {
	on := applicable(envs, set)
	for _, e := range on {
		if set.IdentityValue(f, e.ID) != "" {
			return false
		}
	}
	if set.IdentityValue(f, "") != "" {
		return true
	}
	for i := 1; i < len(on); i++ {
		a, _ := whoField(paramset.Identify(on[0], set), f)
		b, _ := whoField(paramset.Identify(on[i], set), f)
		if a != b {
			return false
		}
	}
	return true
}

// identityFallback is what a cell of row f the set gives nothing shows: the
// value it will get on e and where from, or that it is generated or
// anonymous.
func identityFallback(f paramset.IdentityField, w paramset.Who) cellText {
	v, from := whoField(w, f)
	switch from {
	case paramset.FromSet:
		return cellText{text: v, tone: toneMuted, tag: msgFromAllEnvs(), value: v}
	case paramset.FromEnv:
		return cellText{text: v, tone: toneMuted, tag: msgFromEnv(), value: v}
	}
	if f == paramset.UsernameField {
		return cellText{text: msgAnonymousCell(), tone: toneMuted}
	}
	return cellText{text: msgAutoClientIDCell(), tone: toneMuted}
}

// protectedNote is the note on a spanning cell whose value the protected
// environments among envs do not take; "" when none of them is protected.
func protectedNote(set paramset.Set, envs []config.Environment) string {
	var names []string
	for _, e := range applicable(envs, set) {
		if e.Protected {
			names = append(names, envHeaderLabel(e))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return msgProtectedSkipsShared(names)
}

// identityRows are the three identity rows at the top of set's table, each
// followed by a divider.
func (a *app) identityRows(c *ui.Context, set paramset.Set, editable bool, envs []config.Environment, divider func()) {
	a.identityRow(c, set, paramset.ClientIDField, editable, envs)
	divider()
	a.identityRow(c, set, paramset.UsernameField, editable, envs)
	divider()
	a.passwordRow(c, set, editable, envs)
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

// identityRow is the Client ID or 用户名 row.
func (a *app) identityRow(c *ui.Context, set paramset.Set, f paramset.IdentityField, editable bool, envs []config.Environment) {
	shared := identityShared(set, f, envs)
	row := ui.Row(c).AlignItems(ui.Center)
	editing := a.paramSets.idCell != nil && a.paramSets.idCell.row == rowOf(f)
	gives := set.IdentityValue(f, "") != "" || !shared
	showSwitch := editable && gives && (row.Hovered() || editing)
	row.Children(func() {
		a.identityLabel(c, msgIdentityLabel(f), msgIdentityHint(f))
		a.colLine(c)
		if shared {
			show := cellText{}
			if v := set.IdentityValue(f, ""); v != "" {
				show = cellText{text: v, note: protectedNote(set, envs)}
			} else if on := applicable(envs, set); len(on) > 0 {
				show = identityFallback(f, paramset.Identify(on[0], set))
			}
			a.identityCell(c, set, idRef{row: rowOf(f)}, show, sharedWidth(len(envs)), editable)
		} else {
			for i, e := range envs {
				if i > 0 {
					a.colLine(c)
				}
				if !set.Applies(e.ID) {
					a.notApplicableCell(c)
					continue
				}
				show := identityFallback(f, paramset.Identify(e, set))
				if v := set.IdentityValue(f, e.ID); v != "" {
					show = cellText{text: v}
				}
				a.identityCell(c, set, idRef{row: rowOf(f), env: e.ID}, show, paramEnvColumnWidth, editable)
			}
		}
		colGap(c)
		if showSwitch {
			a.modeSwitch(c, "id-mode-"+msgIdentityLabel(f), msgIdentityLabel(f), shared, false, func(toShared bool) {
				a.switchIdentity(set, f, toShared, envs)
			})
			ui.Column(c).Width(paramColumnGap + paramMenuWidth).Shrink(0)
		} else {
			ui.Column(c).Width(paramModeWidth + paramColumnGap + paramMenuWidth).Shrink(0)
		}
	})
}

// identityCell is one Client ID or 用户名 value. Clicked, its input starts
// from what the cell will get, as a parameter's does; committing that
// unchanged gives nothing.
func (a *app) identityCell(c *ui.Context, set paramset.Set, ref idRef, show cellText, w float32, editable bool) {
	e := &a.paramSets
	f := fieldOf(ref.row)
	if e.idCell != nil && *e.idCell == ref {
		switch a.inPlaceInput(c, "id-cell-"+msgIdentityLabel(f)+"@"+ref.env, "", &e.idDraft, cellBox, &e.idEdit, func(in ui.Element) {
			in.Width(w).Label(msgEditIdentity(f, ref.env))
		}) {
		case editCancel:
			e.idCell = nil
		case editCommit, editEmpty:
			if a.commitIdentity(set, f, ref.env, e.idDraft, show) {
				e.idCell = nil
			}
		}
		return
	}
	a.displayCell(c, "id-btn-"+msgIdentityLabel(f)+"@"+ref.env, msgEditIdentity(f, ref.env), show, w, editable, func() {
		e.stopTyping()
		start := set.IdentityValue(f, ref.env)
		if start == "" {
			start = show.value
		}
		r := ref
		e.idCell, e.idDraft, e.idEdit = &r, start, inPlaceEdit{}
	})
}

// commitIdentity gives field f of set the value typed on env ("" for every
// environment) and reports whether the input can close. Clearing a user
// name forgets the password that went with it.
func (a *app) commitIdentity(set paramset.Set, f paramset.IdentityField, env, draft string, show cellText) bool {
	draft = strings.TrimSpace(draft)
	given := set.IdentityValue(f, env) != ""
	if !given && (draft == "" || draft == show.value) {
		return true // 什么都没填，或原样提交了本来就会用的值
	}
	if !a.saveSet(set.WithIdentity(f, env, draft)) {
		return false
	}
	if f == paramset.UsernameField && draft == "" {
		if err := a.deletePassword(setLayerKey(set.ID, env)); err != nil {
			a.paramSets.saveErr = err.Error()
		}
	}
	return true
}

// setLayerKey is the password key of the set's layer on env, or of its
// every-environment layer when env is "".
func setLayerKey(setID, env string) string {
	if env == "" {
		return paramset.SetPasswordKey(setID)
	}
	return paramset.SetEnvPasswordKey(setID, env)
}

// switchIdentity turns row f between one value for every environment and
// one per environment, the password of a user name moving with it. Protected
// environments are left as they are: the every-environment layer is not
// theirs.
//
// 按环境 → 共用只在各环境的值一样（用户名的话密码也一样）时做：不一样就得
// 扔掉别的，那要用户自己先改成一样。
func (a *app) switchIdentity(set paramset.Set, f paramset.IdentityField, toShared bool, envs []config.Environment) {
	var open []config.Environment
	for _, e := range applicable(envs, set) {
		if !e.Protected {
			open = append(open, e)
		}
	}
	next := set
	if !toShared {
		v := set.IdentityValue(f, "")
		for _, e := range open {
			next = next.WithIdentity(f, e.ID, v)
		}
		next = next.WithIdentity(f, "", "")
		if !a.saveSet(next) {
			return
		}
		if f == paramset.UsernameField {
			from := paramset.SetPasswordKey(set.ID)
			for _, e := range open {
				a.reportErr(a.copyPassword(from, paramset.SetEnvPasswordKey(set.ID, e.ID), false))
			}
			a.reportErr(a.deletePassword(from))
		}
		return
	}
	if len(open) == 0 {
		return
	}
	v := set.IdentityValue(f, open[0].ID)
	var pw string
	var hasPW bool
	for i, e := range open {
		if set.IdentityValue(f, e.ID) != v {
			a.paramSets.saveErr = msgCannotMakeShared()
			return
		}
		if f == paramset.UsernameField {
			p, err := a.passwords().Get(paramset.SetEnvPasswordKey(set.ID, e.ID))
			if i == 0 {
				pw, hasPW = p, err == nil
			} else if (err == nil) != hasPW || p != pw {
				a.paramSets.saveErr = msgPasswordsDiffer()
				return
			}
		}
	}
	for _, e := range open {
		next = next.WithIdentity(f, e.ID, "")
	}
	next = next.WithIdentity(f, "", v)
	if !a.saveSet(next) {
		return
	}
	if f == paramset.UsernameField {
		if hasPW {
			a.reportErr(a.setPassword(paramset.SetPasswordKey(set.ID), pw, false))
		}
		for _, e := range open {
			a.reportErr(a.deletePassword(paramset.SetEnvPasswordKey(set.ID, e.ID)))
		}
	}
}

// reportErr shows err over the table, if there is one.
func (a *app) reportErr(err error) {
	if err != nil {
		a.paramSets.saveErr = err.Error()
	}
}

// passwordCell is what a password cell needs: the key of the password that
// goes with the user name there, where that user name came from, and
// whether the environment is protected.
type passwordCell struct {
	key       string
	from      paramset.Layer
	protected bool
}

// passwordRow is the 密码 row. Its cells follow the 用户名 row: one
// spanning cell when the set gives the user name on every environment,
// otherwise one per environment.
func (a *app) passwordRow(c *ui.Context, set paramset.Set, editable bool, envs []config.Environment) {
	on := applicable(envs, set)
	anonymous := true
	for _, e := range on {
		if paramset.Identify(e, set).Username != "" {
			anonymous = false
		}
	}
	spans := identityShared(set, paramset.UsernameField, envs) &&
		(set.IdentityValue(paramset.UsernameField, "") != "" || anonymous)
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		a.identityLabel(c, msgPasswordLabel(), msgPasswordHint())
		a.colLine(c)
		if spans {
			pc := passwordCell{}
			if !anonymous {
				pc = passwordCell{key: paramset.SetPasswordKey(set.ID), from: paramset.FromSet}
			}
			a.passwordValueCell(c, idRef{row: rowPassword}, pc, protectedNote(set, envs), sharedWidth(len(envs)), editable)
		} else {
			for i, e := range envs {
				if i > 0 {
					a.colLine(c)
				}
				if !set.Applies(e.ID) {
					a.notApplicableCell(c)
					continue
				}
				w := paramset.Identify(e, set)
				pc := passwordCell{key: w.PasswordKey, from: w.UsernameFrom, protected: e.Protected}
				a.passwordValueCell(c, idRef{row: rowPassword, env: e.ID}, pc, "", paramEnvColumnWidth, editable)
			}
		}
		colGap(c)
		ui.Column(c).Width(paramModeWidth + paramColumnGap + paramMenuWidth).Shrink(0)
	})
}

// passwordValueCell is one password: whether it is set, never what it is.
// Only the set's own layers are set here; one that goes with an
// environment's user name is set in the environment drawer.
func (a *app) passwordValueCell(c *ui.Context, ref idRef, pc passwordCell, note string, w float32, editable bool) {
	e := &a.paramSets
	if e.idCell != nil && *e.idCell == ref {
		switch a.inPlaceInput(c, "id-pass@"+ref.env, "", &e.idDraft, cellBox, &e.idEdit, func(in ui.Element) {
			in.Width(w).Label(msgEditPassword(ref.env)).Password()
		}) {
		case editCancel, editEmpty:
			e.idCell = nil // 留空就是不改
		case editCommit:
			keychainOnly := pc.protected && pc.from == paramset.FromSetEnv
			if err := a.setPassword(pc.key, e.idDraft, keychainOnly); err != nil {
				e.idEdit.err = err.Error()
				return
			}
			e.idCell, e.idDraft = nil, ""
		}
		return
	}
	var show cellText
	switch {
	case pc.key == "":
		show = cellText{text: msgNoValue(), tone: toneMuted}
	case a.hasPassword(pc.key):
		show = cellText{text: msgPasswordSetCell()}
	default:
		show = cellText{text: msgPasswordUnsetCell(), tone: toneWarn}
	}
	show.note = note
	canEdit := editable && pc.key != "" && pc.from != paramset.FromEnv
	if pc.from == paramset.FromEnv {
		show.tag = msgFromEnv()
		if show.tone == toneNormal {
			show.tone = toneMuted
		}
	}
	cell := a.displayCell(c, "id-pass-btn@"+ref.env, msgEditPassword(ref.env), show, w, canEdit, func() {
		e.stopTyping()
		r := ref
		e.idCell, e.idDraft, e.idEdit = &r, "", inPlaceEdit{}
	})
	switch {
	case pc.from == paramset.FromEnv:
		cell.Tooltip(msgPasswordInDrawer()) // 只读的一格也要说出为什么不能在这里改
	case pc.key == "":
		cell.Tooltip(msgNoUserNoPassword())
	}
}

// displayCell is a cell as it reads while not being typed in: show's text,
// tone, note and tag, a button that calls click while editable.
func (a *app) displayCell(c *ui.Context, key, label string, show cellText, w float32, editable bool, click func()) ui.Element {
	t := c.Theme()
	content := func() {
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
	if !editable {
		return ui.Row(c).Width(w).PaddingX(cellBox.padX).PaddingY(cellBox.padY).Radius(t.Radius).Children(content)
	}
	b := a.cellButton(c, key, label, w)
	b.Children(content)
	if b.Clicked() {
		click()
	}
	return b
}
