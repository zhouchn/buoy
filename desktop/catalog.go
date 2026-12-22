package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/widget"
)

// 连接信息页（spec 2026-12-22 §5.7）：接入点与客户端两个分页。它是矩阵、
// 工作台、参数集共用的底层数据，所以独立成侧栏一项，不挂在其中任何一个下面。

func msgCatalogEndpoints() string { return "接入点" }
func msgCatalogClients() string   { return "客户端" }
func msgCatalogPickHint() string  { return "在左边选一个，或点 + 新建" }
func msgUsedBy() string           { return "被谁使用" }
func msgUsedByNobody() string     { return "还没有被使用" }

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
	// filter narrows the endpoint list: key:value, or a bare word matched
	// against names and hosts.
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
		widget.Segmented(c.Key("cat-tab"), a.t(), &a.catalog.tab, msgCatalogEndpoints(), msgCatalogClients()).FillWidth()
	})
	if a.lib == nil || a.lib.Cfg == nil {
		return
	}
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
	switch a.catalog.tab {
	case catEndpoints:
		a.endpointPage(c)
	case catClients:
		a.clientPage(c)
	}
}

// catalogEmpty is the page with nothing selected.
func (a *app) catalogEmpty(c *ui.Context) {
	ui.Column(c).Fill().Center().Children(func() {
		ui.Text(c, msgCatalogPickHint()).TextColor(c.Theme().TextMuted)
	})
}

// usedByList draws who refers to the thing shown: one link per user, which
// goes there when clicked.
func (a *app) usedByList(c *ui.Context, key string, users []catalogUser) {
	t := c.Theme()
	ui.Column(c).Gap(t.Space(1)).Margin(t.Space(4), 0, 0, 0).Children(func() {
		ui.Text(c, msgUsedBy()).Bold()
		if len(users) == 0 {
			ui.Text(c, msgUsedByNobody()).TextColor(t.TextMuted)
			return
		}
		for i, u := range users {
			if widget.QuietButton(c.Key(key+"-user-"+u.kind+"-"+itoa(i)), a.t(), u.kind+" · "+u.name).Clicked() && u.open != nil {
				u.open()
			}
		}
	})
}

// catalogUser is one user of an endpoint or a client, and how to go to it.
type catalogUser struct {
	kind, name string
	open       func()
}
