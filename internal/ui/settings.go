//go:build windows

package ui

import (
	"fmt"
	"strings"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"

	"gotm/internal/config"
	"gotm/internal/metrics"
)

var (
	refreshChoices = []struct {
		label string
		ms    int
	}{{"0.5 s", 500}, {"1 s", 1000}, {"2 s", 2000}, {"5 s", 5000}}
	historyChoices = []struct {
		label string
		sec   int
	}{{"1 min", 60}, {"5 min", 300}, {"15 min", 900}, {"60 min", 3600}}
)

// settingsTab applies every change immediately; there is no Save button.
type settingsTab struct {
	app  *App
	root *walk.Composite
	v    *canvasView

	scroll  int // vertical offset, design units
	content int // total content height from the last paint
	viewH   int

	taskManager taskManagerSetting
	tmQuerying  bool   // a background routing query is running
	tmKnown     bool   // a routing state has been read (in the background or on a click)
	tmGen       int    // bumped by synchronous reads; older results are dropped
	lastRyzen   string // AMD SDK status shown by the last paint
}

func newSettingsTab(a *App) *settingsTab {
	t := &settingsTab{app: a}
	t.v = newCanvasView(t.paint)
	t.v.keyboard, t.v.keyName = true, "Settings. Tab selects a setting, Space changes it, Page Up or Page Down scroll."
	t.v.acc, t.v.accName, t.v.accCtl = true, "Settings", ctlPane
	t.v.onClick = t.onClick
	return t
}

func (t *settingsTab) build() decl.Widget {
	return decl.Composite{
		AssignTo:      &t.root,
		StretchFactor: 1,
		Background:    decl.SolidColorBrush{Color: T.Bg},
		Layout:        decl.VBox{MarginsZero: true, SpacingZero: true},
		Children: []decl.Widget{
			t.app.heads[pgSettings].declare(0, 76, 0, 76, 0),
			t.v.declare(0, 0, 0, 0, bodyStretch),
			t.app.foots[pgSettings].declare(0, footHeight, 0, footHeight, 0),
		},
	}
}

func (t *settingsTab) init() {
	t.app.registerRoot(pgSettings, t.root)
	t.refreshTaskManager(true)
	t.v.onWheel = func(delta int) {
		t.scrollBy(-delta / 2) // one wheel notch (120) moves 60 design units
	}
	t.v.attachWheel()
}

// scrollBy moves the page, clamped to the content measured by the last paint.
func (t *settingsTab) scrollBy(d int) {
	max := t.content - t.viewH
	if max < 0 {
		max = 0
	}
	n := t.scroll + d
	if n < 0 {
		n = 0
	}
	if n > max {
		n = max
	}
	if n != t.scroll {
		t.scroll = n
		t.v.invalidate()
	}
}
func (t *settingsTab) shown()                   { t.refreshTaskManager(true); t.v.invalidate() }
func (t *settingsTab) focusTarget() walk.Window { return t.v.cw }
func (t *settingsTab) reload()                  { t.refreshTaskManager(true); t.v.invalidate() }

func (t *settingsTab) pageKey(key walk.Key, mods walk.Modifiers) bool {
	if key == walk.KeyTab && (mods == 0 || mods == walk.ModShift) || mods == 0 && (key == walk.KeyLeft || key == walk.KeyRight) {
		dir := 1
		if mods == walk.ModShift || key == walk.KeyLeft {
			dir = -1
		}
		// Let the native dialog move focus out of Settings at either end.
		hits := t.v.hits
		if key == walk.KeyTab && len(hits) > 0 && ((dir > 0 && t.v.keyHit == hits[len(hits)-1].id) || (dir < 0 && t.v.keyHit == hits[0].id)) {
			return false
		}
		if r, ok := t.v.moveKeyboard(dir); ok {
			y, h := int(float64(r.Y)/gs), int(float64(r.H)/gs)
			if y < 12 {
				t.scrollBy(y - 12)
			} else if y+h > t.viewH-12 {
				t.scrollBy(y + h - t.viewH + 12)
			}
		}
		return true
	}
	if mods != 0 {
		return false
	}
	switch key {
	case walk.KeyUp:
		t.scrollBy(-60)
	case walk.KeyDown:
		t.scrollBy(60)
	case walk.KeyPrior:
		t.scrollBy(-max(60, t.viewH-40))
	case walk.KeyNext:
		t.scrollBy(max(60, t.viewH-40))
	case walk.KeyHome:
		t.scrollBy(-t.content)
	case walk.KeyEnd:
		t.scrollBy(t.content)
	case walk.KeySpace, walk.KeyReturn:
		if t.v.keyHit != "" {
			t.onClick(t.v.keyHit, walk.LeftButton)
		}
	default:
		return false
	}
	return true
}
func (t *settingsTab) tick(*metrics.Snapshot) {
	// Machine-wide routing is re-read in the background and repaints when it
	// changes; the AMD SDK status repaints only when its text changes.
	t.refreshTaskManager(false)
	if status, _ := t.ryzenStatus(); status != t.lastRyzen {
		t.v.invalidate()
	}
}

