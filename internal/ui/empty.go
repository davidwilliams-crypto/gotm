//go:build windows

package ui

import (
	"math"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"
)

// emptyNote explains why a page has nothing to show, and what to do about it.
type emptyNote struct{ glyph, title, hint string }

// drawEmpty centres a note in an area given in device pixels: an icon on a
// tinted disc, a title and one or two lines of advice.
func drawEmpty(hdc win.HDC, dpi int, r walk.Rectangle, n emptyNote, ground walk.Color) {
	px := func(v int) int { return int(math.Round(float64(v) * float64(dpi) / 96)) }
	textWidthMu.Lock()
	title, hint := measureFont(uiSemibold(12), dpi), measureFont(uiFont(10), dpi)
	textWidthMu.Unlock()
	side := px(16)
	hintW := min(r.Width-2*side, px(460))
	disc, gap, titleH, hintH := px(56), px(14), px(26), wrappedHeight(hdc, n.hint, hint, hintW)
	whole := disc + gap + titleH + hintH
	if r.Height < whole+px(8) { // no room for the picture
		disc, gap, whole = 0, 0, titleH+hintH
	}
	if r.Height < titleH || r.Width < px(120) {
		return
	}
	y := r.Y + max(0, (r.Height-whole)/2)
	if disc > 0 {
		at := walk.Rectangle{X: r.X + (r.Width-disc)/2, Y: y, Width: disc, Height: disc}
		fill, ink := T.Tint, T.OnTint
		if highContrast {
			fill, ink = ground, T.Text
		}
		paintShape(hdc, at, allCorners(disc/2), 0, fill)
		if highContrast {
			paintShape(hdc, at, allCorners(disc/2), 1, ink)
		}
		drawTextPixels(hdc, n.glyph, glyphFont(iconFont(18), dpi), ink, at, win.DT_CENTER|win.DT_VCENTER|win.DT_SINGLELINE)
		y += disc + gap
	}
	drawTextPixels(hdc, n.title, title, T.Text, walk.Rectangle{X: r.X + side, Y: y, Width: r.Width - 2*side, Height: titleH}, win.DT_CENTER|win.DT_SINGLELINE|win.DT_END_ELLIPSIS)
	drawTextPixels(hdc, n.hint, hint, T.Muted, walk.Rectangle{X: r.X + (r.Width-hintW)/2, Y: y + titleH, Width: hintW, Height: min(hintH, r.Y+r.Height-y-titleH)}, win.DT_CENTER|win.DT_WORDBREAK|win.DT_END_ELLIPSIS)
}

// wrappedHeight is the height in pixels of text broken into lines of a width.
func wrappedHeight(hdc win.HDC, s string, f win.HFONT, w int) int {
	text, err := syscallUTF16(s)
	if err != nil || w <= 0 {
		return 0
	}
	defer win.SelectObject(hdc, win.SelectObject(hdc, win.HGDIOBJ(f)))
	rc := win.RECT{Right: int32(w), Bottom: 1}
	win.DrawTextEx(hdc, text, -1, &rc, win.DT_WORDBREAK|win.DT_EDITCONTROL|win.DT_NOPREFIX|win.DT_CALCRECT, nil)
	return int(rc.Bottom)
}

// drawTextPixels draws text in device pixels with a GDI font.
func drawTextPixels(hdc win.HDC, s string, f win.HFONT, ink walk.Color, r walk.Rectangle, flags uint32) {
	text, err := syscallUTF16(s)
	if err != nil || s == "" || r.Width <= 0 || r.Height <= 0 {
		return
	}
	defer win.SelectObject(hdc, win.SelectObject(hdc, win.HGDIOBJ(f)))
	win.SetBkMode(hdc, win.TRANSPARENT)
	old := win.SetTextColor(hdc, win.COLORREF(colorref(ink)))
	rc := win.RECT{Left: int32(r.X), Top: int32(r.Y), Right: int32(r.X + r.Width), Bottom: int32(r.Y + r.Height)}
	win.DrawTextEx(hdc, text, -1, &rc, flags|win.DT_NOPREFIX, nil)
	win.SetTextColor(hdc, old)
}

// emptyOf supplies, per table, the note to paint while the table has no rows.
var emptyOf = map[win.HWND]func() emptyNote{}

// paintEmpty paints the note below the header of a list view without rows.
func paintEmpty(table, lv win.HWND, hdc win.HDC) {
	note := emptyOf[table]
	if note == nil || win.SendMessage(lv, lvmGetItemCount, 0, 0) != 0 {
		return
	}
	var rc, head win.RECT
	win.GetClientRect(table, &rc)
	win.GetClientRect(headerOf[lv], &head)
	n := note()
	if n.title == "" {
		return
	}
	drawEmpty(hdc, int(win.GetDpiForWindow(lv)), walk.Rectangle{Y: int(head.Bottom), Width: int(rc.Right), Height: int(rc.Bottom - head.Bottom)}, n, T.TableBG)
}

// noMatches is the note for a search without results.
func noMatches(query string) emptyNote {
	return emptyNote{"\uE721", "No matches for “" + query + "”", "Try fewer letters, or press Esc to clear the search."}
}
