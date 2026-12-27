//go:build windows

package ui

import (
	"sync"
	"time"
	"unsafe"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"
	"github.com/tailscale/win"
)

// hit is a clickable region registered while painting.
type hit struct {
	r    rect
	id   string
	ring corners // of its focus ring, in design units (none: rSm)
}

// canvasView is a double-buffered, fully owner-drawn widget. Because one paint
// draws the whole surface into a back buffer, updating it never flickers.
type canvasView struct {
	cw      *walk.CustomWidget
	paintFn func(cv *walk.Canvas, w, h int)
	hits    []hit
	hover   string
	down    string
	bgSide  bool // paint on the sidebar shade rather than the page shade

	onClick func(id string, btn walk.MouseButton)
	onWheel func(delta int)
	onMove  func(x, y int)
	w, h    int

	mx, my    int  // last mouse position (pixels)
	left      bool // left button currently held
	focusHook bool
	tracking  bool // Windows will post WM_MOUSELEAVE when the pointer exits
	keyboard  bool
	keyHit    string
	keyName   string // what the keyboard does here (the accessible help text)

	// accessibility: acc exposes the items registered while painting to
	// assistive technology (see uia.go); accName/accCtl describe the canvas.
	acc       bool
	accName   string
	accCtl    int32
	items     []accItem
	uia       *uiaRoot
	announced string

	// graphs holds this canvas's finished graphs between paints (gfx.go).
	// onHide runs when the canvas is found hidden with graphs cached, so a
	// page can release its own derived data too.
	graphs graphCache
	onHide func()

	invalidations int // requested repaints, for tests
}

// releaseGraphs frees the cached graph images once the canvas is hidden.
func (v *canvasView) releaseGraphs() {
	v.graphs.reset()
	if v.onHide != nil {
		v.onHide()
	}
}

func newCanvasView(paint func(cv *walk.Canvas, w, h int)) *canvasView {
	return &canvasView{paintFn: paint}
}

// background is the surface colour: the sidebar/footer shade or the page shade.
func (v *canvasView) background() walk.Color {
	if v.bgSide {
		return T.Side
	}
	return T.Bg
}

func (v *canvasView) paint(cv *walk.Canvas, _ walk.Rectangle) error {
	if v.cw == nil {
		return nil
	}
	if !v.focusHook {
		v.focusHook = true
		v.cw.FocusedChanged().Attach(func() {
			if !v.cw.Focused() {
				v.down = ""
			}
			v.invalidate()
		})
		v.cw.Disposing().Attach(func() {
			v.stopTracking()
			v.focusHook = false
		})
	}
	r := v.cw.ClientBoundsPixels()
	if r.Width <= 0 || r.Height <= 0 {
		return nil
	}
	if d := cv.DPI(); d > 0 {
		gs = float64(d) / 96
	}
	v.w, v.h = int(float64(r.Width)/gs+0.999), int(float64(r.Height)/gs+0.999) // design units
	edgeW, edgeH = r.Width, r.Height
	defer func() { edgeW, edgeH = 0, 0 }()
	v.hits = v.hits[:0]
	v.items = v.items[:0]
	fillRect(cv, rect{0, 0, v.w + 2, v.h + 2}, v.background())
	saved := activeGraphs
	defer func() { activeGraphs = saved }()
	activeGraphs = &v.graphs
	v.graphs.begin()
	v.paintFn(cv, v.w, v.h)
	v.graphs.end()
	activeGraphs = saved
	if v.graphs.len() > 0 {
		registerGraphOwner(v)
	}
	sweepGraphCaches(time.Now())
	if v.keyboard && v.cw.Focused() && focusCue() && len(v.hits) > 0 {
		focused := v.hits[0]
		for _, item := range v.hits {
			if item.id == v.keyHit {
				focused = item
				break
			}
		}
		v.keyHit = focused.id
		r := focused.r
		focusRect := rect{int(float64(r.X) / gs), int(float64(r.Y) / gs), int(float64(r.W) / gs), int(float64(r.H) / gs)}
		ring := focused.ring
		if ring == (corners{}) {
			ring = allCorners(rSm)
		}
		strokeCorners(cv, focusRect, ring, 2, T.Focus)
	}
	if v.acc {
		v.ensureUIA()
		v.announce()
	}
	return nil
}

