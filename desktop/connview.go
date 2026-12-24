package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/session"
	"github.com/morn/buoy/desktop/widget"
)

// --- 视图 -----------------------------------------------------------------

// connectPage is the 连接 page.
func (a *app) connectPage(c *ui.Context) {
	a.conn.ensure()
	m := a.conn.cur()
	//
	// 根节点按连接 ID 挂 key：几条连接用的是同一套控件，不分开的话光标、
	// 撤销记录、折叠的动画、消息列表的滚动位置会从一条连接串到另一条。
	page := ui.Column(c.Key("conn-" + m.id)).Grow(1).MinWidth(0).MinHeight(0).Gap(10)
	if m.showsSession() {
		page.Padding(0, pagePad, pagePad, 0)
	}
	page.Children(func() {
		if m.showsSession() {
			a.saveEnvPanel(c, m)
			a.sessionView(c)
			return
		}
		a.connForm(c)
	})
}

// connForm is the page while not connected: where to connect to and who as —
// picked, typed, or picked and changed — and under the 连接 button what is happening
// — 连接中…, or why it failed.
//
// 下拉决定表单里填什么，填进来的每一项都能改；连接用的就是这里显示的内容。
// 改动不写回原条目（矩阵的环境也用它们），要改原条目去客户端页。
func (a *app) connForm(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	busy := m.phase == connConnecting
	failed := m.phase == connFailed
	// 从消息流点「编辑连接」进来的：消息流还在后面等着。
	editing := m.editing && m.hasSession()
	why := a.connMissing(m.form)

	pageScroll(c).Children(func() {
		ui.Column(c).MaxWidth(connFormW).Gap(12).Children(func() {
			for _, e := range []string{a.conn.loadErr, a.conn.saveErr} {
				if e != "" {
					ui.Text(c, e).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
				}
			}
			if m.note != "" {
				ui.Text(c, m.note).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
			}
			a.connPicker(c, m, busy)
			if why != "" {
				ui.Text(c, why).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
			}
			// 起名的面板占按钮行的位置：两排按钮摆在一起，不知道该按哪个，
			// 面板还会掉到窗口外面。
			if m.parts.open && !busy {
				a.savePartsPanel(c, m)
			} else {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if busy {
						ui.Spinner(c)
						ui.Text(c, "连接中…").TextColor(t.TextMuted)
						if widget.Button(c.Key("mk-cancel"), a.t(), "取消").Clicked() {
							a.cancelConnect()
						}
						return
					}
					if widget.PrimaryButton(c.Key("mk-connect"), a.t(), "连接").Disabled(why != "").Clicked() {
						a.connectStart(m, time.Now())
					}
					// 已保存的连接叫「保存修改」，没有改动时点不了；新连接叫
					// 「保存连接」——连不上的 broker 也能先把选择存下来。
					label, unchanged := "保存连接", false
					if a.conn.isSaved(m.id) {
						label, unchanged = "保存修改", !a.conn.formChanged()
					}
					if widget.Button(c.Key("mk-save-conn"), a.t(), label).Disabled(unchanged || !a.hasEndpoint(m.form)).Clicked() {
						a.saveConn()
					}
					ui.Spacer(c)
					ui.Checkbox(c.Key("mk-reconnect"), &m.form.AutoReconnect, "断开后自动重连").Shrink(0)
					if editing {
						if widget.Button(c.Key("mk-back-stream"), a.t(), "返回消息流").Clicked() {
							a.backToStream()
						}
					}
				})
			}
			// 改的是一条有消息流的连接：连上之后那些消息还在不在，按下之前
			// 就该知道。
			if editing {
				note := "地址没改，连接后消息流接着记"
				if !a.keepsStream(m) {
					note = "地址改了，连接后消息流从头开始"
				}
				ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			}
			if m.formErr != "" {
				ui.Text(c, m.formErr).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
			if failed {
				ui.Text(c, "连接失败："+m.failReason).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
		})
	})
}

func msgWbTyped() string               { return "临时填写" }
func msgWbEdited() string              { return "已改动" }
func msgMore() string                  { return "更多设置" }
func msgGroupSet(name string) string   { return name + " · 已设" }
func msgWbRestore() string             { return "还原" }
func msgWbEditedHint() string          { return "只在这条连接里生效，原条目不变" }
func msgWbEditEndpoint() string        { return "编辑原接入点" }
func msgWbEditClient() string          { return "编辑原客户端" }
func msgWbUseIt() string               { return "改用它" }
func msgWbPasswordKept() string        { return "输入新密码，留空则用原密码" }
func msgWbPasswordNone() string        { return "不带密码" }
func msgWbNewEndpointName() string     { return "新接入点名称" }
func msgWbNewClientName() string       { return "新客户端名称" }
func msgWbSaveParts() string           { return "填写的内容会存成新条目，原来的条目不变" }
func msgWbSameAddress(n string) string { return "和「" + n + "」是同一个地址" }
func msgWbWillAllow(n string) string   { return "会允许客户端「" + n + "」连接它" }
func msgWbNotAllowed() string          { return "这个客户端不允许连接这个接入点" }

// connFormW is how wide the form is: 卡片、按钮行、起名的面板都是这个宽。
const connFormW = 640

// passMask is what a saved password shows as: the same row of dots, however
// long the password is.
const passMask = "\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022"

// hasEndpoint reports whether cn says where to connect to at all.
func (a *app) hasEndpoint(cn connParams) bool {
	return cn.Endpoint != "" || strings.TrimSpace(cn.ep.d.host) != ""
}

// connPicker is the form's two halves, each a source ▾ and the fields it
// fills: 接入点 (only those the client may connect to), then 客户端.
//
// 字段每帧从来源算出来，画完和来源比：一样就只是引用，不一样才是改动。
func (a *app) connPicker(c *ui.Context, m *connSession, busy bool) {
	a.formCard(c, func() { a.endpointPart(c, m, busy) })
	a.formCard(c, func() { a.clientPart(c, m, busy) })
}

// sourceMinW and sourceMaxW bound a source ▾: 中间按名字的长短走。下限和「传输」
// 那排一样宽，「协议版本」也拉到这么宽，短名字时上下对齐；上限免得长名字把后面的挤走。
const (
	sourceMinW = 208
	sourceMaxW = 280
)

