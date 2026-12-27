//go:build windows

package ui

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"
	"github.com/tailscale/win"
)

// Native controls cannot have rounded corners, so the Material containers
// around them are assembled: thin canvases paint the rounded ends, and the
// composite between them carries the container's flat colour.

// Composites that are not the page ground carry one of these names, which is
// how a palette change finds their colour again.
const (
	surfaceCard   = "card"   // a table's card
	surfaceSearch = "search" // the search bar
)

// surfaceOf is the colour a composite's brush should have now.
func surfaceOf(c *walk.Composite) walk.Color {
	switch c.Name() {
	case surfaceCard:
		return T.TableBG
	case surfaceSearch, surfaceField:
		return T.High
	}
	return T.Bg
}

const cardCap = 8 // height of a table card's rounded top; its foot also holds the scroll bar

// tableCard frames a table in a rounded card with gotm's own scroll bars.
func tableCard(table decl.TableView) decl.Widget {
	bars := newTableBars()
	end := func(v *canvasView, h int, top bool) decl.Widget {
		v.paintFn = func(cv *walk.Canvas, w, h int) {
			r, k := rect{0, 0, w, h * 3}, corners{rLg, rLg, 0, 0}
			if !top {
				r.Y, k = -2*h, corners{0, 0, rLg, rLg}
			}
			fillShape(cv, r, k, T.TableBG)
			if highContrast {
				paintShape(cv.HDC(), r.wr(), devCorners(r, k), 1, T.Edge)
			}
			if !top {
				bars.foot.paint(cv)
			}
		}
		return v.declare(0, h, 0, h, 0)
	}
	bars.side.v.paintFn = func(cv *walk.Canvas, w, h int) {
		fillRect(cv, rect{0, 0, w + 1, h + 1}, T.TableBG)
		if highContrast {
			b := bars.side.v.cw.ClientBoundsPixels()
			fillRectPixels(cv.HDC(), walk.Rectangle{X: b.Width - 1, Width: 1, Height: b.Height}, T.Edge)
		}
		bars.side.paint(cv)
	}
	table.StretchFactor = bodyStretch
	return decl.Composite{
		StretchFactor: bodyStretch,
		Background:    decl.SolidColorBrush{Color: T.Bg},
		Layout:        decl.VBox{MarginsZero: true, SpacingZero: true},
		Children: []decl.Widget{
			end(newCanvasView(nil), cardCap, true),
			decl.Composite{
				Name:          surfaceCard,
				StretchFactor: bodyStretch,
				Background:    decl.SolidColorBrush{Color: T.TableBG},
				Layout:        decl.HBox{Margins: decl.Margins{Left: 8}, SpacingZero: true},
				Children:      []decl.Widget{table, bars.side.v.declare(scrollGutter, 0, scrollGutter, 0, 0)},
			},
			end(bars.foot.v, scrollGutter+2, false),
		},
	}
}

// ---- search bar -----------------------------------------------------------------

const searchWidth = 380 // the whole row in the smallest window

const searchKey = "  (Ctrl+F)" // ends a search bar's placeholder

// searchWidthFor is the width a search bar needs to show its placeholder.
func searchWidthFor(placeholder string) int {
	return min(searchWidth, labelWidth(placeholder, uiFont(10), screenDPI())+2*38+12)
}