// keyCues is set while the keyboard is what moves the focus.
var keyCues bool

// focusCue reports whether to draw the focus ring: while the keyboard is in
// use, always in high contrast, and always when Windows is set to underline
// access keys (Settings > Accessibility > Keyboard).
func focusCue() bool { return keyCues || highContrast || systemCues() }

var systemCues = sync.OnceValue(func() bool {
	const spiGetKeyboardCues = 0x100A
	var on int32
	win.SystemParametersInfo(spiGetKeyboardCues, 0, unsafe.Pointer(&on), 0)
	return on != 0
})

// canvasKey is the keyboard handling shared by accessible canvases without a
// page handler of their own (the sidebar, the footer, the drive strip):
// arrows move between items, Home/End jump, Space or Enter activates.
func (v *canvasView) canvasKey(key walk.Key, mods walk.Modifiers) bool {
	if mods != 0 || !v.keyboard {
		return false
	}
	switch key {
	case walk.KeyUp, walk.KeyLeft:
		v.moveKeyboard(-1)
	case walk.KeyDown, walk.KeyRight:
		v.moveKeyboard(1)
	case walk.KeyHome:
		v.keyHit = ""
		v.moveKeyboard(1)
	case walk.KeyEnd:
		v.keyHit = ""
		v.moveKeyboard(-1)
	case walk.KeySpace, walk.KeyReturn:
		if v.keyHit == "" && len(v.hits) > 0 {
			v.keyHit = v.hits[0].id
		}
		v.click(v.keyHit)
	default:
		return false
	}
	return true
}

// moveKeyboard keeps focus tied to an action ID across repaints.
func (v *canvasView) moveKeyboard(direction int) (rect, bool) {
	if len(v.hits) == 0 {
		return rect{}, false
	}
	i := -1
	for j, h := range v.hits {
		if h.id == v.keyHit {
			i = j
			break
		}
	}
	if i < 0 {
		if direction < 0 {
			i = len(v.hits) - 1
		} else {
			i = 0
		}
	} else {
		i = (i + direction + len(v.hits)) % len(v.hits)
	}
	v.keyHit = v.hits[i].id
	v.invalidate()
	return v.hits[i].r, true
}

// addHit registers a clickable area for the current paint.
func (v *canvasView) addHit(r rect, id string) { v.hits = append(v.hits, hit{r: r.px(), id: id}) }

// ringRadius gives the item registered last a focus ring with its own corners.
func (v *canvasView) ringRadius(radius int) { v.ringCorners(allCorners(radius)) }

func (v *canvasView) ringCorners(k corners) {
	if n := len(v.hits); n > 0 {
		v.hits[n-1].ring = k
	}
}

func (v *canvasView) hitAt(x, y int) string {
	for i := len(v.hits) - 1; i >= 0; i-- {
		if v.hits[i].r.contains(x, y) {
			return v.hits[i].id
		}
	}
	return ""
}

func (v *canvasView) invalidate() {
	v.invalidations++
	if v.cw != nil {
		_ = v.cw.Invalidate()
	}
}

