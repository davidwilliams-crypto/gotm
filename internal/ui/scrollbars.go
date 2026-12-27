//go:build windows

package ui

import (
	"unsafe"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"
)

// A list view's own scroll bars cannot be recoloured: in the dark theme they
// lay an almost black band along the card's right and bottom edges. gotm keeps
// them running, because the list, the wheel and assistive technology rely on
// them, but lets the list view reach past its frame by exactly their size: the
// rows get the whole card, and a slim thumb is painted in the card's margin.
// High contrast keeps the system's bars.

const (
	scrollGutter = 12 // the card's right margin and bottom end, in design units
	scrollThumb  = 4
	scrollGrip   = 6 // the thumb under the pointer
	lvmScroll    = 0x1014
)

// scrollSpan is one direction's range, in the list view's own scroll units:
// rows down, pixels across.
type scrollSpan struct{ max, page, pos int }

func (s scrollSpan) needed() bool { return s.page > 0 && s.max > s.page }

// thumb places the thumb on a track of n pixels.
func (s scrollSpan) thumb(n, least int) (at, size int) {
	if !s.needed() || n <= 0 {
		return 0, 0
	}
	size = clampI(n*s.page/s.max, min(least, n), n)
	return (n - size) * clampI(s.pos, 0, s.max-s.page) / (s.max - s.page), size
}

// posAt is the position that puts the thumb's start at the given track pixel.
func (s scrollSpan) posAt(at, n, size int) int {
	if n <= size {
		return s.pos
	}
	room := n - size
	return clampI((at*(s.max-s.page)+room/2)/room, 0, s.max-s.page)
}

// scrollBar is one painted bar of a table.
type scrollBar struct {
	v     *canvasView
	owner *tableBars
	down  bool // along the right edge
	span  scrollSpan
	hover bool
	drag  bool
	grab  int // pixels between the thumb's start and the pointer
}

// tableBars are the two painted bars of one table card, or of a dialog's list
// or text box.
type tableBars struct {
	lv    win.HWND
	rows  bool // a list view: scrolls by its own message, in rows and pixels
	side  scrollBar
	foot  scrollBar
	w, h  int32 // the size the table gave the list view
	shown int32 // the native bars the list view has been extended for
	depth int   // messages being handled inside one another
}

var (
	cardBars []*tableBars                // made with their card, waiting for its table
	barsOf   = map[win.HWND]*tableBars{} // list view -> its bars
)

func newTableBars() *tableBars {
	b := newBars()
	b.rows = true
	cardBars = append(cardBars, b)
	return b
}

func newBars() *tableBars {
	b := &tableBars{}
	b.side.init(b, true)
	b.foot.init(b, false)
	return b
}

func (s *scrollBar) init(owner *tableBars, down bool) {
	s.owner, s.down = owner, down
	s.v = newCanvasView(nil)
	s.v.onMove = s.move
}

// adopt connects the bars declared in tv's card to its list view.
func adoptBars(tv *walk.TableView) {
	lvs := listViews(tv)
	for i, b := range cardBars {
		if b.side.v.cw == nil || b.side.v.cw.Parent() != tv.Parent() || len(lvs) == 0 {
			continue
		}
		cardBars = append(cardBars[:i:i], cardBars[i+1:]...)
		b.lv = lvs[len(lvs)-1] // the list that scrolls; a frozen one stands still
		for _, lv := range lvs {
			if win.IsWindowVisible(lv) {
				b.lv = lv
			}
		}
		b.connect()
		return
	}
}

// connect starts painting the bars of b.lv, whose hook must pass its messages
// through follow.
func (b *tableBars) connect() {
	barsOf[b.lv] = b
	for _, s := range []*scrollBar{&b.side, &b.foot} {
		if s.v.cw == nil {
			continue
		}
		s.v.cw.MouseDown().Attach(s.press)
		s.v.cw.MouseUp().Attach(func(int, int, walk.MouseButton) {
			s.drag = false
			s.v.invalidate()
		})
	}
	var rc win.RECT
	win.GetWindowRect(b.lv, &rc)
	b.w, b.h = rc.Right-rc.Left, rc.Bottom-rc.Top
	b.refit()
}

// follow hands a message to the control's own window procedure and keeps the
// bars in step with it.
func (b *tableBars) follow(prev uintptr, h win.HWND, msg uint32, wp, lp uintptr) uintptr {
	if msg == win.WM_WINDOWPOSCHANGING && lp != 0 {
		b.extend((*win.WINDOWPOS)(ptrFrom(lp)))
	}
	b.depth++
	r := win.CallWindowProc(prev, h, msg, wp, lp)
	if b.depth--; b.depth == 0 { // not from within the control's own layout
		b.settle()
	}
	switch msg {
	case win.WM_PAINT, win.WM_NCPAINT, win.WM_SIZE, win.LVM_SETITEMCOUNT:
		b.sync()
	}
	return r
}

const bothBars = win.WS_VSCROLL | win.WS_HSCROLL

// extend adds the size of the bars now shown to the size the table asks for.
func (b *tableBars) extend(p *win.WINDOWPOS) {
	if p.Flags&win.SWP_NOSIZE != 0 {
		return
	}
	b.w, b.h = p.Cx, p.Cy
	b.shown = win.GetWindowLong(b.lv, win.GWL_STYLE) & bothBars
	if highContrast {
		return
	}
	dpi := win.GetDpiForWindow(b.lv)
	if b.shown&win.WS_VSCROLL != 0 {
		p.Cx += win.GetSystemMetricsForDpi(win.SM_CXVSCROLL, dpi)
	}
	if b.shown&win.WS_HSCROLL != 0 {
		p.Cy += win.GetSystemMetricsForDpi(win.SM_CYHSCROLL, dpi)
	}
}