// ryzenStatus is the AMD Monitoring SDK status line and its colour.
func (t *settingsTab) ryzenStatus() (string, walk.Color) {
	rz := t.app.sensors.Ryzen()
	status, ink := "Off", T.Muted
	if t.app.ryzenOn && rz == nil {
		status = "On for this PC; it runs when gotm is started as administrator."
	}
	if rz != nil {
		st, detail := rz.State()
		status = detail
		switch st {
		case metrics.RyzenRunning:
			cpu, pkg := rz.Identity()
			status = "Running: " + cpu
			if pkg != "" {
				status += "  ·  " + pkg
			}
			ink = T.Good
		case metrics.RyzenUnavailable:
			ink = T.Warn
		}
	}
	return status, ink
}

// Settings are Material list rows on cards: a label and its explanation on the
// left, the control on the right. Below settingsWide the control moves under
// its label.
const (
	settingsWide = 620
	settingsMax  = 1040 // a longer line would separate a label from its control
	cardPad      = 20
)

// onScreen reports whether any part of r is inside the viewport. Offscreen
// rows still register their hits, so the keyboard can reach them, but paint
// nothing.
func (t *settingsTab) onScreen(r rect) bool { return r.Y+r.H > 0 && r.Y < t.viewH }

func (t *settingsTab) section(cv *walk.Canvas, y int, w int, title string, height int) int {
	r := rect{24, y, cardWidth(w), height}
	titleArea := rect{r.X + cardPad, r.Y + 14, r.W - 2*cardPad, 24}
	if t.onScreen(r) {
		fillRound(cv, r, rLg, T.Card)
		cardEdge(cv, r, rLg)
		drawText(cv, title, uiSemibold(12), T.Text, titleArea, taLeft)
	}
	t.v.addText(titleArea, title)
	return y + height + 12
}

func cardWidth(w int) int { return min(w-48, settingsMax) }

// labels draws a row's title and, when there is one, its explanation.
func (t *settingsTab) labels(cv *walk.Canvas, r rect, title, note string, ink walk.Color) {
	if !t.onScreen(r) {
		return
	}
	if note == "" {
		drawText(cv, title, uiFont(10), T.Text, r, taLeft)
		return
	}
	top := r.Y + (r.H-38)/2
	drawText(cv, title, uiFont(10), T.Text, rect{r.X, top, r.W, 20}, taLeft)
	drawText(cv, note, uiFont(9), ink, rect{r.X, top + 20, r.W, 18}, taLeft)
}

// switchRow is an on/off setting; the whole row is its target.
func (t *settingsTab) switchRow(cv *walk.Canvas, y, w int, title, note string, on bool, id string) int {
	h := 44
	if note != "" {
		h = 56
	}
	r := rect{24 + 8, y, cardWidth(w) - 16, h}
	hover := t.v.hover == id
	if t.onScreen(r) {
		if hover {
			fillRound(cv, r, rMd, T.CardHi)
		}
		toggleSwitch(cv, r.X+r.W-12-switchW, y+(h-switchH)/2, on, hover)
	}
	t.labels(cv, rect{r.X + 12, y, r.W - 24 - switchW - 12, h}, title, note, T.Muted)
	t.v.addItem(r, id, title, ctlCheckBox, on)
	t.v.ringRadius(rMd)
	if note != "" {
		t.v.addText(rect{r.X + 12, y + h/2, r.W - 36 - switchW, h / 2}, note)
	}
	return y + h
}