// declare builds the declarative widget. min/max of 0 mean "unconstrained".
func (v *canvasView) declare(minW, minH, maxW, maxH, stretch int) decl.CustomWidget {
	style := uint32(0)
	if v.keyboard {
		style = win.WS_TABSTOP
	}
	name := v.accName
	if name == "" {
		name = v.keyName
	}
	return decl.CustomWidget{
		Style:               style,
		Accessibility:       decl.Accessibility{Name: name, Description: v.keyName},
		AssignTo:            &v.cw,
		InvalidatesOnResize: true,
		PaintMode:           decl.PaintBuffered,
		MinSize:             decl.Size{Width: minW, Height: minH},
		MaxSize:             decl.Size{Width: maxW, Height: maxH},
		StretchFactor:       stretch,
		Paint:               v.paint,
		OnMouseMove: func(x, y int, b walk.MouseButton) {
			wasLeft := v.left
			v.mx, v.my, v.left = x, y, b&walk.LeftButton != 0
			id := v.hitAt(x, y)
			if v.left != wasLeft && v.down != "" {
				v.invalidate() // a held item is drawn pressed only while the button is down
			}
			if v.focusHook && !v.tracking && (id != "" || v.onMove != nil) {
				event := win.TRACKMOUSEEVENT{DwFlags: win.TME_LEAVE, HwndTrack: v.cw.Handle()}
				event.CbSize = uint32(unsafe.Sizeof(event))
				if win.TrackMouseEvent(&event) {
					v.tracking = true
					walk.App().AddPreTranslateHandlerForHWND(event.HwndTrack, v)
				}
			}
			if id != v.hover {
				v.hover = id
				if id != "" {
					v.cw.SetCursor(walk.CursorHand())
				} else {
					v.cw.SetCursor(walk.CursorArrow())
				}
				v.invalidate()
			}
			if v.onMove != nil {
				v.onMove(x, y)
			}
		},
		OnMouseDown: v.mouseDown,
		OnMouseUp:   v.mouseUp,
	}
}

// Pressing and releasing repaint only when they change what is drawn: the
// pressed item, the hovered item or the keyboard item. A click on empty space
// (or on a graph) costs nothing; focus changes repaint through
// FocusedChanged, and click handlers invalidate what they change.
func (v *canvasView) mouseDown(x, y int, b walk.MouseButton) {
	v.mx, v.my, v.left = x, y, b == walk.LeftButton
	keyCues = false
	if !v.left {
		if v.down != "" {
			v.down = ""
			v.invalidate()
		}
		return
	}
	down, hover, keyHit := v.down, v.hover, v.keyHit
	v.down = v.hitAt(x, y)
	v.hover = v.down
	if v.keyboard && v.cw != nil {
		_ = v.cw.SetFocus()
	}
	if v.keyboard && v.down != "" {
		v.keyHit = v.down
	}
	if v.down != down || v.hover != hover || v.keyHit != keyHit {
		v.invalidate()
	}
}

func (v *canvasView) mouseUp(x, y int, b walk.MouseButton) {
	v.mx, v.my, v.left = x, y, false
	id := v.hitAt(x, y)
	was := v.down
	v.down = ""
	if was != "" {
		v.invalidate()
	}
	if id != "" && id == was && v.onClick != nil {
		v.onClick(id, b)
	}
}

// Walk has no mouse-leave event for a CustomWidget. Listen for the native
// notification only while the pointer is over this canvas.
func (v *canvasView) OnPreTranslate(msg *win.MSG) bool {
	if msg.Message == win.WM_MOUSELEAVE && v.cw != nil && msg.HWnd == v.cw.Handle() {
		v.stopTracking()
		hovered := v.hover != ""
		v.mx, v.my, v.hover = -1, -1, ""
		if v.onMove != nil && !v.left {
			v.onMove(-1, -1) // invalidates if the page draws something under the mouse
		}
		if hovered {
			v.invalidate()
		}
	}
	return false
}

func (v *canvasView) stopTracking() {
	if v.tracking {
		walk.App().DeletePreTranslateHandlerForHWND(v.cw.Handle())
		v.tracking = false
	}
}

// attachWheel wires the wheel after creation (the declarative struct has no field).
func (v *canvasView) attachWheel() {
	if v.cw == nil {
		return
	}
	v.cw.MouseWheel().Attach(func(x, y int, b walk.MouseButton) {
		if v.onWheel != nil {
			v.onWheel(int(int16(uint32(b) >> 16)))
		}
	})
}

// ---- flat button ------------------------------------------------------------

// button is a small owner-drawn push/toggle button.
type button struct {
	v       *canvasView
	text    string
	glyph   string
	enabled bool
	active  bool // toggled on
	danger  bool
	accent  bool
	toggle  bool
	onClick func()
	width   int // a fixed width; 0 fits the label (see toolbar.go)
	tip     string
	also    []string // other labels it can show
	form    buttonForm
	away    bool // hidden, so it takes no room in its row
	// glyphRight puts the glyph after the text (a drop-down chevron).
	glyphRight bool
	// alone is such a button's icon where there is no room for its label.
	alone string
	// first and last mark the ends of a connected group; grouped its members.
	grouped, first, last bool
}

