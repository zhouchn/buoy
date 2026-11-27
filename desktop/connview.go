package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/session"
)

// --- 视图 -----------------------------------------------------------------

// connectPage is the 连接 page.
func (a *app) connectPage(c *ui.Context) {
	a.conn.ensure()
	m := a.conn.cur()
	//
	// 根节点按连接 ID 挂 key：几条连接用的是同一套控件，不分开的话光标、
	// 撤销记录、折叠的动画、消息列表的滚动位置会从一条连接串到另一条。
	ui.Column(c.Key("conn-" + m.id)).Fill().MinWidth(0).Gap(10).Children(func() {
		a.saveEnvPanel(c, m)
		if m.showsSession() {
			a.sessionView(c)
			return
		}
		a.connForm(c)
	})
}

// connForm is the page while not connected: the form, and under its
// button what is happening — 连接中…, or why it failed.
//
// 表单分两层：上面一张卡片是每次连接都要看一眼的（版本、传输、地址、身份），
// 下面是按主题收起来的高级参数。只属于 MQTT 5 的字段只在选了 5 时出现，
// TLS 只在 mqtts / wss 时出现，WebSocket 路径只在 ws / wss 时出现——
// 摆一个此刻不起作用的字段，等于让人去猜它为什么没效果。
func (a *app) connForm(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	busy := m.phase == connConnecting
	failed := m.phase == connFailed
	// 从消息流点「编辑连接」进来的：消息流还在后面等着。
	editing := m.editing && m.hasSession()

	// 高级参数全展开时比窗口高：整张表单放进滚动区，按钮跟在表单后面。
	// 标题不在这里：它在顶栏（pageHeading），不随表单滚走。
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).MaxWidth(560).Gap(8).Children(func() {
			for _, e := range []string{a.conn.loadErr, a.conn.saveErr} {
				if e != "" {
					ui.Text(c, e).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
				}
			}
			if m.note != "" {
				ui.Text(c, m.note).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
			}
			if !a.conn.isSaved(m.id) && !m.hasSession() {
				a.fillRow(c, m)
			}
			if l := a.fromEnvLabel(m.form.FromEnv); l != "" {
				ui.Text(c, l).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			}
			f := &m.form
			a.connectForm(c, "mk", &f.connDraft, &m.groups, formConcrete, busy, m.formErrField)
			a.connRow(c, "密码", func() { a.passwordInput(c, busy) })
			a.connRow(c, "自动重连", func() {
				ui.Checkbox(c.Key("mk-reconnect"), &f.AutoReconnect, "断开后自动重连").Disabled(busy)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(8, 0, 0, 0).Children(func() {
				if busy {
					ui.Spinner(c)
					ui.Text(c, "连接中…").TextColor(t.TextMuted)
					if ui.Button(c.Key("mk-cancel"), "取消").Clicked() {
						a.cancelConnect()
					}
					return
				}
				if ui.PrimaryButton(c.Key("mk-connect"), "连接").Clicked() {
					a.connectStart(m, time.Now())
				}
				// 已保存的连接叫「保存修改」，没有改动时点不了；新连接叫
				// 「保存连接」——连不上的 broker 也能先把参数存下来。
				label, unchanged := "保存连接", false
				if a.conn.isSaved(m.id) {
					label, unchanged = "保存修改", !a.conn.formChanged()
				}
				if ui.Button(c.Key("mk-save-conn"), label).Disabled(unchanged).Clicked() {
					a.saveConn()
				}
				a.saveEnvButton(c, m)
				if editing {
					ui.Spacer(c)
					if ui.Button(c.Key("mk-back-stream"), "返回消息流").Clicked() {
						a.backToStream()
					}
				}
			})
			// 改的是一条有消息流的连接：连上之后那些消息还在不在，按下之前
			// 就该知道。
			if editing {
				note := "地址没改，连接后消息流接着记"
				if !m.keepsStream() {
					note = "地址改了，连接后消息流从头开始"
				}
				ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
			}
			if m.formErr != "" {
				ui.Text(c, m.formErr).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
			if m.formNote != "" {
				ui.Text(c, m.formNote).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
			}
			if failed {
				ui.Text(c, "连接失败："+m.failReason).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
			}
		})
	})
}