// choice is one option of a connected group.
type choice struct {
	label, id string
	on        bool
}

func groupRowHeight(w int) int {
	if w < settingsWide {
		return 70
	}
	return 44
}

// groupRow is a setting with a few exclusive choices.
func (t *settingsTab) groupRow(cv *walk.Canvas, y, w int, title string, choices []choice) int {
	h := groupRowHeight(w)
	x, inner := 24+cardPad, cardWidth(w)-2*cardPad
	itemW := min(76, (inner+2)/len(choices)-2)
	at := rect{x + inner - len(choices)*(itemW+2) + 2, y + 6, itemW, 32}
	label := rect{x, y, at.X - x - 12, 44}
	if w < settingsWide {
		label = rect{x, y + 2, inner, 24}
		at.X, at.Y = x, y+30
	}
	t.labels(cv, label, title, "", T.Muted)
	for i, c := range choices {
		if t.onScreen(at) {
			groupItem(cv, at, c.label, c.on, t.v.hover == c.id, i == 0, i == len(choices)-1)
		}
		t.v.addItem(at, c.id, title+": "+c.label, ctlRadioButton, c.on)
		t.v.ringCorners(groupCorners(c.on, i == 0, i == len(choices)-1))
		at.X += itemW + 2
	}
	return y + h
}

// swatches offers the colours the scheme can grow from.
func (t *settingsTab) swatches(cv *walk.Canvas, y, w int) int {
	const size, step = 30, 40
	h := groupRowHeight(w)
	x, inner := 24+cardPad, cardWidth(w)-2*cardPad
	at := rect{x + inner - len(seedChoices)*step + step - size, y + 7, size, size}
	label := rect{x, y, at.X - x - 12, 44}
	if w < settingsWide {
		label = rect{x, y + 2, inner, 24}
		at.X, at.Y = x, y+30
	}
	t.labels(cv, label, "Colour", "", T.Muted)
	chosen, ok := t.app.cfg.AccentRGB()
	if !ok {
		chosen = brandSeed
	}
	for _, s := range seedChoices {
		id := fmt.Sprintf("seed:%06x", s.RGB)
		on := s.RGB == chosen
		if t.onScreen(at) {
			c, ring := hex(s.RGB), 0
			if on {
				ring = 4
				strokeThick(cv, at, rFull, 2, T.Text)
			} else if t.v.hover == id {
				ring = 2
			}
			fillRound(cv, at.inset(ring), rFull, c)
			if on {
				drawTick(cv, at, 18, walk.RGB(255, 255, 255))
			}
		}
		t.v.addItem(at, id, "Colour: "+s.Name, ctlRadioButton, on)
		t.v.ringRadius(rFull)
		at.X += step
	}
	return y + h
}

// note draws explanatory text and exposes it to assistive technology.
func (t *settingsTab) note(cv *walk.Canvas, text string, f *walk.Font, ink walk.Color, r rect) {
	drawText(cv, text, f, ink, r, taLeft)
	t.v.addText(r, text)
}

