package main

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/widget"
)

// 连接信息页（spec 2026-12-22 §5.7）：接入点与客户端两个分页。它是矩阵、
// 工作台共用的底层数据，所以独立成侧栏一项，不挂在其中任何一个下面。

func msgCatalogEndpoints() string { return "接入点" }
func msgCatalogClients() string   { return "客户端" }
func msgNoEndpoints() string      { return "还没有接入点" }
func msgNoEndpointsHint() string {
	return "接入点是 broker 的地址，工作台和矩阵都从这里选"
}
func msgNoEndpointMatch() string { return "没有符合筛选的接入点" }
func msgNoMatchHint() string     { return "换个筛选条件，或者新建一个" }
func msgNoClients() string       { return "还没有客户端" }
func msgNoClientsHint() string {
	return "客户端是登录 broker 的身份：用户名、密码、Client ID"
}
func msgSaved() string        { return "已保存" }
func msgUsedBy() string       { return "被谁使用" }
func msgUsedByNobody() string { return "还没有被使用" }

const (
	catEndpoints = iota
	catClients
)

// catalogState is the 连接信息 page: which tab, how the endpoints are
// grouped and filtered, what is selected and being edited.
type catalogState struct {
	tab int
	// groupKey is the tag the endpoint list is grouped by; "" is the
	// workspace's matrixGroupBy.
	groupKey string
	// flat is 不分组: one plain list.
	flat bool
	// filter narrows the endpoint list: key:value, or a bare word matched
	// against names, hosts and tag values.
	filter string
	menu   widget.MenuState
	// sel is the endpoint shown; ep is its form.
	sel string
	ep  endpointEditing
	// selClient is the client shown; cl is its form.
	selClient string
	cl        clientEditing
	// probe is what checking the shown endpoint last found; probeCh is
	// where the check in flight hands it in.
	probe   string
	probeCh chan string
}

// catalogList is the section list of the 连接信息 page: the tab switch, then
// the endpoints grouped by tag or the clients.
func (a *app) catalogList(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Padding(t.Space(2)).Gap(t.Space(2)).Shrink(0).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			widget.Segmented(c.Key("cat-tab"), a.t(), &a.catalog.tab, msgCatalogEndpoints(), msgCatalogClients())
			ui.Spacer(c)
			if a.lib != nil && a.lib.Cfg != nil && a.catalog.tab == catEndpoints {
				a.groupMenu(c)
			}
		})
		if a.lib != nil && a.lib.Cfg != nil && a.catalog.tab == catEndpoints && a.showsFilter() {
			widget.TextInput(c.Key("cat-filter"), a.t(), &a.catalog.filter).Placeholder(msgFilterHint()).Label(msgFilterHint()).FillWidth()
		}
	})
	if a.lib == nil || a.lib.Cfg == nil {
		return
	}
	a.catalogShow()
	switch a.catalog.tab {
	case catEndpoints:
		a.endpointList(c)
	case catClients:
		a.clientList(c)
	}
}

// catalogPage is the 连接信息 page's main area: the selected endpoint's or
// client's form and who uses it.
func (a *app) catalogPage(c *ui.Context) {
	if a.lib == nil || a.lib.Cfg == nil {
		return
	}
	a.catalogShow()
	switch a.catalog.tab {
	case catEndpoints:
		a.endpointPage(c)
	case catClients:
		a.clientPage(c)
	}
}

// catalogShow makes the page show something: with no form open, the entry
// selected before, or else the first one listed. 有条目时打开就看得到内容，
// 不用再点一次；删掉一个之后也接着显示下一个。
//
// 列表和页面都先调它：侧栏收起时只画页面，侧栏开着时列表先画，要先选好才有
// 高亮。正在填新条目时表单是开着的，不会被换掉。
func (a *app) catalogShow() {
	cfg := a.lib.Cfg
	switch a.catalog.tab {
	case catEndpoints:
		if a.catalog.ep.open {
			return
		}
		if _, ok := cfg.Endpoint(a.catalog.sel); ok {
			a.openEndpoint(a.catalog.sel)
			return
		}
		a.catalog.sel = ""
		for _, g := range a.endpointGroups() {
			if len(g.eps) > 0 {
				a.openEndpoint(g.eps[0].ID)
				return
			}
		}
	case catClients:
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
		if len(cfg.Clients) > 0 {
			a.openClient(cfg.Clients[0].ID)
		}
	}
}

// catalogDirty reports whether either form holds edits not saved. 切分页、
// 切到别的页都不丢表单，所以两边可能同时有没存的。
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

// leaveClient is the same for the client form.
func (a *app) leaveClient(apply func()) {
	e := &a.catalog.cl
	name := e.name
	if name == "" {
		name = msgNewClientName()
	}
	a.leaveForm(e.changed(), name, apply)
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

// saveButtons is a form's 保存 and, for a saved entry, 放弃修改, with 已保存
// beside them once saved until the next edit; it reports which was clicked.
// edited is whether saving has anything to save, changed whether discarding
// has anything to drop. 没改动时都点不了，和环境抽屉一样；新条目（isNew）没改过
// 也能存。
func (a *app) saveButtons(c *ui.Context, key, label string, isNew, edited, changed bool, saved *bool) (save, discard bool) {
	if edited {
		*saved = false // 改过再改回去，也不再说刚存过
	}
	save = widget.PrimaryButton(c.Key(key+"-save"), a.t(), label).Disabled(!isNew && !edited).Clicked()
	if !isNew {
		discard = widget.Button(c.Key(key+"-discard"), a.t(), msgDiscard()).Disabled(!changed).Clicked()
	}
	if *saved {
		ui.Text(c, msgSaved()).FontSize(a.t().Text.Meta).TextColor(c.Theme().TextMuted)
	}
	return save, discard
}

// usedByList draws who refers to the thing shown: one link per user, which
// goes there when clicked.
func (a *app) usedByList(c *ui.Context, key string, users []catalogUser) {
	a.formCard(c, func() {
		a.labeledRow(c, msgUsedBy(), "", func() {
			if len(users) == 0 {
				ui.Row(c).MinHeight(32).AlignItems(ui.Center).Children(func() {
					ui.Text(c, msgUsedByNobody()).TextColor(c.Theme().TextMuted)
				})
				return
			}
			ui.Column(c).Gap(2).PaddingY(5).Children(func() {
				for i, u := range users {
					if a.linkButton(c.Key(key+"-user-"+u.kind+"-"+itoa(i)), u.kind+" · "+u.name).AlignSelf(ui.Start).Clicked() && u.open != nil {
						u.open()
					}
				}
			})
		})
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

// catalogUser is one user of an endpoint or a client, and how to go to it.
type catalogUser struct {
	kind, name string
	open       func()
}