// titlePadX and titlePadY are the padding of the title's button: the box
// its rename input keeps (inPlaceInput).
const (
	titlePadX float32 = 6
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

// passwordInput is the password, shown as dots until the eye inside its
// right end is pressed. 排查「用户名或密码错误」时，第一件事就是看清楚填的
// 到底是什么。
//
// 工具包的输入框没有放图标的位置：眼睛是叠在输入框右端的绝对定位按钮，
// 输入框右边让出同样宽的内边距。不自己画一个「长得像输入框」的外框，
// 是为了保住输入框原生的边框和聚焦描边。
//
// 光让内边距不够：工具包裁输入框的文字裁在边框内侧、不是内边距内侧，
// 内边距只管聚焦时光标别滚进去。没聚焦时长密码照样画进右边那一截、
// 从图标底下透出来。所以按钮自己铺一层和输入框同色的底，把那一截盖住；
// 上下各让 1 不盖边框。
func (a *app) passwordInput(c *ui.Context, busy bool) {
	const eye = 28 // 按钮边长
	t := c.Theme()
	m := a.conn.cur()
	// 已保存的密码显示成固定的一排点，不是一个字一个点：这时什么都没在输，
	// 点的个数只会告诉旁人密码有几位。点进框里，点就清掉、等着输新的；
	// 什么都没输就离开，还是用原来那个。输入时照旧一个字一个点——那是
	// 按键有没有生效的唯一反馈。
	masked := m.passKept && !m.passFocus
	value := &m.pass
	if masked {
		mask := passMask
		value = &mask
	}
	ui.Row(c).Grow(1).MinWidth(0).Children(func() {
		in := ui.TextInput(c.Key("mk-pass"), value).Grow(1).MinWidth(0).
			PaddingEnd(t.Space(1) + eye).Disabled(busy).Label("密码")
		// 保存的密码从不明文显示：眼睛只看这一次新输的。
		if !m.showPass || m.passKept {
			in.Password()
		}
		if m.passKept {
			in.Placeholder("已保存，输入以替换")
		}
		m.passFocus = in.Focused()
		if m.passKept && m.pass != "" {
			m.passKept = false // 开始输了：新密码替换保存的那个
		}
		label, icon := "显示密码", eyeIcon
		if m.showPass && !m.passKept {
			label, icon = "隐藏密码", eyeOffIcon
		}
		if m.passKept {
			label = "已保存的密码不显示"
		}
		b := ui.ButtonBase(c.Key("mk-pass-eye")).Absolute().Right(1).Top(1).Bottom(1).
			Width(eye + t.Space(1) - 1).Radius(t.Radius).Background(t.Surface).Center().
			Label(label).Tooltip(label).Disabled(m.passKept)
		b.Children(func() {
			col := t.TextMuted
			if b.Hovered() && !m.passKept {
				col = t.Text
			}
			ui.Icon(c, icon).Size(16, 16).TextColor(col)
		})
		if b.Clicked() {
			m.showPass = !m.showPass
		}
	})
}

// passMask is what a saved password shows as: the same row of dots, however
// long the password is.
const passMask = "\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022"

// connRow is one labelled row of the connection form. 它不用 fieldRow：
// 那边 72 的标签宽装不下 Session Expiry、Topic Alias Max 这些协议原名，而
// 这些名字要按原样写——它们就是 broker 文档和抓包里出现的那个词。
//
// 每行至少一个输入框高：勾选框那几行本来矮一截，夹在输入框行之间行距忽大
// 忽小。
func (a *app) connRow(c *ui.Context, label string, build func()) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(32).Children(func() {
		ui.Text(c, label).Width(112).Shrink(0).FontSize(a.t().Text.Body).TextColor(c.Theme().TextMuted)
		build()
	})
}

// connGroup is the body of an advanced group. 不缩进：标签和上面基本参数的
// 标签对齐同一列，组的范围靠标题和分隔线已经看得出来。
//
// ui.Collapsible 的内容区自带 Space(5.5) 的起始内边距（为了和箭头后的标题
// 对齐），而且没有开口改它；这里用等量的负外边距抵掉。
func (a *app) connGroup(c *ui.Context, build func()) {
	ui.Column(c).Gap(8).Padding(4, 0, 10, 0).MarginStart(-c.Theme().Space(5.5)).Children(build)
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
			lf := m.liveForm
			addr := fmt.Sprintf("%s · MQTT %s", lf.addr(), mqttVersions[lf.protocol])
			if lf.username != "" {
				addr += " · " + lf.username
			}
			ui.Text(c, addr).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			// 连上之后才知道这条值不值得留：没保存的连接在这里存。已保存的
			// 在这一页没有可改的东西，不给按钮。
			if !a.conn.isSaved(m.id) && !m.naming {
				if ui.Button(c.Key("mk-save-live"), "保存连接").Clicked() {
					a.startNaming()
				}
			}
			a.saveEnvButton(c, m)
			switch m.phase {
			case connConnected:
				if ui.Button(c.Key("mk-disconnect"), "断开").Clicked() {
					a.disconnect()
				}
			case connConnecting:
				if ui.Button(c.Key("mk-cancel"), "取消").Clicked() {
					a.cancelConnect()
				}
			default:
				if ui.Button(c.Key("mk-edit-conn"), "编辑连接").Clicked() {
					a.editConn()
				}
				if ui.PrimaryButton(c.Key("mk-reconnect"), "重新连接").Clicked() {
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
			if m.form.addr() != m.liveForm.addr() {
				note = "地址改成了 " + m.form.addr() + "，重新连接后消息流从头开始"
			}
			ui.Text(c, note).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Wrap()
		}
	})
}

