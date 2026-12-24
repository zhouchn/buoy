package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/desktop/widget"
)

// 客户端页（spec 2026-12-23-catalog-client-first）：侧栏只列客户端，接入点在
// 客户端的表单里管理。它是矩阵、工作台共用的底层数据，所以独立成侧栏一项，不
// 挂在其中任何一个下面。

func msgNoClientMatch() string { return "没有符合筛选的客户端" }
func msgNoClients() string     { return "还没有客户端" }
func msgNoClientsHint() string {
	return "客户端是登录 broker 的身份：用户名、密码、Client ID"
}
func msgSaved() string        { return "已保存" }
func msgUsedBy() string       { return "被谁使用" }
func msgUsedByNobody() string { return "还没有被使用" }

// catalogState is the 客户端 page: how the clients are grouped and
// filtered, the client shown, and the endpoint being edited inside it.
type catalogState struct {
	// groupKey is what the client list is grouped by: a tag of the
	// endpoints, or groupByRole; "" is the workspace's matrixGroupBy.
	groupKey string
	// flat is 不分组: one plain list.
	flat bool
	// filter narrows the client list (see clientMatches).
	filter string
	menu   widget.MenuState
	// selClient is the client shown; cl is its form.
	selClient string
	cl        clientEditing
	// ep is the endpoint form open inside the client form; one at a time.
	ep endpointEditing
	// revealEP scrolls the endpoint form into view on the next frame.
	revealEP bool
	// probe is what checking the endpoint being edited last found; probeCh
	// is where the check in flight hands it in.
	probe   string
	probeCh chan string
}

// catalogList is the section list of the 客户端 page: the clients, with
// how they are grouped, and +, on the title's row.
func (a *app) catalogList(c *ui.Context) {
	t := c.Theme()
	loaded := a.lib != nil && a.lib.Cfg != nil
	ui.Column(c).Padding(t.Space(2), t.Space(2), 0, t.Space(2)).Gap(t.Space(1)).Shrink(0).Children(func() {
		ui.Row(c).AlignItems(ui.Center).PaddingStart(t.Space(2)).Children(func() {
			ui.Text(c, a.listTitle(loaded)).FontWeight(600).Grow(1).SingleLine()
			if !loaded {
				return
			}
			a.groupMenu(c)
			if widget.IconButton(c.Key("cl-new"), a.t(), msgNewClient(), widget.PlusIcon).Clicked() {
				a.leaveClient(a.newClient)
			}
		})
		if loaded && a.showsFilter() {
			widget.TextInput(c.Key("cat-filter"), a.t(), &a.catalog.filter).Placeholder(msgFilterHint()).Label(msgFilterHint()).FillWidth()
		}
	})
	if !loaded {
		return
	}
	a.catalogShow()
	a.clientList(c)
}

// catalogTitle is the page's title: the client shown, by its saved name. 正在
// 改的名字存了才算，标题不跟着一个字一个字地跳。
func (a *app) catalogTitle() string {
	if a.lib == nil || a.lib.Cfg == nil {
		return sectionLabel("catalog")
	}
	a.catalogShow() // 标题比页面先画：没先选好，它会慢一帧
	e := &a.catalog.cl
	if cl, ok := a.lib.Cfg.Client(e.of); ok {
		return cl.DisplayName()
	}
	if e.open {
		return msgNewClient()
	}
	return sectionLabel("catalog")
}

// catalogPage is the 客户端 page's main area: the selected client's form
// and who uses it.
func (a *app) catalogPage(c *ui.Context) {
	if a.lib == nil || a.lib.Cfg == nil {
		return
	}
	a.catalogShow()
	a.clientPage(c)
}

// catalogShow makes the page show something: with no form open, the client
// selected before, or else the first one listed. 有条目时打开就看得到内容，
// 不用再点一次；删掉一个之后也接着显示下一个。
//
// 列表和页面都先调它：侧栏收起时只画页面，侧栏开着时列表先画，要先选好才有
// 高亮。正在填新客户端时表单是开着的，不会被换掉。
func (a *app) catalogShow() {
	cfg := a.lib.Cfg
	if e := &a.catalog.cl; e.open {
		if cl, ok := cfg.Client(e.of); ok {
			e.takeAllowed(cl)
		}
		return
	}
	if _, ok := cfg.Client(a.catalog.selClient); ok {
		a.openClient(a.catalog.selClient)
		return
	}
	a.catalog.selClient = ""
	if gs := a.clientGroups(); len(gs) > 0 {
		a.openClient(gs[0].clients[0].ID)
	} else if len(cfg.Clients) > 0 { // 全被筛掉了，右边照样有内容
		a.openClient(cfg.Clients[0].ID)
	}
}