// partRow is a half's first line: the source ▾, the way to the original
// beside it, and whether it was changed.
func (a *app) partRow(c *ui.Context, key, title, label string, items []widget.MenuItem, busy, saved, edited bool, editLabel string, restore, edit func()) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(32).Children(func() {
		ui.Text(c, title).Width(connLabelW).Shrink(0).FontSize(a.t().Text.Body).Bold()
		widget.Dropdown(c, a.t(), &a.dropdownState, key, label, items).MinWidth(sourceMinW).MaxWidth(sourceMaxW).Shrink(1).Disabled(busy)
		if !saved {
			return
		}
		// 紧挨着下拉：编辑的就是框里这一个。
		if widget.IconButton(c.Key(key+"-edit"), a.t(), editLabel, widget.EditIcon).Clicked() {
			edit()
		}
		if edited {
			ui.Text(c, msgWbEdited()).FontSize(a.t().Text.Meta).TextColor(t.Warning).Shrink(0)
			if widget.TextButton(c.Key(key+"-restore"), a.t(), msgWbRestore()).Tooltip(msgWbEditedHint()).Disabled(busy).Clicked() {
				restore()
			}
		}
	})
}

func (a *app) endpointPart(c *ui.Context, m *connSession, busy bool) {
	cfg := a.wbCfg()
	cl, hasClient := cfg.Client(m.form.Client)
	ep, saved := cfg.Endpoint(m.form.Endpoint)
	label := msgWbTyped()
	if saved {
		label = ep.DisplayName()
	} else if m.form.Endpoint != "" {
		label = m.form.Endpoint
	}
	items := []widget.MenuItem{{Key: "typed", Label: msgWbTyped(), Checked: m.form.Endpoint == "", Do: func() { a.typeEndpoint(m) }}}
	for i, x := range sortedEndpoints(cfg) {
		if hasClient && !cl.Allows(x.ID) {
			continue
		}
		id := x.ID
		items = append(items, widget.MenuItem{Key: id, Label: x.DisplayName() + "  " + x.Host, SepAbove: i == 0,
			Checked: id == m.form.Endpoint, Do: func() { a.pickEndpoint(m, id) }})
	}
	a.partRow(c, "mk-endpoint", "接入点", label, items, busy, saved, m.form.ep.on, msgWbEditEndpoint(),
		func() { a.restoreEndpoint(m) }, func() { a.showEndpoint(ep.ID) })

	d := a.epDraft(m.form)
	before := d
	a.connectForm(c, "wb-ep-"+m.id, &d, &m.group, busy, m.formErrField).address()
	if d != before {
		a.setEpDraft(&m.form, d)
		m.formErr, m.formErrField = "", ""
	}
	a.sameAddressRow(c, m, busy)
}

// sameAddressRow says that the address typed is a saved endpoint's already.
func (a *app) sameAddressRow(c *ui.Context, m *connSession, busy bool) {
	if !m.form.endpointEdited() {
		return
	}
	ep, err := a.connEndpoint(m.form)
	if err != nil {
		return
	}
	same, ok := a.sameAddress(ep, false)
	if !ok || same.ID == m.form.Endpoint {
		return
	}
	a.connRow(c, "", func() {
		ui.Text(c, msgWbSameAddress(same.DisplayName())).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted).Wrap().Shrink(1).MinWidth(0)
		if cl, ok := a.wbCfg().Client(m.form.Client); ok && !cl.Allows(same.ID) {
			return // 换过去就连不了：保存时会引用它并加进允许名单
		}
		if widget.TextButton(c.Key("mk-endpoint-same"), a.t(), msgWbUseIt()).Disabled(busy).Clicked() {
			a.pickEndpoint(m, same.ID)
		}
	})
}

func (a *app) clientPart(c *ui.Context, m *connSession, busy bool) {
	cfg := a.wbCfg()
	cl, saved := cfg.Client(m.form.Client)
	label := msgWbTyped()
	if saved {
		label = cl.DisplayName()
	} else if m.form.Client != "" {
		label = m.form.Client
	}
	// 「临时填写」排最前，和接入点一样：它是新连接的起点，条目多了也不挪位置。
	// 不另设「匿名」：什么都不填就是。
	items := []widget.MenuItem{{Key: "typed", Label: msgWbTyped(), Checked: m.form.Client == "", Do: func() { a.typeClient(m) }}}
	for i, x := range cfg.Clients {
		id := x.ID
		items = append(items, widget.MenuItem{Key: id, Label: x.DisplayName(), SepAbove: i == 0,
			Checked: id == m.form.Client, Do: func() { a.pickClient(m, id) }})
	}
	a.partRow(c, "mk-client", "客户端", label, items, busy, saved, m.form.clientEdited(), msgWbEditClient(),
		func() { a.restoreClient(m) }, func() { a.showClient(cl.ID) })
	if !saved && m.form.Client != "" {
		return // 引用的客户端不在了：没有内容可显示
	}

	d := a.clDraft(m.form)
	before, pw := d, m.form.cl
	f := a.connectForm(c, "wb-cl-"+m.id, &d, &m.group, busy, m.formErrField)
	f.identity()
	a.passwordRow(c, m, cl, busy)
	f.advanced()
	if d != before {
		a.setClDraft(&m.form, d)
	}
	if d != before || m.form.cl.pwTyped != pw.pwTyped || m.form.cl.pw != pw.pw {
		m.formErr, m.formErrField = "", ""
	}
}

// passwordHint is what the empty password field says: what connecting then
// does about the password.
func (a *app) passwordHint(cn connParams) string {
	state := pwNone
	if src, ok := a.wbCfg().Client(cn.Client); ok && !cn.cl.pwTyped {
		state = a.passwordState(src)
	}
	switch {
	case strings.TrimSpace(a.clDraft(cn).username) == "":
		return ""
	case state == pwSet:
		return msgWbPasswordKept()
	case state == pwUnreadable:
		return state.String()
	}
	return msgWbPasswordNone()
}