func (t *settingsTab) paint(cv *walk.Canvas, w, h int) {
	cfg := t.app.cfg
	t.viewH = h
	y := 8 - t.scroll
	const head = 46 // from a card's top to its first row
	groupH := groupRowHeight(w)
	x, inner := 24+cardPad, cardWidth(w)-2*cardPad

	// ---- appearance ----
	top := y
	y = t.section(cv, y, w, "Appearance", head+2*groupH+10)
	row := t.groupRow(cv, top+head, w, "Theme", []choice{
		{"System", "theme:system", cfg.Theme == "system"},
		{"Light", "theme:light", cfg.Theme == "light"},
		{"Dark", "theme:dark", cfg.Theme == "dark"},
	})
	t.swatches(cv, row, w)

	// ---- sampling ----
	top = y
	y = t.section(cv, y, w, "Sampling", head+2*groupH+10)
	var refresh, history []choice
	for _, c := range refreshChoices {
		refresh = append(refresh, choice{c.label, fmt.Sprintf("refresh:%d", c.ms), cfg.RefreshMs == c.ms})
	}
	for _, c := range historyChoices {
		history = append(history, choice{c.label, fmt.Sprintf("history:%d", c.sec), cfg.HistorySeconds == c.sec})
	}
	row = t.groupRow(cv, top+head, w, "Refresh every", refresh)
	t.groupRow(cv, row, w, "Graph history", history)

	// ---- processes: chips flow like words, each as wide as its label ----
	top = y
	want := map[string]bool{"name": true}
	for _, k := range cfg.Columns {
		want[k] = true
	}
	defs := colDefs()
	const chipH, chipGap = 32, 8
	chips := make([]rect, len(defs))
	cx, cy := x, 0
	for i, d := range defs {
		cw := textWidth(cv, d.title, uiSemibold(9)) + 48
		if cx > x && cx+cw > x+inner {
			cx, cy = x, cy+chipH+chipGap
		}
		chips[i] = rect{cx, cy, cw, chipH}
		cx += cw + chipGap
	}
	const chipsTop = head + 44 + 32
	y = t.section(cv, y, w, "Processes", chipsTop+cy+chipH+18)
	t.switchRow(cv, top+head, w, "Hide “System Idle Process”", "", cfg.HideSystemIdle, "hideidle")
	t.labels(cv, rect{x, top + head + 44, inner, 28}, "Columns", "", T.Muted)
	for i, d := range defs {
		r := chips[i]
		r.Y += top + chipsTop
		id := "col:" + d.key
		if t.onScreen(r) {
			filterChip(cv, r, d.title, want[d.key], d.key != "name" && t.v.hover == id, T.Card)
		}
		if d.key == "name" {
			t.v.addText(r, "Column "+d.title+" (always shown)")
			continue
		}
		t.v.addItem(r, id, "Column "+d.title, ctlCheckBox, want[d.key])
		t.v.ringRadius(rMd)
	}

	// ---- alerts ----
	top = y
	alertH := 48
	if w < settingsWide {
		alertH = 84
	}
	y = t.section(cv, y, w, "Alerts", head+len(cfg.Alerts)*alertH+10)
	for i, al := range cfg.Alerts {
		ry := top + head + i*alertH
		name := metricName(al.Metric)
		id := fmt.Sprintf("al:%d:en", i)
		toggle := rect{x + inner - switchW, ry + (48-switchH)/2, switchW, switchH}
		if t.onScreen(rect{x, ry, inner, alertH}) {
			toggleSwitch(cv, toggle.X, toggle.Y, al.Enabled, t.v.hover == id)
		}
		t.labels(cv, rect{x, ry, 120, 48}, name+" above", "", T.Muted)
		t.v.addItem(toggle, id, name+" alert", ctlCheckBox, al.Enabled)
		t.v.ringRadius(rFull)
		sx, sy := toggle.X-24-2*stepperW-44, ry+8
		if w < settingsWide {
			sx, sy = x, ry+44
		}
		t.stepper(cv, sx, sy, fmt.Sprintf("%.0f%%", al.Above), fmt.Sprintf("al:%d:above", i), name+" alert threshold")
		if t.onScreen(rect{sx, sy, inner, 32}) {
			drawText(cv, "for", uiFont(10), T.Muted, rect{sx + stepperW, sy, 44, 32}, taCenter)
		}
		t.stepper(cv, sx+stepperW+44, sy, fmt.Sprintf("%d s", al.ForSeconds), fmt.Sprintf("al:%d:for", i), name+" alert duration")
	}

	// ---- recorder ----
	top = y
	y = t.section(cv, y, w, "Flight recorder", head+56+10)
	t.switchRow(cv, top+head, w, "Keep recording on disk", "Saves samples and process names between sessions.", cfg.RecorderDisk, "recdisk")

	// ---- Windows Task Manager ----
	top = y
	y = t.section(cv, y, w, "Windows Task Manager", head+56+34)
	label, note := t.taskManagerText()
	if t.taskManagerChecking() {
		// Neither state is known yet: show the row without a switch, which
		// would flip once the query answers.
		t.labels(cv, rect{x, top + head, inner, 56}, label, note, T.Muted)
		t.v.addText(rect{x, top + head, inner, 56}, "Windows Task Manager replacement: "+label)
	} else {
		t.switchRow(cv, top+head, w, label, note, t.taskManager.state.Owned, "taskmanager")
	}
	scope := "Applies to every user. Turn it off here to restore Windows Task Manager."
	if !t.app.host.Elevated {
		scope = "Applies to every user. Run as administrator to change it."
	}
	t.note(cv, scope, uiFont(9), T.Muted, rect{x, top + head + 56, inner, 22})

	// ---- AMD Ryzen sensors ----
	top = y
	y = t.section(cv, y, w, "AMD Ryzen sensors", head+56+34)
	t.switchRow(cv, top+head, w, "Use AMD Monitoring SDK", "Read AMD sensors with the installed SDK. Requires administrator rights.", t.app.ryzenOn, "ryzensdk")
	status, ink := t.ryzenStatus()
	t.lastRyzen = status
	t.note(cv, status, uiFont(9), ink, rect{x, top + head + 56, inner, 22})

	// ---- keyboard ----
	top = y
	const keyH = 28
	keyW := clampI(inner*2/5, 120, 230)
	y = t.section(cv, y, w, "Keyboard shortcuts", head+len(shortcutHelp)*keyH+14)
	for i, k := range shortcutHelp {
		r := rect{x, top + head + i*keyH, inner, keyH}
		if t.onScreen(r) {
			cap := rect{x, r.Y + 2, min(keyW-8, textWidth(cv, k[0], uiSemibold(9))+18), keyH - 5}
			fillRound(cv, cap, rSm, T.High)
			cardEdge(cv, cap, rSm)
			drawText(cv, k[0], uiSemibold(9), T.Text, cap, taCenter)
			drawText(cv, k[1], uiFont(9), T.Muted, rect{x + keyW + 8, r.Y, inner - keyW - 8, keyH}, taLeft)
		}
		t.v.addText(r, k[0]+": "+k[1])
	}

	// ---- actions ----
	ax := 24
	btn := func(label, id string, fill, ink walk.Color) {
		const bw = 190
		if ax+bw > w-24 {
			ax = 24
			y += 44
		}
		r := rect{ax, y + 4, bw, 36}
		if highContrast {
			fill, ink = T.Bg, T.Text
		}
		if t.v.hover == id {
			fill = over(fill, ink, stateHover)
		}
		if t.onScreen(r) {
			fillRound(cv, r, rFull, fill)
			if highContrast {
				strokeRound(cv, r, rFull, T.Stroke)
			}
			drawText(cv, label, uiSemibold(10), ink, r, taCenter)
		}
		t.v.addItem(r, id, label, ctlButton, false)
		t.v.ringRadius(rFull)
		ax += bw + 8
	}
	if !t.app.host.Elevated {
		btn("Run as administrator", "elevate", T.Accent, T.OnAccent)
	}
	btn("Open settings folder", "folder", T.High, T.Text)
	btn("Quit gotm", "quit", T.BadTint, T.OnBadTint)

	t.note(cv, fmt.Sprintf("gotm %s  ·  %s", t.app.version, strings.TrimSpace(t.app.store.File("config.json"))),
		uiFont(8), T.Muted, rect{24, y + 52, w - 48, 20})

	t.content = y + t.scroll + 52 + 20 + 16
	t.scrollBy(0)
	if t.content > h {
		track := h - 8
		thumb := track * h / t.content
		if thumb < 28 {
			thumb = 28
		}
		off := 0
		if span := t.content - h; span > 0 {
			off = (track - thumb) * t.scroll / span
		}
		fillRound(cv, rect{w - 8, 4 + off, 4, thumb}, rFull, T.Stroke)
	}
}

