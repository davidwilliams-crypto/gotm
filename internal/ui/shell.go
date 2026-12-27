//go:build windows

package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"

	"gotm/internal/metrics"
)

// ---- sidebar -------------------------------------------------------------------

// sidebarWidth uses two fixed widths so resizing within a band never causes
// another round of native layout work.
func sidebarWidth(clientWidth int) int {
	if clientWidth < 1030 {
		return 188
	}
	return 204
}

// navLabel is where a sidebar item's name goes.
func navLabel(r rect) rect { return rect{r.X + 42, r.Y, r.W - 48, r.H} }

func (a *App) paintSidebar(cv *walk.Canvas, w, h int) {
	v := a.side
	if v.keyHit == "" {
		v.keyHit = fmt.Sprintf("nav:%d", a.cur)
	}
	brandH, lead, sectionH, gap := 70, 0, 25, 12
	if h < 540 {
		brandH, lead, sectionH, gap = 50, 5, 18, 5
	}
	if h < 425 {
		brandH, lead, sectionH, gap = 46, 0, 0, 1
	}
	itemH := clampI((h-brandH-lead-2*sectionH-2*gap-8)/pgCount, 23, 40)
	if mark := brandIcon(); mark != nil {
		_ = cv.DrawImageStretchedPixels(mark, rect{18, (brandH - 32) / 2, 32, 32}.wr())
	} else if a.mw != nil && a.mw.Icon() != nil {
		_ = cv.DrawImageStretchedPixels(a.mw.Icon(), rect{18, (brandH - 32) / 2, 32, 32}.wr())
	}
	drawText(cv, "gotm", uiSemibold(17), T.Text, rect{60, (brandH - 44) / 2, w - 70, 29}, taLeft)
	drawText(cv, "Task Manager", uiFont(9), T.Muted, rect{61, (brandH-44)/2 + 28, w - 70, 17}, taLeft)
	v.addText(rect{18, 0, w - 32, brandH}, "gotm Task Manager")
	if highContrast {
		fillRect(cv, rect{w - 1, 0, 1, h}, T.Line)
	}

	y := brandH + lead
	section := func(name string) {
		if sectionH == 0 {
			return
		}
		r := rect{20, y, w - 36, sectionH}
		drawText(cv, name, uiSemibold(8), T.Muted, r, taLeft)
		v.addText(r, name)
		y += sectionH
	}
	item := func(i, y int) {
		p := a.pages[i]
		r := rect{10, y, w - 20, itemH - 3}
		id := fmt.Sprintf("nav:%d", i)
		name := p.title
		selected := i == a.cur && p.initialized
		pending := a.opening != nil && a.opening.id == i
		ink, glyphInk := T.Muted, T.Muted
		font := uiFont(10)
		switch {
		case pending:
			strokeRound(cv, r, rFull, T.Focus)
			ink, glyphInk = T.Text, T.AccentInk
			name += ", opening"
		case selected:
			// Material's active indicator: a secondary container pill.
			fill := T.Tint
			ink, glyphInk = T.OnTint, T.OnTint
			if highContrast {
				fill, ink, glyphInk = T.RowSel, T.RowSelText, T.RowSelText
			}
			fillRound(cv, r, rFull, fill)
			font = uiSemibold(10)
		case v.hover == id:
			fillRound(cv, r, rFull, over(T.Side, T.Text, stateHover))
			ink, glyphInk = T.Text, T.Text
		}
		drawText(cv, p.glyph, iconFont(12), glyphInk, rect{r.X + 12, r.Y, 22, r.H}, taCenter)
		drawText(cv, p.title, font, ink, navLabel(r), taLeft)
		v.addItem(r, id, name, ctlListItem, selected)
		v.ringRadius(rFull)
	}
	section("System")
	for i := pgPerformance; i <= pgServices; i++ {
		item(i, y)
		y += itemH
	}
	y += gap
	section("Insights")
	for i := pgPower; i <= pgDiagnostics; i++ {
		item(i, y)
		y += itemH
	}
	sy := h - 6 - itemH
	hline(cv, 24, w-24, sy-4, T.Line)
	item(pgSettings, sy)
}

// ---- header --------------------------------------------------------------------

