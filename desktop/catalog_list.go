package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/desktop/widget"
)

// 客户端页的侧栏：客户端，按接入点的标签或测试角色分组，可筛选
// （spec 2026-12-23-catalog-client-first §4.1）。

func msgGrouping() string              { return "分组方式" }
func msgGroupingNow(how string) string { return msgGrouping() + "：" + how }
func msgNoGrouping() string            { return "不分组" }
func msgAllClients() string            { return "全部客户端" }
func msgGroupedBy(how string) string   { return "按" + how + "分组" }
func msgNoTag() string                 { return "未分组" }
func msgGroupTitle(v string, n int) string {
	if v == "" {
		v = msgNoTag()
	}
	return fmt.Sprintf("%s (%d)", v, n)
}
func msgFilterHint() string { return "筛选客户端或接入点" }

// groupByRole is the groupKey that groups by test role. 标签的键不能有 @，不会
// 和它撞上。
const groupByRole = "@role"

// searchOver is how many entries a list has before it is worth a search
// box: 再少一眼就看完了，框只是占地方。
const searchOver = 6

// groupValue is the group cl is in by key: its role, or the values of that
// tag among the endpoints it may connect to. 能连几个区域的写成「eu、us」一
// 组：两组里各列一遍会像是两个客户端。
func (a *app) groupValue(cl config.Client, key string) string {
	if key == groupByRole {
		return cl.Role
	}
	var vs []string
	for _, id := range cl.Endpoints {
		if ep, ok := a.lib.Cfg.Endpoint(id); ok && ep.Tags[key] != "" {
			vs = append(vs, ep.Tags[key])
		}
	}
	slices.Sort(vs)
	return strings.Join(slices.Compact(vs), "、")
}

// groupKeys is what the client list can be grouped by: what puts at least
// one client in a group — 全在「未分组」里就是没分。
func (a *app) groupKeys() []string {
	return slices.DeleteFunc(append(a.lib.Cfg.TagKeys(), groupByRole), func(k string) bool {
		return !slices.ContainsFunc(a.lib.Cfg.Clients, func(cl config.Client) bool { return a.groupValue(cl, k) != "" })
	})
}

// groupKey is what the client list is grouped by, "" for one plain list.
// 选过的标签可能已经没人用了（上次记下的、换了数据），那就回到默认的，不让
// 列表莫名其妙地不分组。
func (a *app) groupKey() string {
	if a.catalog.flat {
		return ""
	}
	keys := a.groupKeys()
	for _, k := range []string{a.catalog.groupKey, a.lib.Cfg.GroupBy()} {
		if slices.Contains(keys, k) {
			return k
		}
	}
	return ""
}

// clientMatches reports whether cl passes the list's filter: key:value is a
// tag of its own or of an endpoint it may connect to; anything else is
// looked for in its name, role and tag values, and in those endpoints'
// names, addresses and tag values.
func (a *app) clientMatches(cl config.Client) bool {
	f := strings.TrimSpace(a.catalog.filter)
	if f == "" {
		return true
	}
	k, v, isTag := strings.Cut(f, ":")
	k, v = strings.TrimSpace(k), strings.TrimSpace(v)
	hasTag := func(tags config.Tags) bool { return isTag && v != "" && tags[k] == v }
	q := strings.ToLower(f)
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	if hasTag(cl.Tags) || has(cl.DisplayName()) || has(cl.Role) {
		return true
	}
	for _, v := range cl.Tags {
		if has(v) {
			return true
		}
	}
	for _, id := range cl.Endpoints {
		if ep, ok := a.lib.Cfg.Endpoint(id); ok && (hasTag(ep.Tags) || endpointMatches(ep, q)) {
			return true
		}
	}
	return false
}

// showsFilter reports whether the client list has its filter box: with many
// clients, or while something is still typed in it.
func (a *app) showsFilter() bool {
	return len(a.lib.Cfg.Clients) > searchOver || a.catalog.filter != ""
}