const stepperW = 128

// stepper draws "−  value  +"; what names the value for assistive technology.
func (t *settingsTab) stepper(cv *walk.Canvas, x, y int, value, id, what string) {
	const size = 32
	shown := t.onScreen(rect{x, y, stepperW, size})
	for _, b := range []struct {
		r    rect
		s    string
		i    string
		name string
	}{{rect{x, y, size, size}, "\uE738", id + ":-", "Lower " + what + " (" + value + ")"},
		{rect{x + stepperW - size, y, size, size}, "\uE710", id + ":+", "Raise " + what + " (" + value + ")"}} {
		if shown {
			fill, radius := T.High, rFull
			if t.v.hover == b.i {
				fill = over(fill, T.Text, stateHover)
			}
			if t.v.down == b.i {
				fill, radius = over(T.High, T.Text, stateHover+statePress), rSm
			}
			fillRound(cv, b.r, radius, fill)
			cardEdge(cv, b.r, radius)
			drawText(cv, b.s, iconFont(9), T.Text, b.r, taCenter)
		}
		t.v.addItem(b.r, b.i, b.name, ctlButton, false)
		t.v.ringRadius(rFull)
	}
	mid := rect{x + size, y, stepperW - 2*size, size}
	if shown {
		drawText(cv, value, uiSemibold(10), T.Text, mid, taCenter)
	}
	t.v.addText(mid, what+": "+value)
}