func (a *App) paintHeader(cv *walk.Canvas, w, h int, page int) {
	p, v := a.pages[page], a.heads[page]
	paintPaneTop(cv, w, h)
	title := rect{24, 11, w - 48, 34}
	sub := rect{25, 45, w - 50, 22}
	subtitle := p.subtitle
	if a.opening != nil {
		subtitle = "Opening " + a.pages[a.opening.id].title + "…"
	}
	var alert rect
	if a.alertText != "" {
		if w >= 760 {
			aw := min(textWidth(cv, a.alertText, uiFont(9))+40, w/2)
			alert = rect{w - 24 - aw, 22, aw, 30}
			title.W, sub.W = alert.X-40, alert.X-40
		} else {
			// Give the warning its own line when it would squeeze the title.
			alert = rect{24, 45, w - 48, 25}
			sub.W = 0
		}
	}
	drawText(cv, p.title, uiSemibold(21), T.Text, title, taLeft)
	v.addText(title, p.title)
	if sub.W > 0 {
		drawText(cv, subtitle, uiFont(10), T.Muted, sub, taLeft)
		v.addText(sub, subtitle)
	}
	if alert.W > 0 {
		fillRound(cv, alert, rFull, T.WarnTint)
		if highContrast {
			strokeRound(cv, alert, rFull, T.Warn)
		}
		drawText(cv, a.alertText, uiFont(9), T.Warn, rect{alert.X + 16, alert.Y, alert.W - 28, alert.H}, taLeft)
		v.addText(alert, "Alert: "+a.alertText)
	}
}

// The page is one rounded pane laid on the navigation surface: its header
// paints the two top corners and its status bar the two bottom ones.
const (
	paneRadius = 20
	paneFoot   = 12 // the strip of pane above the status bar's own text
)

func paintPaneTop(cv *walk.Canvas, w, h int) {
	if highContrast {
		hline(cv, 0, w, h-1, T.Line)
		return
	}
	fillRect(cv, rect{0, 0, w + 1, paneRadius + 1}, T.Side)
	fillShape(cv, rect{0, 0, w, h + 1}, corners{paneRadius, paneRadius, 0, 0}, T.Bg)
}

func paintPaneBottom(cv *walk.Canvas, w int) {
	if highContrast {
		hline(cv, 0, w, 0, T.Line)
		return
	}
	fillShape(cv, rect{0, -paneRadius, w, paneRadius + paneFoot}, corners{0, 0, paneRadius, paneRadius}, T.Bg)
}

// ---- footer --------------------------------------------------------------------