// namingRow is the header's second line while saving the live
// connection: its name, 保存, 取消, and why a name cannot be taken.
func (a *app) namingRow(c *ui.Context) {
	t := c.Theme()
	m := a.conn.cur()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "保存为").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		in := ui.TextInput(c.Key("mk-naming"), &m.namingDraft).Width(280).
			Placeholder(m.liveForm.host).AutoFocus().Label("连接名")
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
		if ui.PrimaryButton(c.Key("mk-naming-ok"), "保存").Clicked() {
			a.commitNaming()
		}
		if ui.Button(c.Key("mk-naming-cancel"), "取消").Clicked() {
			a.cancelNaming()
		}
		if m.namingErr != "" {
			ui.Text(c, m.namingErr).FontSize(a.t().Text.Meta).TextColor(t.Danger)
		}
	})
}

// subsPane is the subscriptions: each with its QoS and how many messages
// it caught. Choosing one narrows the stream to it; choosing it again shows
// everything.
func (a *app) subsPane(c *ui.Context, up bool) {
	t := c.Theme()
	m := a.conn.cur()
	ui.Column(c).Width(220).Shrink(0).Gap(6).Children(func() {
		ui.Text(c, "订阅").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		var subs []session.SubRow
		if m.stream != nil {
			subs = m.stream.Subs()
		}
		for i, s := range subs {
			s := s
			row := ui.Row(c.Key(fmt.Sprintf("mk-sub-%d", i))).Gap(6).Padding(8).Radius(t.Radius).AlignItems(ui.Center)
			if m.subFilter == s.Topic {
				row.Background(chosenBg(t))
			} else {
				row.Background(a.t().Panel)
			}
			row.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, s.Topic).FontSize(a.t().Text.Body).SingleLine()
					switch s.State {
					case session.SubPending:
						ui.Textf(c, "QoS %d · %s", s.QoS, msgSubscribing()).
							FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
					case session.SubDenied:
						ui.Text(c, s.Reason).FontSize(a.t().Text.Meta).TextColor(t.Danger).Wrap()
					default:
						ui.Textf(c, "QoS %d · %d 条", s.Granted, m.stream.SubCount(s.Topic)).
							FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
					}
				})
				if up {
					x := ui.ButtonBase(c.Key(fmt.Sprintf("mk-unsub-%d", i))).Size(20, 20).Radius(t.Radius).
						Label("取消订阅 " + s.Topic).Tooltip("取消订阅")
					x.Children(func() { ui.Text(c, "×").TextColor(t.TextMuted) })
					if x.Clicked() {
						a.unsubscribe(s.Topic)
					}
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
		if len(subs) == 0 {
			ui.Text(c, "还没有订阅").FontSize(a.t().Text.Meta).TextColor(t.TextMuted)
		}
		if up {
			ui.TextInput(c.Key("mk-newsub"), &m.newSub).FillWidth().Placeholder("devices/+/status")
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				a.qosPicker(c, "mk-newsub-qos", &m.newSubQoS)
				if ui.Button(c.Key("mk-sub-go"), "订阅").Disabled(strings.TrimSpace(m.newSub) == "").Clicked() {
					a.subscribe()
				}
			})
		}
	})
}

// chosenBg is the face of a chosen row: the text color, thin, as the
// sidebar's chosen item. Selection 带着强调色，大块铺在一行上读起来像报错。
func chosenBg(t *ui.Theme) ui.Color { return t.Text.Alpha(0.10) }