// clientGroup is one group of the client list; its value is "" for the
// clients with none, and for the one plain list.
type clientGroup struct {
	value   string
	clients []config.Client
}

// clientGroups is the client list as shown: only what passes the filter, no
// group empty, the clients without a value last.
func (a *app) clientGroups() []clientGroup {
	key := a.groupKey()
	var out []clientGroup
	for _, cl := range a.lib.Cfg.Clients {
		if !a.clientMatches(cl) {
			continue
		}
		v := ""
		if key != "" {
			v = a.groupValue(cl, key)
		}
		i := slices.IndexFunc(out, func(g clientGroup) bool { return g.value == v })
		if i < 0 {
			i = len(out)
			out = append(out, clientGroup{value: v})
		}
		out[i].clients = append(out[i].clients, cl)
	}
	slices.SortFunc(out, func(x, y clientGroup) int {
		switch {
		case x.value == "":
			return 1
		case y.value == "":
			return -1
		}
		return strings.Compare(x.value, y.value)
	})
	return out
}

// groupKeyLabel is what the user reads for grouping by k.
func groupKeyLabel(k string) string {
	switch k {
	case "":
		return msgNoGrouping()
	case groupByRole:
		return msgClientRole()
	}
	return k
}

// listTitle is the title over the client list: how it is grouped. 列的是客户端，
// 导航里选中的那一项已经说了，这里再写一遍就是同一个词叠两行。
func (a *app) listTitle(loaded bool) string {
	if loaded {
		if k := a.groupKey(); k != "" {
			if k != groupByRole {
				k = " " + k + " " // 标签的键是英文
			}
			return msgGroupedBy(groupKeyLabel(k))
		}
	}
	return msgAllClients()
}

// groupMenu is the icon choosing how the client list is grouped. 没有可分的
// 时没得选，不显示。
func (a *app) groupMenu(c *ui.Context) {
	keys := a.groupKeys()
	if len(keys) == 0 {
		return
	}
	now := a.groupKey()
	var items []widget.MenuItem
	for _, k := range keys {
		items = append(items, widget.MenuItem{Key: "tag-" + k, Label: groupKeyLabel(k), Checked: k == now,
			Do: func() { a.catalog.groupKey, a.catalog.flat = k, false }})
	}
	items[0].Heading = msgGrouping()
	items = append(items, widget.MenuItem{Key: "none", Label: msgNoGrouping(), SepAbove: true, Checked: now == "",
		Do: func() { a.catalog.flat = true }})
	b := widget.IconButton(c.Key("cat-group"), a.t(), msgGroupingNow(groupKeyLabel(now)), widget.ListIcon)
	widget.MenuButton(c, a.t(), &a.catalog.menu, "cat-group", b, widget.MenuSpec{Title: msgGrouping(), KeyPrefix: "cat-group-item-", Items: items, AlignEnd: true})
}

// clientList is the clients, grouped as chosen.
func (a *app) clientList(c *ui.Context) {
	groups := a.clientGroups()
	if len(groups) == 0 && len(a.lib.Cfg.Clients) > 0 {
		t := c.Theme()
		ui.Text(c, msgNoClientMatch()).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).Padding(t.Space(2), t.Space(4)).Wrap()
		return
	}
	grouped := a.groupKey() != ""
	sel := a.catalog.selClient
	a.listSidebar(c, &sel, func() {
		for _, g := range groups {
			rows := func() {
				for _, cl := range g.clients {
					item := ui.SidebarItem(c, cl.ID, nil, cl.DisplayName())
					if cl.ID == a.catalog.cl.of && a.catalogDirty() {
						item.Children(func() { unsavedDot(c) })
					}
				}
			}
			if grouped {
				a.listGroup(c, msgGroupTitle(g.value, len(g.clients)), "", rows)
			} else {
				rows()
			}
		}
	})
	if sel != a.catalog.selClient {
		a.leaveClient(func() { a.openClient(sel) })
	}
}