func newButton(text, glyph string, onClick func()) *button {
	b := &button{text: text, glyph: glyph, enabled: true, onClick: onClick}
	b.v = newCanvasView(b.draw)
	b.v.onClick = func(id string, _ walk.MouseButton) {
		if b.enabled && b.onClick != nil {
			b.onClick()
		}
	}
	return b
}

func (b *button) widget() decl.CustomWidget {
	width := b.size(b.form)
	w := b.v.declare(width, commandH, width, commandH, 0)
	w.Style = win.WS_TABSTOP
	w.Enabled = b.enabled
	w.Accessibility = decl.Accessibility{Name: b.accessibleName(), Description: b.tip, Role: decl.AccRolePushbutton, DefaultAction: "Press"}
	w.ToolTipText = b.tip
	if b.tip == "" {
		w.ToolTipText = b.text
	}
	mouseDown := w.OnMouseDown
	w.OnMouseDown = func(x, y int, btn walk.MouseButton) {
		if btn == walk.LeftButton {
			_ = b.v.cw.SetFocus()
		}
		mouseDown(x, y, btn)
	}
	w.OnKeyDown = func(key walk.Key) {
		if b.enabled && (key == walk.KeySpace || key == walk.KeyReturn) {
			b.v.down = "b"
			b.v.invalidate()
		}
	}
	w.OnKeyUp = func(key walk.Key) {
		pressed := b.v.down == "b"
		b.v.down = ""
		b.v.invalidate()
		if pressed && b.enabled && (key == walk.KeySpace || key == walk.KeyReturn) && b.onClick != nil {
			b.onClick()
		}
	}
	return w
}

func (b *button) set(enabled, active bool) {
	if b.enabled != enabled || b.active != active {
		b.enabled, b.active = enabled, active
		if !enabled {
			b.v.down, b.v.hover = "", ""
		}
		if b.v.cw != nil {
			b.v.cw.SetEnabled(enabled)
			if b.toggle {
				_ = b.v.cw.Accessibility().SetName(b.accessibleName())
			}
		}
		b.v.invalidate()
	}
}

func (b *button) setText(s string) {
	if b.text != s {
		b.text = s
		if b.v.cw != nil {
			_ = b.v.cw.Accessibility().SetName(b.accessibleName())
		}
		b.v.invalidate()
	}
}

func (b *button) accessibleName() string {
	name := b.text
	if name == "" {
		name = b.tip
	}
	if b.toggle {
		if b.active {
			return name + ", on"
		}
		return name + ", off"
	}
	return name
}