func (t *settingsTab) onClick(id string, _ walk.MouseButton) {
	a := t.app
	var n, i int
	var kind, step string
	switch {
	case strings.HasPrefix(id, "refresh:"):
		fmt.Sscanf(id, "refresh:%d", &n)
		a.saveConfig(func(c *configT) { c.RefreshMs = n })
	case strings.HasPrefix(id, "history:"):
		fmt.Sscanf(id, "history:%d", &n)
		a.saveConfig(func(c *configT) { c.HistorySeconds = n })
	case strings.HasPrefix(id, "theme:"):
		a.saveConfig(func(c *configT) { c.Theme = strings.TrimPrefix(id, "theme:") })
	case strings.HasPrefix(id, "seed:"):
		a.saveConfig(func(c *configT) { c.Accent = "#" + strings.TrimPrefix(id, "seed:") })
	case id == "hideidle":
		a.saveConfig(func(c *configT) { c.HideSystemIdle = !c.HideSystemIdle })
	case strings.HasPrefix(id, "col:"):
		key := strings.TrimPrefix(id, "col:")
		a.saveConfig(func(c *configT) {
			on := false
			var keep []string
			for _, k := range c.Columns {
				if k == key {
					on = true
					continue
				}
				keep = append(keep, k)
			}
			if !on {
				// keep the canonical column order so the table does not shuffle
				keep = append(keep, key)
				ordered := []string{}
				for _, d := range colDefs() {
					for _, k := range keep {
						if k == d.key {
							ordered = append(ordered, k)
						}
					}
				}
				keep = ordered
			}
			c.Columns = keep
		})
	case strings.HasPrefix(id, "al:"):
		parts := strings.Split(id, ":")
		if len(parts) >= 3 {
			fmt.Sscanf(parts[1], "%d", &i)
			kind = parts[2]
			if len(parts) == 4 {
				step = parts[3]
			}
			a.saveConfig(func(c *configT) {
				if i < 0 || i >= len(c.Alerts) {
					return
				}
				al := &c.Alerts[i]
				d := 1
				if step == "-" {
					d = -1
				}
				switch kind {
				case "en":
					al.Enabled = !al.Enabled
				case "above":
					al.Above = clampF(al.Above+float64(5*d), 5, 100)
				case "for":
					al.ForSeconds = clampI(al.ForSeconds+5*d, 5, 3600)
				}
			})
		}
	case id == "recdisk":
		a.saveConfig(func(c *configT) { c.RecorderDisk = !c.RecorderDisk })
	case id == "taskmanager":
		if t.taskManagerChecking() {
			return // the action is not offered until the state is known
		}
		t.changeTaskManager()
	case id == "ryzensdk":
		if !a.host.Elevated {
			message(a.mw, "AMD Ryzen sensors",
				"Turning the AMD Monitoring SDK on or off is a machine-wide setting.\n\nUse “Run as administrator” first, then change it here.",
				walk.MsgBoxIconInformation)
			return
		}
		v := !a.ryzenOn
		if err := metrics.SetRyzenSDKEnabled(v); err != nil {
			a.errBox("AMD Ryzen sensors", err)
			return
		}
		a.ryzenOn = v
		a.setRyzenSDK(v)
	case id == "elevate":
		a.elevate()
	case id == "folder":
		openInExplorer(config.Dir())
	case id == "quit":
		a.mw.Close()
	}
	t.v.invalidate()
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