func (a *App) paintFooter(cv *walk.Canvas, w, h int, page int) {
	v, s := a.foots[page], a.snap
	paintPaneBottom(cv, w)
	top := min(paneFoot, max(0, h-26))
	h -= top // the row of text below the pane
	recOn := a.rec.Enabled()
	rec, recName, recInk := "Recording off", "Flight recorder off; turn on", T.Muted
	if recOn {
		rec, recInk = "Recording on", T.Bad
		if first, ok := a.rec.Oldest(); ok {
			if last, ok := a.rec.Nearest(time.Now().UnixMilli()); ok {
				rec = "Recording  " + humanDur(time.Duration(last.T-first)*time.Millisecond)
			}
		}
		recName = rec + "; turn off"
	}
	admin := "Run as administrator"
	if a.host.Elevated {
		admin = "Administrator"
		if a.elevatedAs != "" {
			admin += " (" + a.elevatedAs + ")"
		}
	}
	font := uiFont(9)
	aw := min(textWidth(cv, admin, font)+20, max(128, w/4))
	ar := rect{w - 4 - aw, top + 2, aw, h - 4}
	rw := min(156, textWidth(cv, rec, font)+34)
	rr := rect{ar.X - 8 - rw, top + 2, rw, h - 4}
	live, dot := "Live", T.Good
	if s == nil {
		live, dot = "Starting…", T.Muted
	}
	if page == pgProcesses && a.procs != nil && a.procs.frozen != nil {
		live, dot = "Frozen", T.Warn
	}
	lw := textWidth(cv, live, uiSemibold(9)) + 4
	fillCircle(cv, 19, top+h/2, 7, dot)
	drawText(cv, live, uiSemibold(9), T.Text, rect{28, top, lw, h}, taLeft)
	v.addText(rect{16, top, lw + 12, h}, live)
	x := 28 + lw + 14
	if s != nil && rr.X-x > 96 {
		details := fmt.Sprintf("%d processes", len(s.Procs))
		if s.ProcessesUnavailable {
			details = "Process list unavailable"
		} else if !s.MemUnavailable {
			details = fmt.Sprintf("%d processes", s.Mem.Processes)
		}
		if rr.X-x >= 510 && !s.MemUnavailable {
			details += "   ·   " + commaInt(int64(s.Mem.Threads)) + " threads"
			if a.localIP != "" && rr.X-x >= 610 {
				details += "   ·   " + a.localIP
			}
		}
		if rr.X-x >= 220 {
			details += "   ·   Up " + fmtDur(s.Uptime)
		}
		r := rect{x, top, rr.X - x - 8, h}
		drawText(cv, details, font, T.Muted, r, taLeft)
		v.addText(r, strings.ReplaceAll(details, "   ·   ", ", "))
	}
	if v.hover == "rec" || v.down == "rec" {
		fillRound(cv, rr, rFull, over(T.Side, T.Text, stateHover))
	}
	ring := rect{rr.X + 10, top + h/2 - 4, 9, 9}
	if recOn {
		fillRound(cv, ring, rFull, recInk)
	} else {
		strokeRound(cv, ring, rFull, recInk)
	}
	drawText(cv, rec, font, recInk, rect{rr.X + 24, rr.Y, rr.W - 28, rr.H}, taLeft)
	v.addItem(rr, "rec", recName, ctlCheckBox, recOn)
	v.ringRadius(rFull)

	fillRect(cv, rect{ar.X - 4, top + h/2 - 6, 1, 12}, T.Line)
	ink := T.Muted
	if !a.host.Elevated {
		ink = T.AccentInk
		if v.hover == "admin" {
			fillRound(cv, ar, rFull, over(T.Side, T.AccentInk, stateHover))
		}
	}
	drawText(cv, admin, font, ink, ar.inset(2), taCenter)
	if a.host.Elevated {
		v.addText(ar, admin)
	} else {
		v.addItem(ar, "admin", admin, ctlButton, false)
		v.ringRadius(rFull)
	}
	if v.keyHit == "" {
		v.keyHit = "rec"
	}
}

// ---- alerts + tray -------------------------------------------------------------

// alertValue is the snapshot reading an alert rule watches (0 for an unknown metric).
func alertValue(s *metrics.Snapshot, metric string) float64 {
	switch metric {
	case "cpu":
		return s.CPU
	case "mem":
		return s.Mem.Percent
	case "disk":
		return s.Disk.Percent
	case "gpu":
		return s.GPU.Percent
	}
	return 0
}

// checkAlerts runs on every tick, visible or not. Its per-rule state lives in
// the App's maps (reset only when the rules change), and nothing is formatted
// unless a rule is firing.
func (a *App) checkAlerts(s *metrics.Snapshot) { a.advanceAlerts(s, true) }
func (a *App) advanceAlerts(s *metrics.Snapshot, render bool) {
	if s.Pending {
		return
	}
	gap := int64(a.cfg.RefreshMs)
	if gap < 1 {
		gap = 1000
	}
	if s.T < a.lastAlertT || s.T-a.lastAlertT > gap*2+250 || (a.lastAlertSeq > 0 && s.Sequence != a.lastAlertSeq+1) {
		clear(a.alertSince)
	}
	a.lastAlertT, a.lastAlertSeq = s.T, s.Sequence
	if a.alertSince == nil {
		a.alertSince = map[int]int64{}
	}
	first, firing := "", 0
	for i, al := range a.cfg.Alerts {
		v := alertValue(s, al.Metric)
		missing := (al.Metric == "cpu" && s.CPUUnavailable) || (al.Metric == "mem" && s.MemUnavailable) || (al.Metric == "disk" && s.DiskUnavailable) || (al.Metric == "gpu" && !s.GPU.OK)
		if !al.Enabled || missing || !(v > al.Above) {
			delete(a.alertSince, i)
			continue
		}
		since, ok := a.alertSince[i]
		if !ok {
			since = s.T
			a.alertSince[i] = since
		}
		if !render {
			continue
		}
		secs := (s.T - since) / 1000
		if secs < int64(al.ForSeconds) {
			continue
		}
		firing++
		notify := a.tray != nil && time.Since(a.alertShown[i]) > 2*time.Minute
		if firing > 1 && !notify {
			continue // only counted in the header
		}
		msg := fmt.Sprintf("%s above %.0f%% for %d s (now %.0f%%)", metricName(al.Metric), al.Above, secs, v)
		if firing == 1 {
			first = msg
		}
		if notify {
			if a.alertShown == nil {
				a.alertShown = map[int]time.Time{}
			}
			a.alertShown[i] = time.Now()
			_ = a.tray.ShowWarning("gotm alert", msg)
		}
	}
	if !render {
		return
	}
	text := first
	if firing > 1 {
		text += fmt.Sprintf("  (+%d more)", firing-1)
	}
	if text != a.alertText {
		a.alertText = text
		a.invalidateChrome()
	}
}