// qosPicker is a compact QoS 0 / 1 / 2 menu.
func (a *app) qosPicker(c *ui.Context, key string, qos *int) {
	a.dropdown(c, key, fmt.Sprintf("QoS %d", *qos), qosEntries(qos))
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
	ui.List(c, &m.msgList, len(shown), func(row int) {
		msg := shown[row]
		r := ui.Row(c).Gap(8).PaddingX(8).PaddingY(6).Radius(t.Radius).AlignItems(ui.Center)
		if m.msgSel == msg.Seq {
			r.Background(chosenBg(t))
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
			if m.msgSel == msg.Seq {
				m.msgSel = 0
			} else {
				m.msgSel = msg.Seq
			}
			m.saving = false
		}
	}).Grow(1).MinHeight(0)
}

// messageDetail is the whole of one message: its attributes, and the
// payload formatted. A sent message offers 「存成用例」 — it pairs with its
// reply (Stream.ReplyTo).
func (a *app) messageDetail(c *ui.Context, msg session.Record, up bool) {
	t := c.Theme()
	m := a.conn.cur()
	a.card(c, ui.Column(c).Gap(6).Padding(10)).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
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
			if msg.Dir == session.Sent {
				_, ok := m.stream.ReplyTo(msg.Seq)
				b := ui.Button(c.Key("mk-save-case"), "存成用例").Disabled(!ok)
				if !ok {
					b.Tooltip("这条之后还没收到消息：用例的一步是「发布 → 等回包」，缺回包")
				}
				if b.Clicked() {
					m.saving = true
				}
			}
		})
		for _, k := range sortedKeys(msg.Props) {
			ui.Textf(c, "%s: %s", k, msg.Props[k]).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Selectable()
		}
		if len(msg.CorrelationData) > 0 {
			ui.Textf(c, "CorrelationData: %q", msg.CorrelationData).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Selectable()
		}
		if msg.View.Err != "" {
			ui.Text(c, msg.View.Err).FontSize(a.t().Text.Meta).TextColor(t.Warning).Wrap()
		}
		if m.fullOf != m.stream || m.fullSeq != msg.Seq {
			m.fullOf, m.fullSeq, m.fullText = m.stream, msg.Seq, m.stream.Full(msg.Seq)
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
	locked := m.form.Protected && !m.unlocked
	canSend := strings.TrimSpace(m.pubTopic) != "" && !locked
	send := func() {
		if canSend {
			a.publish(time.Now())
		}
	}
	box := ui.Column(c.Key("mk-composer")).Background(a.t().Panel).Radius(t.Radius+2).Border(1, t.Border)
	if box.FocusWithin() {
		box.BorderColor(t.Accent)
	}
	box.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingX(12).PaddingY(6).Children(func() {
			ui.Text(c, "发布到").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
			topic := ui.TextInput(c.Key("mk-pub"), &m.pubTopic).Grow(1).MinWidth(0).Placeholder("主题").
				Label("主题").PaddingX(0).PaddingY(2).Border(0, ui.Color{}).Background(ui.Color{})
			if topic.Submitted() || topic.Shortcut(ui.Cmd, ui.KeyEnter) {
				send()
			}
		})
		ui.Column(c).Height(1).Background(t.Border).Shrink(0).MarginX(12)
		// Lines 而不是 Height：TextArea 自带一个约五行的最小高度，写死的
		// 高度压不住它。两行起、随内容长到八行，和聊天输入框一样。
		body := ui.TextArea(c.Key("mk-body"), &m.pubBody).MinHeight(0).Lines(2, 8).MinWidth(0).
			Font("monospace").Placeholder("消息内容").Label("消息内容").
			PaddingX(12).PaddingY(8).Border(0, ui.Color{}).Background(ui.Color{})
		if body.Shortcut(ui.Cmd, ui.KeyEnter) {
			send()
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingX(8).PaddingY(6).Children(func() {
			a.qosChip(c, "mk-pub-qos", &m.pubQoS)
			a.flagChip(c, "mk-pub-retain", &m.pubRetain, "retain")
			ui.Spacer(c)
			if m.form.Protected {
				ui.Checkbox(c.Key("mk-unlock"), &m.unlocked, msgUnlockThisRun()).Tooltip(msgUnlockHint())
			}
			ui.Text(c, "⌘↵ 发送").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
			if ui.PrimaryButton(c.Key("mk-pub-go"), "发送").Disabled(!canSend).Clicked() {
				send()
			}
		})
	})
}

// chip is the quiet face of a control on the composer's bottom edge: no
// border, a tint while the pointer is on it, the accent while on.
func chip(t *ui.Theme, b ui.Element, on bool) ui.Element {
	b = b.PaddingX(8).PaddingY(4).Radius(t.Radius).Gap(4)
	switch {
	case on:
		b.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
	case b.Hovered():
		b.Background(t.Text.Alpha(0.08)).TextColor(t.Text)
	default:
		b.TextColor(t.TextMuted)
	}
	return b
}