// searchBar is a Material search bar: a pill with a leading icon, gotm's
// native edit (kept for keyboard editing and assistive technology) and a
// trailing Clear button that is focusable only while there is text.
func searchBar(edit **walk.LineEdit, name string, changed func()) decl.Widget {
	lead := newCanvasView(func(cv *walk.Canvas, w, h int) {
		fillRect(cv, rect{0, 0, w + 1, h + 1}, T.Bg)
		fillShape(cv, rect{0, 0, w + h, h}, allCorners(rFull), T.High)
		searchEdge(cv, *edit, rect{0, 0, w + h, h})
		drawText(cv, "\uE721", iconFont(11), T.Muted, rect{12, 0, 20, h}, taCenter)
	})
	clear := newButton("", "\uE894", func() {
		_ = (*edit).SetFocus()
		_ = (*edit).SetText("")
	})
	clear.width, clear.enabled, clear.tip = 38, false, "Clear search (Esc)"
	clear.v.paintFn = func(cv *walk.Canvas, w, h int) {
		fillRect(cv, rect{0, 0, w + 1, h + 1}, T.Bg)
		fillShape(cv, rect{-h, 0, w + h, h}, allCorners(rFull), T.High)
		searchEdge(cv, *edit, rect{-h, 0, w + h, h})
		if !clear.enabled {
			return
		}
		well := rect{w - 32, h/2 - 13, 26, 26}
		switch {
		case clear.v.down == "b":
			fillRound(cv, well, rFull, over(T.High, T.Text, statePress+stateHover))
		case clear.v.hover == "b":
			fillRound(cv, well, rFull, over(T.High, T.Text, stateHover))
		}
		if clear.v.cw != nil && clear.v.cw.Focused() && focusCue() {
			strokeThick(cv, well, rFull, 2, T.Focus)
		}
		drawText(cv, clear.glyph, iconFont(9), T.Text, well, taCenter)
		clear.v.addHit(rect{0, 0, w, h}, "b")
	}
	leading := lead.declare(38, 34, 38, 34, 0)
	leading.OnMouseDown = func(int, int, walk.MouseButton) { _ = (*edit).SetFocus() }
	return decl.Composite{
		Name:       surfaceSearch,
		Background: decl.SolidColorBrush{Color: T.High},
		MinSize:    decl.Size{Width: searchMin, Height: 34}, MaxSize: decl.Size{Width: searchWidth, Height: 34},
		StretchFactor: 4,
		Layout:        decl.HBox{MarginsZero: true, SpacingZero: true},
		Children: []decl.Widget{
			leading,
			decl.LineEdit{
				AssignTo: edit, StretchFactor: bodyStretch, // see bodyStretch: the round ends keep their width
				MinSize: decl.Size{Width: 90, Height: 18}, MaxSize: decl.Size{Width: searchWidth - 76, Height: 18},
				Accessibility: decl.Accessibility{Name: name, Accelerator: "Ctrl+F", Description: "Type to filter. Escape clears the search. Down moves to the results."},
				Background:    decl.SolidColorBrush{Color: T.High}, TextColor: T.Text,
				OnTextChanged: func() {
					clear.set((*edit).Text() != "", false)
					if changed != nil {
						changed()
					}
				},
			},
			clear.widget(),
		},
	}
}

// searchEdge outlines one round end of the search bar: while the edit has the
// focus, and always in high contrast. frameProc draws the lines in between.
func searchEdge(cv *walk.Canvas, edit *walk.LineEdit, r rect) {
	if edit != nil && edit.Focused() {
		strokeThick(cv, r, rFull, 2, T.Focus)
	} else if highContrast {
		strokeRound(cv, r, rFull, T.Stroke)
	}
}

// hints holds the placeholder of each styled edit, and the procedure below.
type editHint struct {
	text string
	prev uintptr
}

var (
	hints    = map[win.HWND]*editHint{}
	hintHook uintptr
)