func metricName(m string) string {
	switch m {
	case "cpu":
		return "CPU"
	case "mem":
		return "Memory"
	case "disk":
		return "Disk"
	case "gpu":
		return "GPU"
	}
	return m
}

func (a *App) setupTray(icon *walk.Icon) {
	ni, err := walk.NewNotifyIcon()
	if err != nil {
		return
	}
	a.tray = ni
	_ = ni.SetIcon(icon)
	_ = ni.SetToolTip("gotm")

	show := walk.NewAction()
	_ = show.SetText("Show gotm")
	show.Triggered().Attach(a.showWindow)
	quit := walk.NewAction()
	_ = quit.SetText("Exit")
	quit.Triggered().Attach(func() { a.mw.Close() })
	ni.ContextMenu().Actions().Add(show)
	ni.ContextMenu().Actions().Add(walk.NewSeparatorAction())
	ni.ContextMenu().Actions().Add(quit)

	ni.MouseUp().Attach(func(x, y int, button walk.MouseButton) {
		if button == walk.LeftButton {
			a.showWindow()
		}
	})
	_ = ni.SetVisible(true)
}

func (a *App) showWindow() {
	h := win.HWND(a.mw.Handle())
	a.userPresent() // the tray was clicked: the screen is on and unlocked
	a.mw.Show()
	if win.IsIconic(h) {
		win.ShowWindow(h, win.SW_RESTORE)
	}
	win.SetForegroundWindow(h)
	_ = a.mw.SetFocus()
}

// updateTray keeps the tray tooltip current. Shell_NotifyIcon(NIM_MODIFY) is
// a synchronous call into Explorer that can stall the UI thread while
// Explorer is busy, so it is made only when the displayed (rounded) text
// changes, and at most once per trayTipInterval.
func (a *App) updateTray(s *metrics.Snapshot) {
	cpu, mem := s.CPU, s.Mem.Percent
	if s.CPUUnavailable {
		cpu = -1
	}
	if s.MemUnavailable {
		mem = -1
	}
	if a.tray != nil && a.tip.offer(cpu, mem, time.Now()) {
		_ = a.tray.SetToolTip(a.tip.text())
	}
}

const trayTipInterval = 2 * time.Second

// trayTip throttles and de-duplicates the tray tooltip. The newest values are
// always retained, so the tooltip converges on them with the first offer (or
// flush) after the throttle window, even if the readings stop changing.
type trayTip struct {
	cpu, ram           float64 // newest values, rounded as displayed
	shownCPU, shownRAM float64
	shown              bool // a tooltip has been sent
	last               time.Time
}

// offer records the newest readings and reports whether the tooltip should
// be updated now (then text returns it).
func (t *trayTip) offer(cpu, ram float64, now time.Time) bool {
	t.cpu, t.ram = math.RoundToEven(cpu), math.RoundToEven(ram)
	return t.flush(now)
}

// flush reports whether the retained readings should be sent now.
func (t *trayTip) flush(now time.Time) bool {
	if t.shown && t.cpu == t.shownCPU && t.ram == t.shownRAM {
		return false // displayed text would not change
	}
	if t.shown && now.Sub(t.last) < trayTipInterval {
		return false // kept pending until the window has passed
	}
	t.shownCPU, t.shownRAM, t.shown, t.last = t.cpu, t.ram, true, now
	return true
}

func (t *trayTip) text() string {
	pct := func(x float64) string {
		if x < 0 {
			return "n/a"
		}
		return fmt.Sprintf("%.0f%%", x)
	}
	return "gotm — CPU " + pct(t.shownCPU) + " · RAM " + pct(t.shownRAM)
}
