package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/desktop/widget"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgConnCellLabel(env, word, detail string) string {
	s := msgConnLayer() + " · " + env + " · " + word
	if detail != "" {
		s += " · " + detail
	}
	return s
}
func msgShowDetail() string             { return "详情" }
func msgNotDialed(reason string) string { return "没有拨号：" + reason }
func msgDialFailed(ms int64, reason string) string {
	return fmt.Sprintf("%d ms 后连接失败：%s", ms, reason)
}
func msgNoCheckYet() string { return "还没巡检过" }

// ---------------------------------------------------------------------------
// 连接层下钻（主界面改版 spec §5.3）：点连接层的格子，在网格下方看那次巡检
// 说了什么。它和结果格子的下钻（泳道、详情）互斥：选一个就收起另一个。
// ---------------------------------------------------------------------------

// toggleConnDetail selects the 连接层 cell of envID, or deselects it.
func (a *app) toggleConnDetail(envID string) {
	if a.selectedConn == envID {
		a.selectedConn = ""
		return
	}
	a.selectedConn = envID
	a.selectedCell, a.selectedSeg = nil, nil
	a.connDetailOpen = false
}

// connDetailView is what the last check of envID said. The environment
// being gone closes it.
func (a *app) connDetailView(c *ui.Context, envID string) {
	e, ok := a.lib.Cfg.Environment(envID)
	if !ok {
		a.selectedConn = ""
		return
	}
	t := c.Theme()
	meta := a.t().Text.Meta
	h, checked := a.health[envID]
	a.card(c, ui.Column(c).FillWidth().Padding(12).Gap(6)).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, msgConnLayer()+" · "+e.DisplayName()).FontWeight(500)
			if checked && !h.At.IsZero() {
				ui.Text(c, msgCheckedAgo(time.Since(h.At))).FontSize(meta).TextColor(t.TextMuted)
			}
		})
		r := h.Result
		switch {
		case !checked || (h.At.IsZero() && !h.Checking):
			ui.Text(c, msgNoCheckYet()).TextColor(t.TextMuted)
		case h.Checking:
			ui.Text(c, msgChecking()).TextColor(t.TextMuted)
		case r.Connected:
			ui.Text(c, msgLatency(r.Elapsed.Milliseconds()))
		case !r.Dialed:
			ui.Text(c, msgNotDialed(firstLine(r.Error))).TextColor(t.Danger).Wrap()
		default:
			ui.Text(c, msgDialFailed(r.Elapsed.Milliseconds(), firstLine(r.Error))).TextColor(t.Danger).Wrap()
		}
		// Detail 是上一次巡检的；重新巡检时它不再作数。一大段机器话，默认折着。
		if r.Detail != "" && !h.Checking {
			ui.Collapsible(c.Key("conn-detail-more"), msgShowDetail(), &a.connDetailOpen, func() {
				ui.Text(c, r.Detail).Font("monospace").FontSize(meta).TextColor(t.TextMuted).Wrap()
			})
		}
		if widget.Button(c.Key("conn-detail-check"), a.t(), msgHealthCheck()).Disabled(h.Checking).Clicked() {
			a.startHealthCheck([]string{envID}, time.Now())
		}
	})
}