// plainEdit removes an edit's native frame, so that it sits flush in the
// search bar, and draws its placeholder in the palette's own quiet ink: the
// system's cue banner is too faint on a dark container and cannot be recoloured.
func plainEdit(le *walk.LineEdit, placeholder string) {
	h := win.HWND(le.Handle())
	if hint := hints[h]; hint != nil {
		hint.text = placeholder
		return
	}
	win.SetWindowLong(h, win.GWL_EXSTYLE, win.GetWindowLong(h, win.GWL_EXSTYLE)&^win.WS_EX_CLIENTEDGE)
	win.SetWindowLong(h, win.GWL_STYLE, win.GetWindowLong(h, win.GWL_STYLE)&^win.WS_BORDER)
	win.SetWindowPos(h, 0, 0, 0, 0, 0, win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOZORDER|win.SWP_NOACTIVATE|win.SWP_FRAMECHANGED)
	if hintHook == 0 {
		hintHook = syscall.NewCallback(hintProc)
	}
	hints[h] = &editHint{text: placeholder, prev: win.SetWindowLongPtr(h, win.GWLP_WNDPROC, hintHook)}
	win.InvalidateRect(h, nil, true)
	if bar, ok := le.Parent().(*walk.Composite); ok && (bar.Name() == surfaceSearch || bar.Name() == surfaceField) {
		if bar.Name() == surfaceSearch {
			closeGap(bar)
		}
		frameSurface(bar)
	}
}

type framedSurface struct {
	prev uintptr
	name string
}

var (
	framed    = map[win.HWND]framedSurface{}
	frameHook uintptr
)

// frameSurface draws the straight edges between a container's painted ends:
// around the search bar while it has the focus, and around every container in
// high contrast, where an outline has to do what the fill does elsewhere.
func frameSurface(c *walk.Composite) {
	h := win.HWND(c.Handle())
	if _, done := framed[h]; done {
		return
	}
	if frameHook == 0 {
		frameHook = syscall.NewCallback(frameProc)
	}
	framed[h] = framedSurface{win.SetWindowLongPtr(h, win.GWLP_WNDPROC, frameHook), c.Name()}
}

func frameProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer uiaGuard(&ret, 0)
	h := win.HWND(hwnd)
	f, ok := framed[h]
	if !ok {
		return win.DefWindowProc(h, uint32(msg), wp, lp)
	}
	r := win.CallWindowProc(f.prev, h, uint32(msg), wp, lp)
	switch msg {
	case win.WM_NCDESTROY:
		delete(framed, h)
	case win.WM_ERASEBKGND, win.WM_PAINT:
		if f.name == surfaceField {
			paintField(h)
			break
		}
		focused := f.name == surfaceSearch && win.IsChild(h, win.GetFocus()) && hints[win.GetFocus()] != nil
		if !highContrast && !focused {
			break
		}
		hdc := win.GetDC(h)
		if hdc == 0 {
			break
		}
		defer win.ReleaseDC(h, hdc)
		var rc win.RECT
		win.GetClientRect(h, &rc)
		w, ht := int(rc.Right), int(rc.Bottom)
		if f.name == surfaceSearch {
			line, ink := 1, T.Stroke
			if focused {
				line, ink = max(1, int(win.GetDpiForWindow(h))*2/96), T.Focus
			}
			fillRectPixels(hdc, walk.Rectangle{Width: w, Height: line}, ink)
			fillRectPixels(hdc, walk.Rectangle{Y: ht - line, Width: w, Height: line}, ink)
		} else {
			fillRectPixels(hdc, walk.Rectangle{Width: 1, Height: ht}, T.Edge)
			fillRectPixels(hdc, walk.Rectangle{X: w - 1, Width: 1, Height: ht}, T.Edge)
		}
	}
	return r
}

// paintField rounds the box around a dialog's text box or list, and outlines
// it while its control has the focus. The control itself is clipped out.
func paintField(h win.HWND) {
	hdc := win.GetDC(h)
	if hdc == 0 {
		return
	}
	defer win.ReleaseDC(h, hdc)
	var rc win.RECT
	win.GetClientRect(h, &rc)
	dpi := int(win.GetDpiForWindow(h))
	r := walk.Rectangle{Width: int(rc.Right), Height: int(rc.Bottom)}
	k := allCorners(rMd * dpi / 96)
	fillRectPixels(hdc, r, T.Side)
	paintShape(hdc, r, k, 0, T.High)
	if win.IsChild(h, win.GetFocus()) {
		paintShape(hdc, r, k, max(1, 2*dpi/96), T.Focus)
	} else if highContrast {
		paintShape(hdc, r, k, 1, T.Stroke)
	}
}