// passwordRow is the client's password. A saved client's shows as a row of
// dots until one is typed in its place; 清除密码 goes without.
func (a *app) passwordRow(c *ui.Context, m *connSession, src config.Client, busy bool) {
	e := &m.form.cl
	state := pwNone
	if src.ID != "" {
		state = a.passwordState(src)
	}
	// 没有用户名就不会发密码：不摆一排圆点装作会发。
	kept := state == pwSet && !e.pwTyped && strings.TrimSpace(a.clDraft(m.form).username) != ""
	a.connRow(c, msgPassword(), func() {
		value := e.pw
		if kept && !m.pwFocus {
			value = passMask
		}
		before := value
		in := widget.TextInput(c.Key("wb-pw-"+m.id), a.t(), &value).Password().Grow(1).MinWidth(0).
			Placeholder(a.passwordHint(m.form)).Label(msgPassword()).Disabled(busy)
		m.pwFocus = in.Focused()
		if value != before {
			// 圆点只是「有密码」的样子，不是密码的一部分。
			if before == passMask {
				value = strings.ReplaceAll(value, "\u2022", "")
			}
			if before != passMask || value != "" {
				// 原来就没有密码，打了又删干净：没改。
				e.pwTyped, e.pw = value != "" || state != pwNone, value
			}
		}
		if kept && widget.TextButton(c.Key("wb-pw-clear"), a.t(), msgPasswordClear()).MarginEnd(-a.t().Control.Quiet.X).Disabled(busy).Clicked() {
			e.pwTyped, e.pw = true, ""
		}
	})
}

// partNameRows asks what the entries saving cn makes are called, each with
// its default in the empty input, and says whose allowed list grows.
func (a *app) partNameRows(c *ui.Context, key string, cn connParams, names *partNames) {
	ep, cl := a.newParts(cn)
	if ep {
		a.connRow(c, msgWbNewEndpointName(), func() {
			widget.TextInput(c.Key(key+"-epname"), a.t(), &names.ep).Grow(1).MinWidth(0).
				Placeholder(a.newEndpointName(cn)).Label(msgWbNewEndpointName())
		})
	}
	if cl {
		a.connRow(c, msgWbNewClientName(), func() {
			widget.TextInput(c.Key(key+"-clname"), a.t(), &names.cl).Grow(1).MinWidth(0).
				Placeholder(a.newClientName(cn)).Label(msgWbNewClientName())
		})
	}
	if n := a.willAllow(cn); n != "" {
		ui.Text(c, msgWbWillAllow(n)).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted).Wrap()
	}
}

// savePartsPanel is 保存连接 asking for the new entries' names.
func (a *app) savePartsPanel(c *ui.Context, m *connSession) {
	a.card(c, ui.Column(c).Gap(8).Padding(12, 14)).Children(func() {
		ui.Text(c, msgWbSaveParts()).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted).Wrap()
		a.partNameRows(c, "sp", m.form, &m.parts)
		ui.Row(c).Gap(8).Children(func() {
			if widget.PrimaryButton(c.Key("sp-do"), a.t(), "保存").Clicked() {
				a.saveConn()
			}
			if widget.Button(c.Key("sp-cancel"), a.t(), msgCancel()).Clicked() {
				m.parts = partNames{}
			}
		})
	})
}

// connMissing is why cn cannot be connected whatever is typed, "" when it
// can: no data yet, a source gone, or a saved client not allowed on a saved
// endpoint. 手填和改过的地址不受允许名单限制：是使用者当场填的。
func (a *app) connMissing(cn connParams) string {
	if a.lib == nil || a.lib.Cfg == nil {
		return msgNoLibraryYet()
	}
	cfg := a.lib.Cfg
	if _, ok := cfg.Endpoint(cn.Endpoint); cn.Endpoint != "" && !ok {
		return msgEndpointGone()
	}
	cl, ok := cfg.Client(cn.Client)
	if cn.Client != "" && !ok {
		return msgClientGone()
	}
	if ok && !cn.endpointEdited() && !cl.Allows(cn.Endpoint) {
		return msgWbNotAllowed()
	}
	return ""
}

// titlePadX and titlePadY are the padding of the title's button: the box
// its rename input keeps (inPlaceInput).
//
// 左右要比输入框的圆角宽：原来是 6，减去边框只剩 5，比圆角（6）还小，光标
// 和第一个字落在弯里，看着贴着边。按钮靠负的外边距把字对回原位，加宽这里
// 不挪字。
const (
	titlePadX float32 = 10
	titlePadY float32 = 2
)

// connTitle is the connection's name, renamed where it stands
// (editableTitle). 不在表单里另加一行「名称」：名字本来就写在这儿，再加一个
// 框就是同一件事出现两次。
func (a *app) connTitle(c *ui.Context) {
	m := a.conn.cur()
	res, start := a.editableTitle(c, "mk-title", a.conn.title(m.id), "重命名连接", "连接名",
		m.renaming, &m.nameDraft, &m.nameEdit)
	switch res {
	case editCancel, editEmpty:
		a.cancelRename()
	case editCommit:
		a.commitRename()
	}
	if start {
		a.startRename()
	}
}

// pencilIcon is the title's 「可以改」 glyph.
var pencilIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M10.5 2.5l3 3-8 8H2.5v-3z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<line x1="9" y1="4" x2="12" y2="7" stroke="currentColor" stroke-width="1.2"/>
</svg>`))

// formCard is one block of a form's labelled rows.
func (a *app) formCard(c *ui.Context, build func()) {
	a.card(c, ui.Column(c).Gap(8).Padding(12, 14)).Children(build)
}

// connLabelW is the labels' column.
const connLabelW = 112

// connRow is one labelled row of the connection form. 它不用 fieldRow：
// 那边 72 的标签宽装不下 Session Expiry、Topic Alias Max 这些协议原名，而
// 这些名字要按原样写——它们就是 broker 文档和抓包里出现的那个词。
//
// 每行至少一个输入框高：勾选框那几行本来矮一截，夹在输入框行之间行距忽大
// 忽小。
func (a *app) connRow(c *ui.Context, label string, build func()) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(32).Children(func() {
		ui.Text(c, label).Width(connLabelW).Shrink(0).FontSize(a.t().Text.Body).TextColor(c.Theme().TextMuted)
		build()
	})
}

// randomClientID is buoy- and eight hex digits: brokers kick the older
// of two clients with one ID, 撞了 ID 的两个客户端会互相把对方踢下线。
func randomClientID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "buoy-" + hex.EncodeToString(b[:])
}

// eyeIcon and eyeOffIcon are the password field's 显示 / 隐藏 glyphs.
var eyeIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<circle cx="8" cy="8" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/>
</svg>`))

var eyeOffIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">
<path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8 12.1 12.5 8 12.5 1.5 8 1.5 8z" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round"/>
<circle cx="8" cy="8" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/>
<line x1="2.5" y1="13.5" x2="13.5" y2="2.5" stroke="currentColor" stroke-width="1.2"/>
</svg>`))

// sessionView is the page while connected, or after the connection dropped:
// the status line, the subscriptions, the stream with the selected message's
// detail, and — only while connected — the publish box.
func (a *app) sessionView(c *ui.Context) {
	m := a.conn.cur()
	up := m.phase == connConnected
	a.sessionHeader(c)
	ui.Row(c).Grow(1).MinHeight(0).MinWidth(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		a.subsPane(c, up)
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
			a.streamView(c)
			// 「存成用例」占的是详情的位置，不是整页下方一条：它说的就是
			// 选中的这一条，放在别处会把消息流挤成一行、压住左边的订阅。
			rec, ok := m.selected()
			switch {
			case !ok:
			case m.saving:
				a.saveCasePanel(c)
			default:
				a.messageDetail(c, rec, up)
			}
		})
	})
	if up {
		a.publishBox(c)
	}
}

// sessionHeader is the one line the form collapses into, and where the
// session says where it stands: 已连接、连接中、已断开、连接失败——after the
// first connect none of these leave the stream.
func (a *app) sessionHeader(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	a.card(c, ui.Column(c).Gap(4).Padding(8)).Children(func() {
		if m.note != "" {
			ui.Text(c, m.note).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			switch m.phase {
			case connConnected:
				ui.Text(c, "●").TextColor(t.Success)
				ui.Text(c, "已连接").Bold()
			case connConnecting:
				ui.Spinner(c)
				switch {
				case !m.retryAt.IsZero():
					ui.Text(c, msgRetryIn(max(1, int(time.Until(m.retryAt).Round(time.Second).Seconds())))).Bold().TextColor(t.Warning)
				case m.attempt > 0:
					ui.Text(c, msgReconnecting(m.attempt)).Bold()
				default:
					ui.Text(c, "连接中…").Bold()
				}
			case connFailed:
				ui.Text(c, "●").TextColor(t.Danger)
				ui.Text(c, "连接失败").Bold().TextColor(t.Danger)
			default:
				ui.Text(c, "●").TextColor(t.TextMuted)
				ui.Text(c, "已断开").Bold().TextColor(t.TextMuted)
			}
			addr := a.connTitleOf(m.liveForm) + " · " + m.liveAddr
			ui.Text(c, addr).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			// 连上之后才知道这条值不值得留：没保存的连接、改过还没存就连上的
			// 在这里存。没有可存的就不给按钮。
			label := ""
			switch {
			case !a.conn.isSaved(m.id):
				label = "保存连接"
			case a.conn.liveUnsaved(m):
				label = "保存修改"
			}
			if label != "" && !m.naming && widget.Button(c.Key("mk-save-live"), a.t(), label).Clicked() {
				a.saveLive()
			}
			a.saveEnvButton(c, m)
			switch m.phase {
			case connConnected:
				if widget.Button(c.Key("mk-disconnect"), a.t(), "断开").Clicked() {
					a.disconnect()
				}
			case connConnecting:
				if widget.Button(c.Key("mk-cancel"), a.t(), "取消").Clicked() {
					a.cancelConnect()
				}
			default:
				if widget.Button(c.Key("mk-edit-conn"), a.t(), "编辑连接").Clicked() {
					a.editConn()
				}
				if widget.PrimaryButton(c.Key("mk-reconnect"), a.t(), "重新连接").Clicked() {
					a.connectStart(m, time.Now())
				}
			}
		})
		if m.naming {
			a.namingRow(c)
		}
		if m.failReason != "" && m.phase != connConnected {
			ui.Text(c, m.failReason).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
		if m.stream != nil && m.stream.Dropped() > 0 {
			ui.Text(c, msgDroppedOlder(m.stream.Dropped())).FontSize(a.t().Text.Meta).TextColor(t.Warning)
		}
		// 编辑过又「返回消息流」：顶栏写的是连着的那份，重新连接用的是表单
		// 里改过的那份。两者不一样时说一声，否则「重新连接」连去哪儿是个谜。
		if m.phase != connConnected && m.phase != connConnecting && m.form != m.liveForm {
			note := "参数改过了，重新连接时生效"
			if addr := a.connAddr(m.form); addr != "" && addr != m.liveAddr {
				note = "地址改成了 " + addr + "，重新连接后消息流从头开始"
			}
			ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
		}
	})
}

// namingRow is the header's second line while saving the live
// connection: its name (a saved one has it already), 保存, 取消, and why it
// cannot be saved.
func (a *app) namingRow(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if a.conn.isSaved(m.id) {
			ui.Text(c, msgWbSaveParts()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			ui.Spacer(c)
			a.namingButtons(c, m)
			return
		}
		ui.Text(c, "保存为").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		in := widget.TextInput(c.Key("mk-naming"), a.t(), &m.namingDraft).Width(280).
			Placeholder(a.connTitleOf(m.liveForm)).AutoFocus().Label("连接名")
		if m.namingErr != "" {
			in.Border(1, t.Danger)
		}
		if in.Changed() {
			m.namingErr = ""
		}
		switch {
		case in.Shortcut(0, ui.KeyEscape):
			a.cancelNaming()
		case in.Submitted():
			a.commitNaming()
		}
		a.namingButtons(c, m)
	})
	if m.namingErr != "" {
		ui.Text(c, m.namingErr).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
	}
	a.partNameRows(c, "mk-naming", m.liveForm, &m.parts)
}

func (a *app) namingButtons(c *ui.Context, m *connSession) {
	if widget.PrimaryButton(c.Key("mk-naming-ok"), a.t(), "保存").Clicked() {
		a.commitNaming()
	}
	if widget.Button(c.Key("mk-naming-cancel"), a.t(), "取消").Clicked() {
		m.cancelNaming()
	}
}

// subsPane is the subscriptions: each with its QoS and how many messages
// it caught. Choosing one narrows the stream to it; choosing it again shows
// everything.
//
// 订阅随连接保存，打开一条连接时表多半已经在那儿了，加订阅是少数时候的事：
// 输入行平时收在标题旁的 + 里，表是空的才直接摊开。行上的 QoS 是个小块，
// 点开就改——不用「点行展开编辑」，点行已经是筛选消息流。
func (a *app) subsPane(c *ui.Context, up bool) {
	t := c.Theme()
	m := a.conn.cur()
	var subs []session.SubRow
	if m.stream != nil {
		subs = m.stream.Subs()
	}
	adding := m.addingSub || len(subs) == 0
	ui.Column(c).Width(220).Shrink(0).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "订阅").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			ui.Spacer(c)
			if len(subs) > 0 && widget.IconButton(c.Key("mk-sub-add"), a.t(), msgAddSub(), widget.PlusIcon).MarginY(-3).Clicked() {
				m.addingSub = !m.addingSub
			}
		})
		for i, s := range subs {
			a.subRow(c, m, i, s)
		}
		if adding {
			a.addSubRow(c, m, len(subs) > 0)
		}
	})
}

// subRow is one subscription: its topic, its QoS chip and where it stands,
// the bell that pauses it and the × that drops it. 铃铛、×、QoS 断开时也在：
// 订阅表是连接的一部分，断开时也能整理，连上时按它订。
func (a *app) subRow(c *ui.Context, m *connSession, i int, s session.SubRow) {
	t := c.Theme()
	paused := s.State == session.SubPaused
	row := ui.Row(c.Key(fmt.Sprintf("mk-sub-%d", i))).Gap(6).Padding(8).Radius(t.Radius).AlignItems(ui.Center)
	if m.subFilter == s.Topic {
		row.Background(a.t().Fill.Chosen)
	} else {
		row.Background(a.t().Panel)
	}
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			topicText := ui.Text(c, s.Topic).FontSize(a.t().Text.Body).SingleLine()
			if paused {
				topicText.TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				topic := s.Topic
				// 字和上面的主题对齐：小块的底色只在指着时出现，平时让它的
				// 左内边距退到行外。
				a.qosChip(c, fmt.Sprintf("mk-sub-qos-%d", i), int(s.QoS), func(q int) { a.setSubQoS(topic, byte(q)) }).
					MarginStart(-a.t().Control.Chip.X)
				meta := ""
				switch s.State {
				case session.SubPending:
					meta = "· " + msgSubscribing()
				case session.SubPaused:
					meta = fmt.Sprintf("· %s · %d 条", msgSubPaused(), m.stream.SubCount(s.Topic))
				case session.SubGranted:
					meta = fmt.Sprintf("· %d 条", m.stream.SubCount(s.Topic))
					if s.Granted != s.QoS {
						meta = fmt.Sprintf("· %s · %d 条", msgGrantedQoS(s.Granted), m.stream.SubCount(s.Topic))
					}
				}
				if meta != "" {
					ui.Text(c, meta).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
				}
			})
			if s.State == session.SubDenied {
				ui.Text(c, s.Reason).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
		})
		bell, label := widget.BellIcon, msgSubOnHint()
		if paused {
			bell, label = widget.BellOffIcon, msgSubPausedHint()
		}
		if widget.ToggleIconButton(c.Key(fmt.Sprintf("mk-subtoggle-%d", i)), a.t(), label, bell, !paused).Clicked() {
			a.toggleSub(s.Topic)
		}
		if widget.IconButton(c.Key(fmt.Sprintf("mk-unsub-%d", i)), a.t(), "删除订阅 "+s.Topic, widget.CloseIcon).Clicked() {
			a.removeSub(s.Topic)
		}
	})
	if row.Clicked() {
		if m.subFilter == s.Topic {
			m.subFilter = ""
		} else {
			m.subFilter = s.Topic
		}
	}
}

// addSubRow is the line a subscription is added on: the topic, its QoS
// chip; 回车订阅。closable (there are subscriptions already) lets Esc fold
// it back into the +.
func (a *app) addSubRow(c *ui.Context, m *connSession, closable bool) {
	t := c.Theme()
	defer func() {
		if m.newSubErr != "" {
			ui.Text(c, m.newSubErr).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
		}
	}()
	box := ui.Row(c.Key("mk-newsub-box")).Gap(6).AlignItems(ui.Center).PaddingX(8).PaddingY(4).
		Background(a.t().Panel).Radius(t.Radius).Border(1, t.Border)
	switch {
	case m.newSubErr != "":
		box.BorderColor(t.Danger)
	case box.FocusWithin():
		box.BorderColor(t.Accent)
	}
	box.Children(func() {
		in := widget.TextInput(c.Key("mk-newsub"), a.t(), &m.newSub).Grow(1).MinWidth(0).
			Placeholder(msgNewSubHint()).Label("订阅主题").PaddingX(0).PaddingY(2).
			Border(0, ui.Color{}).Background(ui.Color{})
		if closable {
			in.AutoFocus()
		}
		if in.Changed() {
			m.newSubErr = ""
		}
		switch {
		case in.Submitted():
			if a.subscribe() {
				m.addingSub = false
			}
		case closable && in.Shortcut(0, ui.KeyEscape):
			m.addingSub, m.newSub, m.newSubErr = false, "", ""
		}
		a.qosChip(c, "mk-newsub-qos", m.newSubQoS, func(q int) { m.newSubQoS = q })
	})
}

// qosPicker is a compact QoS 0 / 1 / 2 menu.
func (a *app) qosPicker(c *ui.Context, key string, qos *int) {
	widget.Dropdown(c, a.t(), &a.dropdownState, key, fmt.Sprintf("QoS %d", *qos), qosEntries(*qos, func(q int) { *qos = q }))
}

// streamView is the messages, oldest first, sent and received together: the
// order is the context — 发了什么、回了什么.
func (a *app) streamView(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	shown := m.shownMessages()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "消息").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		if m.subFilter != "" {
			ui.Textf(c, "· 只看 %s", m.subFilter).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		}
	})
	if len(shown) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, "还没有消息").TextColor(t.TextMuted)
		})
		return
	}
	// 按 seq 认行：丢掉最旧的、换订阅过滤时，正在看的那几条不挪位。
	m.msgList.Key = func(row int) any { return shown[row].Seq }
	ui.List(c, &m.msgList, len(shown), func(row int) {
		msg := shown[row]
		r := ui.Row(c).Gap(8).PaddingX(8).PaddingY(6).Radius(t.Radius).AlignItems(ui.Center)
		if m.msgSel == msg.Seq {
			r.Background(a.t().Fill.Chosen)
		}
		r.Children(func() {
			ui.Text(c, msg.At.Format("15:04:05.000")).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine().Shrink(0)
			dir := ui.Text(c, dirLabel(msg.Dir)).FontSize(a.t().Text.Meta).Bold().Shrink(0)
			if msg.Dir == session.Sent {
				dir.TextColor(t.Accent)
			} else {
				dir.TextColor(t.Success)
			}
			ui.Text(c, msg.Topic).FontSize(a.t().Text.Body).SingleLine().Shrink(0)
			ui.Text(c, msg.View.Line).FontSize(a.t().Text.Meta).Font("monospace").TextColor(t.TextMuted).
				SingleLine().Shrink(1).MinWidth(0)
			if msg.Dir == session.Sent {
				st := ui.Text(c, pubLabel(msg)).FontSize(a.t().Text.Meta).SingleLine().Shrink(0)
				switch msg.Pub {
				case session.PubFailed:
					st.TextColor(t.Danger)
				default:
					st.TextColor(t.TextMuted)
				}
			}
		})
		if r.Clicked() {
			m.pickMsg(msg.Seq)
		}
	}).Grow(1).MinHeight(0)
}

// messageDetail is the whole of one message: its attributes, and the
// payload formatted. A sent message offers 「存成用例」 — it pairs with its
// reply (Stream.ReplyTo).
func (a *app) messageDetail(c *ui.Context, msg session.Record, up bool) {
	t := c.Theme()
	m := a.conn.cur()
	// 正文先算好：标题行的「复制」要用它。换了一条或换了显示方式才重算。
	if m.fullOf != m.stream || m.fullSeq != msg.Seq || m.fullAs != m.viewAs {
		m.fullOf, m.fullSeq, m.fullAs = m.stream, msg.Seq, m.viewAs
		m.fullText, m.fullErr = a.fullView(m, msg)
		m.copied = false
	}
	// 详情和消息流平分这一栏，正文在卡片里滚：不设上限的话，一条长消息
	// （比如带签名 URL 的）会把消息流挤到零高，再也点不回列表。
	a.card(c, ui.Column(c).Gap(6).Padding(10).Grow(1).MinHeight(0)).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, dirLabel(msg.Dir)).Bold()
			ui.Text(c, msg.Topic).Bold().SingleLine().Shrink(1).MinWidth(0)
			meta := fmt.Sprintf("QoS %d · %s", msg.QoS, msg.At.Format("15:04:05.000"))
			if msg.Retain {
				meta += " · retain"
			}
			if msg.Dir == session.Sent {
				meta += " · " + pubLabel(msg)
			}
			ui.Text(c, meta).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			a.viewAsChip(c, m, msg.Topic)
			if msg.Dir == session.Sent {
				_, ok := m.stream.ReplyTo(msg.Seq)
				b := widget.Button(c.Key("mk-save-case"), a.t(), "存成用例").Disabled(!ok)
				if !ok {
					b.Tooltip("这条之后还没收到消息：用例的一步是「发布 → 等回包」，缺回包")
				}
				if b.Clicked() {
					m.saving = true
				}
			}
			// 复制的是框里显示的那份（按「显示为」格式化过的），和看到的一致。
			icon, label := widget.CopyIcon, "复制消息内容"
			if m.copied {
				icon, label = widget.CheckIcon, msgCopied()
			}
			if widget.IconButton(c.Key("mk-detail-copy"), a.t(), label, icon).Clicked() {
				c.Services().WriteClipboard(m.fullText)
				m.copied = true
			}
			if widget.IconButton(c.Key("mk-detail-close"), a.t(), "收起详情", widget.CloseIcon).Clicked() {
				m.pickMsg(0)
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			a.messageBody(c, m, msg)
		})
	})
}

// messageBody is the scrolled part of the detail: properties, where the
// view comes from, and the payload formatted.
func (a *app) messageBody(c *ui.Context, m *connSession, msg session.Record) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		for _, k := range sortedKeys(msg.Props) {
			ui.Textf(c, "%s: %s", k, msg.Props[k]).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Selectable()
		}
		if len(msg.CorrelationData) > 0 {
			ui.Textf(c, "CorrelationData: %q", msg.CorrelationData).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Selectable()
		}
		if src := a.viewSource(m, msg.Topic); src != "" {
			ui.Text(c, src).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		}
		if m.fullErr != "" {
			ui.Text(c, m.fullErr).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
		}
		ui.Text(c, m.fullText).Font("monospace").FontSize(a.t().Text.Meta).Selectable()
	})
}

// dirLabel is 发 or 收.
func dirLabel(d session.Dir) string {
	if d == session.Sent {
		return "发"
	}
	return "收"
}

// pubLabel is where a sent message stands: 发送中, 已发出 (QoS 0),
// 已确认 (QoS ≥ 1), or why it failed.
func pubLabel(r session.Record) string {
	switch r.Pub {
	case session.PubPending:
		return msgSending()
	case session.PubFailed:
		return msgPubFailed(r.PubErr)
	}
	if r.QoS == 0 {
		return msgSent()
	}
	return msgAcked()
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// publishBox is pinned at the bottom while connected, like a chat's
// input: publishing never needs scrolling to find the box.
//
// 它是**一个**输入框，不是一排控件：一条消息就是「发到哪 + 发什么 + 怎么发」，
// 原来主题一个框、QoS 一个按钮、retain 一个勾、正文又一个框，四块各有各的
// 边框，读起来像一张表单。现在只有外面一道边框（聚焦时变强调色，和单个输入
// 框一样），里面自上而下：
//
//   - 主题：一行，前面一个淡的「发布到」，是这条消息的抬头；
//   - 正文：等宽、两行起随内容长到八行，占框里的主体；
//   - 底边一条工具行：QoS、retain 做成安静的小块，平时不抢眼，右边是
//     ⌘↵ 的提示和「发送」。和聊天输入框把附件、模型这些放在底边是同一个道理：
//     它们是这条消息的属性，不是另一个表单项。
//
// 里面的输入框都去掉了自己的边框和底色，否则就又回到「框里套框」。
func (a *app) publishBox(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	locked := a.liveLocked(m)
	protected := locked || m.unlocked
	_, encErr := a.encodePub(m)
	canSend := strings.TrimSpace(m.pubTopic) != "" && !locked && encErr == nil
	send := func() {
		if canSend {
			a.publish(time.Now())
		}
	}
	box := ui.Column(c.Key("mk-composer")).Background(a.t().Panel).Radius(a.t().Radius.Panel).Border(1, t.Border)
	if box.FocusWithin() {
		box.BorderColor(t.Accent)
	}
	box.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingX(12).PaddingY(6).Children(func() {
			ui.Text(c, "发布到").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
			topic := widget.TextInput(c.Key("mk-pub"), a.t(), &m.pubTopic).Grow(1).MinWidth(0).Placeholder("主题").
				Label("主题").PaddingX(0).PaddingY(2).Border(0, ui.Color{}).Background(ui.Color{})
			if topic.Submitted() || topic.Shortcut(ui.Cmd, ui.KeyEnter) {
				send()
			}
		})
		ui.Column(c).Height(1).Background(t.Border).Shrink(0).MarginX(12)
		// Lines 而不是 Height：TextArea 自带一个约五行的最小高度，写死的
		// 高度压不住它。两行起、随内容长到八行，和聊天输入框一样。
		body := widget.TextArea(c.Key("mk-body"), a.t(), &m.pubBody).MinHeight(0).Lines(2, 8).MinWidth(0).
			Font("monospace").Placeholder("消息内容").Label("消息内容").
			PaddingX(12).PaddingY(8).Border(0, ui.Color{}).Background(ui.Color{})
		if body.Shortcut(ui.Cmd, ui.KeyEnter) {
			send()
		}
		if encErr != nil {
			ui.Text(c, encErr.Error()).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap().PaddingX(12).PaddingY(2)
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingX(8).PaddingY(6).Children(func() {
			a.qosChip(c, "mk-pub-qos", m.pubQoS, func(q int) { m.pubQoS = q })
			a.flagChip(c, "mk-pub-retain", &m.pubRetain, "retain")
			a.pubFormatChip(c, m)
			ui.Spacer(c)
			if protected {
				ui.Checkbox(c.Key("mk-unlock"), &m.unlocked, msgUnlockThisRun()).Tooltip(msgUnlockHint())
			}
			ui.Text(c, "⌘↵ 发送").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
			if widget.PrimaryButton(c.Key("mk-pub-go"), a.t(), "发送").Disabled(!canSend).Clicked() {
				send()
			}
		})
	})
}

// qosChip is a QoS menu as a chip: of the composer, of a subscription
// row, of the line a subscription is added on. cur is the QoS shown, choose
// is told the one picked. It returns the chip, for the caller to place.
func (a *app) qosChip(c *ui.Context, key string, cur int, choose func(int)) ui.Element {
	b := widget.ChipButton(c.Key(key), a.t(), fmt.Sprintf("QoS %d", cur))
	b.Children(func() {
		ui.Textf(c, "QoS %d", cur).FontSize(a.t().Text.Meta).SingleLine()
		ui.Icon(c, widget.ChevronIcon).Size(10, 10)
	})
	widget.MenuButton(c, a.t(), &a.dropdownState, key, b, widget.MenuSpec{Title: "QoS", KeyPrefix: key + "-item-", Items: qosEntries(cur, choose)})
	return b
}

// qosEntries are the items of a QoS menu, cur checked, telling choose the
// one picked.
func qosEntries(cur int, choose func(int)) []widget.MenuItem {
	entries := make([]widget.MenuItem, 3)
	for q := range entries {
		label := fmt.Sprintf("QoS %d", q)
		entries[q] = widget.MenuItem{Key: label, Label: label, Checked: cur == q, Do: func() { choose(q) }}
	}
	return entries
}

// flagChip is an on/off flag as a chip (发布框的 retain、表单的设置组): a check box to
// assistive technology, a tinted chip to the eye.
func (a *app) flagChip(c *ui.Context, key string, on *bool, label string) ui.Element {
	b := widget.Chip(a.t(), ui.CheckboxBase(c.Key(key), on), *on).Label(label)
	b.Children(func() { ui.Text(c, label).FontSize(a.t().Text.Meta).SingleLine() })
	return b
}

// saveCasePanel turns the sent message selected and the reply after it
// into one step of a case: 发布这一条 → 等那一条 → 断言它的内容.
func (a *app) saveCasePanel(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	sent, ok := m.selected()
	if !ok {
		return
	}
	seq, ok := m.stream.ReplyTo(sent.Seq)
	if !ok {
		return
	}
	got, ok := m.stream.Get(seq)
	if !ok {
		return
	}
	a.card(c, ui.Column(c).Gap(8).Padding(10)).Children(func() {
		ui.Text(c, "存成用例").FontSize(a.t().Text.Title).Bold()
		ui.Textf(c, "发布 %s → 等待 %s → 断言回包内容", sent.Topic, got.Topic).
			FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		a.fieldRow(c, "用例名", func() {
			widget.TextInput(c.Key("mk-save-name"), a.t(), &m.caseName).Grow(1)
		})
		a.fieldRow(c, "存到", func() {
			widget.TextInput(c.Key("mk-save-file"), a.t(), &m.saveFile).Grow(1)
		})
		ui.Row(c).Gap(8).Children(func() {
			if widget.PrimaryButton(c.Key("mk-save-do"), a.t(), "保存并打开").Clicked() {
				m.saving = false
				a.section = "cases"
			}
			if widget.Button(c.Key("mk-save-cancel"), a.t(), "取消").Clicked() {
				m.saving = false
			}
		})
	})
}

// connList is the 连接 页's half of the sidebar: every connection,
// saved or not, each with where it stands, under a title whose + makes a
// new one.
//
// 没保存的连接也在这里：原来侧栏只列保存的，一条连着的未保存连接一旦切走
// 就再也点不回来。「⋯」和右键给连接或断开、复制、重命名、删除（见 connMenu）。
func (a *app) connList(c *ui.Context) {
	a.mock.ensure()
	m := &a.conn
	m.cur() // 选中的连接要是没了，先换成一条在的
	// 和画之前比，不和画完的 m.sel 比：菜单里的「复制」会自己换选中的连接，
	// 拿画完的比就会把它当成侧栏点了别的，又换回去。
	before := m.sel
	sel := before
	added := false
	a.listSidebar(c, &sel, func() {
		// 不叫「连接」：和导航项、连接按钮同名，一屏三个「连接」。
		added = a.listGroup(c, "所有连接", "新建连接", func() {
			for _, id := range m.ids() {
				a.connItem(c, id)
			}
		})
	})
	if added {
		a.newConn()
		return
	}
	if sel != before {
		m.choose(sel)
	}
}

// connItem is one connection in the sidebar: its name, 未保存 when it is
// not saved, a dot for where it stands once it was ever connected, and its
// menu — on 「⋯」 while the pointer is on the row, and on a right click.
// A double click renames it where it stands.
//
// 状态用圆点不用文字徽标：「已连接」「连接失败」一个就占五六十像素，侧栏
// 统共一百八十来宽，名字被挤成「已下线的 br…」。点的颜色和顶栏那颗一样
// （绿 / 琥珀 / 红 / 灰）。
//
// 不挂悬停提示：名字已经不被挤，提示只是一个半秒后冒出来的深色气泡，和
// 浅色的侧栏不搭，还盖住下一行。
//
// 「⋯」只在悬停时出现、占的是状态点的位置：常驻会让每一行都多一个按钮，
// 摆在状态点旁边又会把名字再挤一截。右键菜单还在，但没人会去猜右键。
func (a *app) connItem(c *ui.Context, id string) {
	t := c.Theme()
	m := &a.conn
	if m.sideRename == id {
		a.sideRenameRow(c, id)
		return
	}
	s := m.sessions[id]
	status, dot := "", ui.Color{}
	if s != nil {
		switch s.phase {
		case connConnected:
			status, dot = "已连接", t.Success
		case connConnecting:
			status, dot = "连接中", t.Warning
		case connFailed:
			status, dot = "连接失败", t.Danger
		case connDropped:
			status, dot = "已断开", t.TextMuted
		}
	}
	it := ui.SidebarItem(c, id, nil, m.title(id))
	menuOpen := m.menu.Shows(id)
	hover := it.Hovered() || menuOpen
	it.Children(func() {
		if !m.isSaved(id) {
			ui.Text(c, "未保存").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
		}
		if hover {
			more := widget.MoreButton(c, a.t(), &m.menu, id, "conn-more-"+id, "更多操作 "+m.title(id))
			a.connMenu(c, id, more)
		} else if status != "" {
			sideDot(c, dot, status)
		}
	})
	if it.RightClicked() {
		m.menu.Open(id)
	}
	if it.DoubleClicked() {
		a.startSideRename(id)
	}
}

// connMenu is a connection's menu while it shows, the same from 「⋯」 and
// a right click.
func (a *app) connMenu(c *ui.Context, id string, anchor ui.Element) {
	m := &a.conn
	if !m.menu.Shows(id) {
		return
	}
	// 连接和断开按状态二选一，放最前：这是对一条连接最常做的事。没有「编辑」：
	// 单击这一行就是表单；连着时不给改，断开后顶栏有「编辑连接」。
	var entries []widget.MenuItem
	s := m.session(id)
	switch {
	case s == nil:
	case s.phase == connConnected || s.phase == connConnecting:
		entries = append(entries, widget.MenuItem{Key: "drop", Label: "断开", Do: func() { a.dropSession(s) }})
	default:
		// 连上过的叫「重新连接」，和顶栏那个按钮同名。
		label := "连接"
		if s.hasSession() {
			label = "重新连接"
		}
		entries = append(entries, widget.MenuItem{Key: "connect", Label: label, Do: func() { a.connectStart(s, time.Now()) }})
	}
	entries = append(entries,
		widget.MenuItem{Key: "copy", Label: "复制", Do: func() { a.copyConn(id) }},
		widget.MenuItem{Key: "rename", Label: "重命名", Do: func() { a.startSideRename(id) }},
		widget.MenuItem{Key: "delete", Label: "删除", Danger: true, Do: func() { a.deleteConn(id) }})
	widget.MenuPopover(c, a.t(), &m.menu, id, anchor, widget.MenuSpec{Title: "连接操作", KeyPrefix: "conn-menu-", Items: entries, AlignEnd: true, EndFallback: a.sidebarW() - 22})
}

// sideRenameRow is a sidebar row turned into an input: Enter or a click
// elsewhere takes the name, Esc puts the row back, and a name that cannot be
// taken is said under it.
func (a *app) sideRenameRow(c *ui.Context, id string) {
	m := &a.conn
	// 输入框就是原来那一行的盒子（sideRowBox）：进入改名时下面的行不跳，
	// 名字也不往右挪。
	switch a.inPlaceInput(c, "side-rename-"+id, m.title(id), &m.sideDraft, sideRowBox(c.Theme()), &m.sideEdit, func(in ui.Element) {
		in.FillWidth().Label("连接名")
	}) {
	case editCancel, editEmpty:
		a.cancelSideRename()
	case editCommit:
		a.commitSideRename()
	}
}

// sideRowBox is a sidebar row's box, as ui.SidebarItem lays it out (padding
// Space(2) by Space(1.5), the theme's font): what a row turned into an input
// keeps. 改了侧栏行的样子要跟着改这里，TestInPlaceEditsKeepTheirBox 会先报。
func sideRowBox(t *ui.Theme) editBox { return editBox{padX: t.Space(2), padY: t.Space(1.5)} }