// settle follows a bar that came or went. The list view then lays itself out
// for the same client area as before, so this never swings back and forth.
func (b *tableBars) settle() {
	for range 3 {
		if win.GetWindowLong(b.lv, win.GWL_STYLE)&bothBars == b.shown {
			break
		}
		b.refit()
	}
}

func (b *tableBars) refit() {
	win.SetWindowPos(b.lv, 0, 0, 0, b.w, b.h, win.SWP_NOMOVE|win.SWP_NOZORDER|win.SWP_NOACTIVATE)
}

// sync repaints a bar when what it shows has changed.
func (b *tableBars) sync() {
	for _, s := range []*scrollBar{&b.side, &b.foot} {
		if span := s.read(); span != s.span {
			s.span = span
			s.v.invalidate()
		}
	}
}

func (s *scrollBar) read() scrollSpan {
	bar, style := int32(win.SB_HORZ), int32(win.WS_HSCROLL)
	if s.down {
		bar, style = win.SB_VERT, win.WS_VSCROLL
	}
	if highContrast || win.GetWindowLong(s.owner.lv, win.GWL_STYLE)&style == 0 {
		return scrollSpan{}
	}
	if s.owner.rows && win.SendMessage(s.owner.lv, lvmGetItemCount, 0, 0) == 0 {
		return scrollSpan{} // nothing to scroll to
	}
	si := win.SCROLLINFO{FMask: win.SIF_ALL}
	si.CbSize = uint32(unsafe.Sizeof(si))
	if !win.GetScrollInfo(s.owner.lv, bar, &si) {
		return scrollSpan{}
	}
	return scrollSpan{max: int(si.NMax-si.NMin) + 1, page: int(si.NPage), pos: int(si.NPos - si.NMin)}
}

// track returns the bar's length and the pointer's place along it, in pixels.
func (s *scrollBar) track(x, y int) (length, at int) {
	b := s.v.cw.ClientBoundsPixels()
	if s.down {
		return b.Height, y
	}
	// The bottom bar runs under the rows, clear of the card's round corners.
	inset := s.v.cw.IntFrom96DPI(rLg)
	return b.Width - 2*inset, x - inset
}

func (s *scrollBar) thumb(length int) (at, size int) {
	return s.span.thumb(length, s.v.cw.IntFrom96DPI(28))
}

func (s *scrollBar) move(x, y int) {
	n, p := s.track(x, y)
	at, size := s.thumb(n)
	if s.drag && s.v.left {
		s.scrollTo(s.span.posAt(p-s.grab, n, size))
		return
	}
	s.drag = false
	if hover := x >= 0 && y >= 0 && size > 0 && p >= at && p < at+size; hover != s.hover {
		s.hover = hover
		s.v.invalidate()
	}
}

// press takes hold of the thumb, or moves one page towards the pointer.
func (s *scrollBar) press(x, y int, b walk.MouseButton) {
	n, p := s.track(x, y)
	at, size := s.thumb(n)
	if b != walk.LeftButton || size == 0 {
		return
	}
	switch {
	case p < at:
		s.scrollTo(s.span.pos - s.span.page)
	case p >= at+size:
		s.scrollTo(s.span.pos + s.span.page)
	default:
		s.drag, s.grab = true, p-at
		s.v.invalidate()
	}
}

func (s *scrollBar) scrollTo(pos int) {
	s.span = s.read()
	by := clampI(pos, 0, max(0, s.span.max-s.span.page)) - s.span.pos
	if by == 0 {
		return
	}
	lv, dx, dy := s.owner.lv, by, 0
	if !s.owner.rows {
		win.SendMessage(lv, win.WM_VSCROLL, uintptr(win.SB_THUMBPOSITION|(s.span.pos+by)<<16), 0)
		s.owner.sync()
		return
	}
	if s.down {
		var row win.RECT // left = LVIR_BOUNDS, the whole row
		top := win.SendMessage(lv, win.LVM_GETTOPINDEX, 0, 0)
		if sendPtr(lv, win.LVM_GETITEMRECT, top, uintptr(unsafe.Pointer(&row))) == 0 {
			return
		}
		dx, dy = 0, by*int(row.Bottom-row.Top)
	}
	win.SendMessage(lv, lvmScroll, uintptr(dx), uintptr(dy))
	win.UpdateWindow(lv)
	s.owner.sync()
}

// paint draws the thumb over the card's ground, which is already in place.
func (s *scrollBar) paint(cv *walk.Canvas) {
	n, _ := s.track(0, 0)
	at, size := s.thumb(n)
	if size == 0 {
		return
	}
	wide, ink := sc(scrollThumb), T.Stroke
	if s.hover || s.drag {
		wide, ink = sc(scrollGrip), T.Muted
	}
	b := s.v.cw.ClientBoundsPixels()
	r := walk.Rectangle{X: (b.Width - wide) / 2, Y: at, Width: wide, Height: size}
	if !s.down {
		r = walk.Rectangle{X: sc(rLg) + at, Y: (b.Height-wide)/2 - sc(1), Width: size, Height: wide}
	}
	paintShape(cv.HDC(), r, allCorners(wide/2), 0, ink)
}