// qosChip is the QoS menu as a chip of the composer.
func (a *app) qosChip(c *ui.Context, key string, qos *int) {
	t := c.Theme()
	b := chip(t, ui.ButtonBase(c.Key(key)), false).Label(fmt.Sprintf("QoS %d", *qos))
	b.Children(func() {
		ui.Textf(c, "QoS %d", *qos).FontSize(a.t().Text.Meta).SingleLine()
		ui.Icon(c, chevronIcon).Size(10, 10)
	})
	m := &a.dropdownState
	b.Role(ui.RoleMenuButton).Expanded(m.owner == key)
	if b.Clicked() {
		m.toggle(key)
	}
	a.menuPopover(c, m, key, b, menuSpec{title: "QoS", keyPrefix: key + "-item-", entries: qosEntries(qos)})
}

// qosEntries are the items of a QoS menu, choosing into *qos.
func qosEntries(qos *int) []menuEntry {
	entries := make([]menuEntry, 3)
	for q := range entries {
		label := fmt.Sprintf("QoS %d", q)
		entries[q] = menuEntry{key: label, label: label, checked: *qos == q, do: func() { *qos = q }}
	}
	return entries
}

// flagChip is an on/off flag as a chip of the composer: a check box to
// assistive technology, a tinted chip to the eye.
func (a *app) flagChip(c *ui.Context, key string, on *bool, label string) {
	t := c.Theme()
	b := chip(t, ui.CheckboxBase(c.Key(key), on), *on).Label(label)
	b.Children(func() { ui.Text(c, label).FontSize(a.t().Text.Meta).SingleLine() })
}

// chevronIcon is the small 「⌄」 of a menu chip.
var chevronIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" width="10" height="10">
<path d="M2 3.5 L5 6.5 L8 3.5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))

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
			ui.TextInput(c.Key("mk-save-name"), &m.caseName).Grow(1)
		})
		a.fieldRow(c, "存到", func() {
			ui.TextInput(c.Key("mk-save-file"), &m.saveFile).Grow(1)
		})
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c.Key("mk-save-do"), "保存并打开").Clicked() {
				m.saving = false
				a.section = "cases"
			}
			if ui.Button(c.Key("mk-save-cancel"), "取消").Clicked() {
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
	menuOpen := m.menu.owner == id
	hover := it.Hovered() || menuOpen
	it.Children(func() {
		if !m.isSaved(id) {
			ui.Text(c, "未保存").FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Shrink(0)
		}
		if hover {
			more := a.moreButton(c, &m.menu, id, "conn-more-"+id, "更多操作 "+m.title(id))
			a.connMenu(c, id, more)
		} else if status != "" {
			ui.Column(c).Size(8, 8).Radius(4).Shrink(0).Background(dot).Label(status)
		}
	})
	if it.RightClicked() {
		m.menu.open(id)
	}
	if it.DoubleClicked() {
		a.startSideRename(id)
	}
}

// connMenu is a connection's menu while it shows, the same from 「⋯」 and
// a right click.
func (a *app) connMenu(c *ui.Context, id string, anchor ui.Element) {
	m := &a.conn
	if m.menu.owner != id {
		return
	}
	// 连接和断开按状态二选一，放最前：这是对一条连接最常做的事。没有「编辑」：
	// 单击这一行就是表单；连着时不给改，断开后顶栏有「编辑连接」。
	var entries []menuEntry
	s := m.session(id)
	switch {
	case s == nil:
	case s.phase == connConnected || s.phase == connConnecting:
		entries = append(entries, menuEntry{key: "drop", label: "断开", do: func() { a.dropSession(s) }})
	default:
		// 连上过的叫「重新连接」，和顶栏那个按钮同名。
		label := "连接"
		if s.hasSession() {
			label = "重新连接"
		}
		entries = append(entries, menuEntry{key: "connect", label: label, do: func() { a.connectStart(s, time.Now()) }})
	}
	entries = append(entries,
		menuEntry{key: "copy", label: "复制", do: func() { a.copyConn(id) }},
		menuEntry{key: "rename", label: "重命名", do: func() { a.startSideRename(id) }},
		menuEntry{key: "delete", label: "删除", danger: true, do: func() { a.deleteConn(id) }})
	a.menuPopover(c, &m.menu, id, anchor, menuSpec{title: "连接操作", keyPrefix: "conn-menu-", entries: entries, rowEnd: true})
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