// closeGap keeps the last child of a row against the row's end. Walk rounds
// each child's size on its own, which can leave a pixel of the row uncovered.
func closeGap(row *walk.Composite) {
	last := row.Children().At(row.Children().Len() - 1)
	last.AsWindowBase().BoundsChanged().Attach(func() {
		b, end := last.BoundsPixels(), row.ClientBoundsPixels().Width
		if gap := end - b.X - b.Width; gap > 0 && gap < 8 {
			b.Width += gap
			_ = last.SetBoundsPixels(b)
		}
	})
}

func hintProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer uiaGuard(&ret, 0)
	h := win.HWND(hwnd)
	hint := hints[h]
	if hint == nil {
		return win.DefWindowProc(h, uint32(msg), wp, lp)
	}
	r := win.CallWindowProc(hint.prev, h, uint32(msg), wp, lp)
	switch msg {
	case win.WM_NCCALCSIZE:
		// A single-line edit puts its text at the top: start its client area
		// lower, which centres the text in the bar.
		if lp != 0 {
			(*win.RECT)(ptrFrom(lp)).Top += hintDrop(h)
		}
	case win.WM_NCPAINT:
		hint.paintDrop(h)
	case win.WM_NCDESTROY:
		delete(hints, h)
	case win.WM_PAINT:
		if win.SendMessage(h, win.WM_GETTEXTLENGTH, 0, 0) == 0 {
			hint.draw(h)
		}
	case win.WM_SETFOCUS, win.WM_KILLFOCUS:
		win.InvalidateRect(h, nil, true)
		if bar := win.GetParent(h); framed[bar].name != "" { // its outline shows the focus
			win.RedrawWindow(bar, nil, 0, win.RDW_INVALIDATE|win.RDW_ERASE|win.RDW_ALLCHILDREN)
		}
	}
	return r
}

func hintDrop(h win.HWND) int32 { return int32(win.GetDpiForWindow(h)) * 5 / 192 }

func (e *editHint) paintDrop(h win.HWND) {
	dc, _, _ := procGetWindowDC.Call(uintptr(h))
	if dc == 0 {
		return
	}
	defer win.ReleaseDC(h, win.HDC(dc))
	var rc win.RECT
	win.GetWindowRect(h, &rc)
	fillRectPixels(win.HDC(dc), walk.Rectangle{Width: int(rc.Right - rc.Left), Height: int(hintDrop(h))}, T.High)
}

func (e *editHint) draw(h win.HWND) {
	hdc := win.GetDC(h)
	if hdc == 0 {
		return
	}
	defer win.ReleaseDC(h, hdc)
	if f := win.SendMessage(h, win.WM_GETFONT, 0, 0); f != 0 {
		defer win.SelectObject(hdc, win.SelectObject(hdc, win.HGDIOBJ(f)))
	}
	var rc win.RECT
	sendPtr(h, win.EM_GETRECT, 0, uintptr(unsafe.Pointer(&rc)))
	// The shortcut is shown only where all of it fits.
	label := e.text
	if w, _ := measureTextPixels(hdc, label, win.HFONT(win.SendMessage(h, win.WM_GETFONT, 0, 0))); w > int(rc.Right-rc.Left) {
		label = strings.TrimSuffix(label, searchKey)
	}
	text, err := syscallUTF16(label)
	if err != nil {
		return
	}
	win.SetBkMode(hdc, win.TRANSPARENT)
	win.SetTextColor(hdc, win.COLORREF(colorref(T.Muted)))
	win.DrawTextEx(hdc, text, -1, &rc, win.DT_LEFT|win.DT_SINGLELINE|win.DT_NOPREFIX|win.DT_END_ELLIPSIS, nil)
}