// draw paints a Material 3 button. The default is a neutral tonal pill, an
// accent button is the filled primary, a destructive one sits on the error
// container, and a switched-on toggle is filled with secondary and squares its
// corners. Hover and press lay the content colour over the container.
func (b *button) draw(cv *walk.Canvas, w, h int) {
	r := rect{0, 0, w, h}
	if b.grouped {
		groupItem(cv, r, b.text, b.active, b.v.hover == "b" || b.v.down == "b", b.first, b.last)
		if b.v.cw != nil && b.v.cw.Focused() && focusCue() {
			ink := T.Text
			if b.active {
				ink = T.OnSecond
				if highContrast {
					ink = T.OnAccent
				}
			}
			strokeCorners(cv, r.inset(2), groupCorners(b.active, b.first, b.last), 2, ink)
		}
		b.v.addHit(rect{0, 0, w, h}, "b")
		return
	}
	ground := b.v.background()
	fill, ink, radius := T.High, T.Text, rFull
	pressed, hovered := b.v.down == "b" && (!b.v.left || b.v.hover == "b"), b.v.hover == "b"
	stroke := fill
	switch {
	case highContrast:
		fill, stroke = ground, T.Text
		if !b.enabled {
			ink, stroke = T.Disabled, T.Disabled // the system's own disabled-text colour
		} else if b.active || b.accent || pressed || hovered {
			fill, ink = T.Accent, T.OnAccent
		}
	case !b.enabled:
		fill, ink = blend(T.Text, ground, 0.06), blend(T.Text, ground, 0.38)
	case b.danger:
		fill, ink = T.BadTint, T.OnBadTint
	case b.accent:
		fill, ink = T.Accent, T.OnAccent
	case b.active:
		fill, ink = T.Second, T.OnSecond
	}
	if b.active {
		radius = rMd
	}
	if b.enabled && !highContrast {
		if pressed {
			fill, radius = over(fill, ink, statePress+stateHover), rSm
		} else if hovered {
			fill = over(fill, ink, stateHover)
		}
	}
	fillRound(cv, r, radius, fill)
	if highContrast {
		strokeRound(cv, r, radius, stroke)
	}
	if b.enabled && b.v.cw != nil && b.v.cw.Focused() && focusCue() {
		strokeThick(cv, r.inset(2), max(radius-2, 0), 2, ink)
	}
	if b.enabled {
		b.v.addHit(rect{0, 0, w, h}, "b")
	}
	if pressed && highContrast {
		r.Y++ // a tactile cue when Windows controls both colours
	}
	font := uiSemibold(10) // label large
	icon := b.glyph != "" && (b.form != formLabel || b.text == "")
	switch {
	case b.glyphRight && b.form == formIcon && b.alone != "":
		drawText(cv, b.alone, iconFont(11), ink, r, taCenter)
	case b.glyphRight:
		drawText(cv, b.text, font, ink, rect{16, r.Y, w - 42, r.H}, taLeft)
		drawText(cv, b.glyph, iconFont(8), ink, rect{w - 28, r.Y, 16, r.H}, taCenter)
	case icon && (b.form == formIcon || b.text == ""):
		drawText(cv, b.glyph, iconFont(11), ink, r, taCenter)
	case icon:
		label := min(textWidth(cv, b.text, font), w-24-2*8)
		x := (w-label-24)/2 - 1
		drawText(cv, b.glyph, iconFont(11), ink, rect{x, r.Y + 1, 18, r.H}, taCenter)
		drawText(cv, b.text, font, ink, rect{x + 24, r.Y, label + 2, r.H}, taLeft)
	default:
		drawText(cv, b.text, font, ink, r.inset(2), taCenter)
	}
}

// menuItem is one entry of a popup menu built at click time.
type menuItem struct {
	text    string
	checked bool
	off     bool   // shown but not available
	do      func() // nil: a separator
}

// popupMenu shows items as a menu just below widget w. Walk only exposes menus
// as context menus, so the menu is attached to w and opened with a synthetic
// WM_CONTEXTMENU at the widget's bottom-left corner.
func popupMenu(w walk.Widget, items []menuItem) {
	if w == nil {
		return
	}
	m, err := walk.NewMenu()
	if err != nil {
		return
	}
	for _, it := range items {
		if it.do == nil {
			_ = m.Actions().Add(walk.NewSeparatorAction())
			continue
		}
		a := walk.NewAction()
		_ = a.SetEnabled(!it.off)
		_ = a.SetText(it.text)
		_ = a.SetChecked(it.checked)
		do := it.do
		a.Triggered().Attach(func() { do() })
		_ = m.Actions().Add(a)
	}
	w.SetContextMenu(m)
	var rc win.RECT
	win.GetWindowRect(win.HWND(w.Handle()), &rc)
	lp := uintptr(uint32(uint16(int16(rc.Left))) | uint32(uint16(int16(rc.Bottom)))<<16)
	win.SendMessage(win.HWND(w.Handle()), win.WM_CONTEXTMENU, uintptr(w.Handle()), lp)
	// TrackPopupMenu posts the chosen item's WM_COMMAND rather than sending it.
	// Disposing now would unregister the actions before that message arrives
	// (the click would do nothing), so dispose from a later posted message.
	// The app-level queue needs no form; the per-form one is equivalent when
	// the widget has one.
	if f := w.Form(); f != nil {
		f.Synchronize(func() {
			w.SetContextMenu(nil)
			m.Dispose()
		})
	} else {
		walk.App().Synchronize(func() {
			w.SetContextMenu(nil)
			m.Dispose()
		})
	}
}