// catalogDirty reports whether the client form, or the endpoint form inside
// it, holds edits not saved. 切到别的页不丢表单。
func (a *app) catalogDirty() bool { return a.catalog.ep.changed() || a.catalog.cl.changed() }

// leaveEndpoint runs apply, which replaces the endpoint form, after a yes
// when that holds edits not saved.
func (a *app) leaveEndpoint(apply func()) {
	e := &a.catalog.ep
	name := e.name
	if name == "" {
		name = msgNewEndpointName()
	}
	a.leaveForm(e.changed(), name, apply)
}

// leaveClient runs apply, which replaces the client form and the endpoint
// form inside it, after a yes when either holds edits not saved.
func (a *app) leaveClient(apply func()) {
	e := &a.catalog.cl
	name := e.name
	if name == "" {
		name = msgNewClientName()
	}
	if !e.changed() && a.catalog.ep.changed() { // 只改了里面的接入点：问的是它
		a.leaveEndpoint(apply)
		return
	}
	a.leaveForm(a.catalogDirty(), name, apply)
}

// catalogEmpty is the page with nothing to show: what goes here, and the
// button that makes the first one.
func (a *app) catalogEmpty(c *ui.Context, key, title, hint, label string, create func()) {
	ui.Column(c).Fill().Center().Gap(8).Children(func() {
		ui.Text(c, title).FontSize(a.t().Text.Title).Bold()
		ui.Text(c, hint).TextColor(c.Theme().TextMuted).Wrap()
		if widget.PrimaryButton(c.Key(key), a.t(), label).Margin(8, 0, 0, 0).Clicked() {
			create()
		}
	})
}

// usedByList draws who refers to the thing shown.
func (a *app) usedByList(c *ui.Context, key string, users []catalogUser) {
	a.formCard(c, func() {
		a.labeledRow(c, msgUsedBy(), "", func() {
			if len(users) == 0 {
				ui.Row(c).MinHeight(32).AlignItems(ui.Center).Children(func() {
					ui.Text(c, msgUsedByNobody()).TextColor(c.Theme().TextMuted)
				})
				return
			}
			a.userLinks(c, key, users)
		})
	})
}

// userLinks draws one link per user, which goes there when clicked.
func (a *app) userLinks(c *ui.Context, key string, users []catalogUser) {
	ui.Column(c).Gap(2).PaddingY(5).Children(func() {
		for i, u := range users {
			if a.linkButton(c.Key(key+"-user-"+u.kind+"-"+itoa(i)), u.kind+" · "+u.name).AlignSelf(ui.Start).Clicked() && u.open != nil {
				u.open()
			}
		}
	})
}

// tagRows edits tags: one key and value per row, a × to drop it, and 添加
// for another. 接入点和客户端的标签是同一个样子。
func (a *app) tagRows(c *ui.Context, key string, tags *[]tagRow) {
	a.labeledRow(c, msgTags(), "", func() {
		drop := -1
		for i := range *tags {
			r := &(*tags)[i]
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				widget.TextInput(c.Key(key+"-tagk-"+itoa(i)), a.t(), &r.key).Width(140).Placeholder(msgTagKey()).Label(msgTagKey())
				widget.TextInput(c.Key(key+"-tagv-"+itoa(i)), a.t(), &r.value).Grow(1).MinWidth(0).Placeholder(msgTagValue()).Label(msgTagValue())
				if widget.IconButton(c.Key(key+"-tagdel-"+itoa(i)), a.t(), "删除标签", widget.CloseIcon).Clicked() {
					drop = i
				}
			})
		}
		if drop >= 0 {
			*tags = slices.Delete(*tags, drop, drop+1)
		}
		if a.addRow(c, key+"-tagadd", msgAddTag(), len(*tags)) {
			*tags = append(*tags, tagRow{})
		}
	})
}

func msgTagDup(k string) string { return fmt.Sprintf("标签 %s 写了两次", k) }

// tagsOf is rows as tags, nil when there are none, or an error for a doubled
// key. 空行当没写；键合不合法由接入点、客户端自己的 Validate 说。
func tagsOf(rows []tagRow) (config.Tags, error) {
	var tags config.Tags
	for _, r := range rows {
		k, v := strings.TrimSpace(r.key), strings.TrimSpace(r.value)
		if k == "" && v == "" {
			continue
		}
		if _, dup := tags[k]; dup {
			return nil, errors.New(msgTagDup(k))
		}
		if tags == nil {
			tags = config.Tags{}
		}
		tags[k] = v
	}
	return tags, nil
}

// catalogUser is one user of an endpoint or a client, and how to go to it.
type catalogUser struct {
	kind, name string
	open       func()
}
