//go:build windows

package ui

import (
	"math"
	"sync"
	"syscall"
	"unsafe"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"
)

// Table headers in the Material style: quiet labels on the card's own ground,
// an arrow on the sorted column and one divider below. The list view's hook
// (lvHookProc) forwards the header's custom-draw notifications here.

const headerHeight = 32 // design units

var (
	hdrHookOnce sync.Once
	hdrHookCB   uintptr
	hdrPrev     = map[win.HWND]uintptr{}
)

func hookHeader(hdr win.HWND) {
	hdrHookOnce.Do(func() { hdrHookCB = syscall.NewCallback(hdrHookProc) })
	if _, done := hdrPrev[hdr]; !done {
		hdrPrev[hdr] = win.SetWindowLongPtr(hdr, win.GWLP_WNDPROC, hdrHookCB)
	}
}

// hdrHookProc makes the header taller than its font alone would.
func hdrHookProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer uiaGuard(&ret, 0)
	h := win.HWND(hwnd)
	prev, hooked := hdrPrev[h]
	if !hooked {
		return win.DefWindowProc(h, uint32(msg), wp, lp)
	}
	r := win.CallWindowProc(prev, h, uint32(msg), wp, lp)
	switch msg {
	case win.WM_NCDESTROY:
		delete(hdrPrev, h)
	case win.HDM_LAYOUT:
		if lp != 0 && !highContrast {
			l := (*win.HDLAYOUT)(ptrFrom(lp))
			tall := int32(math.Round(headerHeight * float64(win.GetDpiForWindow(h)) / 96))
			l.Prc.Top, l.Pwpos.Cy = tall, tall
		}
	}
	return r
}

// drawHeader answers one custom-draw notification.
func drawHeader(d *win.NMCUSTOMDRAW) uintptr {
	switch d.DwDrawStage {
	case win.CDDS_PREPAINT:
		return win.CDRF_NOTIFYITEMDRAW | win.CDRF_NOTIFYPOSTPAINT
	case win.CDDS_ITEMPREPAINT:
		drawHeaderItem(d)
		return win.CDRF_SKIPDEFAULT
	case win.CDDS_POSTPAINT: // the band right of the last column, and the divider
		const hdmGetItemRect = win.HDM_FIRST + 7
		hdr := d.Hdr.HwndFrom
		var rc win.RECT
		win.GetClientRect(hdr, &rc)
		var end int32
		n := win.SendMessage(hdr, win.HDM_GETITEMCOUNT, 0, 0)
		for i := uintptr(0); i < n && n < 1000; i++ { // columns can be reordered
			var r win.RECT
			sendPtr(hdr, hdmGetItemRect, i, uintptr(unsafe.Pointer(&r)))
			end = max(end, r.Right)
		}
		fillRectPixels(d.Hdc, walk.Rectangle{X: int(end), Width: int(rc.Right - end), Height: int(rc.Bottom)}, T.TableBG)
		fillRectPixels(d.Hdc, walk.Rectangle{Y: int(rc.Bottom) - 1, Width: int(rc.Right), Height: 1}, T.Line)
	}
	return win.CDRF_DODEFAULT
}

func drawHeaderItem(d *win.NMCUSTOMDRAW) {
	hdr := d.Hdr.HwndFrom
	var buf [128]uint16
	item := win.HDITEM{Mask: win.HDI_TEXT | win.HDI_FORMAT, PszText: &buf[0], CchTextMax: int32(len(buf))}
	sendPtr(hdr, win.HDM_GETITEM, d.DwItemSpec, uintptr(unsafe.Pointer(&item)))
	dpi := int(win.GetDpiForWindow(hdr))
	px := func(v float64) int32 { return int32(math.Round(v * float64(dpi) / 96)) }
	ground, ink := T.TableBG, T.Muted
	sorted := item.Fmt&(win.HDF_SORTUP|win.HDF_SORTDOWN) != 0
	if sorted {
		ink = T.Text
	}
	const cdisHot = 0x0040
	switch {
	case d.UItemState&win.CDIS_SELECTED != 0:
		ground = over(ground, T.Text, statePress+stateHover)
	case d.UItemState&cdisHot != 0:
		ground = over(ground, T.Text, stateHover)
	}
	rc := d.Rc
	fillRectPixels(d.Hdc, walk.Rectangle{X: int(rc.Left), Y: int(rc.Top), Width: int(rc.Right - rc.Left), Height: int(rc.Bottom - rc.Top)}, ground)
	win.SetBkMode(d.Hdc, win.TRANSPARENT)
	win.SetTextColor(d.Hdc, win.COLORREF(colorref(ink)))
	const flags = win.DT_SINGLELINE | win.DT_VCENTER | win.DT_NOPREFIX | win.DT_END_ELLIPSIS
	text := func(p *uint16, f win.HFONT, r win.RECT, align uint32) {
		old := win.SelectObject(d.Hdc, win.HGDIOBJ(f))
		win.DrawTextEx(d.Hdc, p, -1, &r, flags|align, nil)
		win.SelectObject(d.Hdc, old)
	}
	textWidthMu.Lock()
	label, body := measureFont(uiSemibold(9), dpi), measureFont(uiFont(10), dpi)
	textWidthMu.Unlock()
	// Captions start and end where the cells' own text does.
	rc.Left, rc.Right = rc.Left+px(4), rc.Right-px(5)
	right := item.Fmt&win.HDF_JUSTIFYMASK == win.HDF_RIGHT
	if right {
		pad, _ := measureTextPixels(d.Hdc, farPad, body)
		rc.Right -= int32(pad)
	} else if d.DwItemSpec == 0 && !leadsWithIcon(win.GetParent(hdr)) {
		rc.Left += px(2.5)
	}
	w, _ := measureTextPixels(d.Hdc, syscall.UTF16ToString(buf[:]), label)
	if sorted {
		glyph := "\uE70D" // down
		if item.Fmt&win.HDF_SORTUP != 0 {
			glyph = "\uE70E"
		}
		// The arrow sits on the text's free side, so captions keep their place
		// over the values below.
		at := rc
		if right {
			at.Right = max(rc.Left+px(10), rc.Right-int32(w)-px(5))
			at.Left = at.Right - px(10)
		} else {
			at.Left = min(rc.Right-px(10), rc.Left+int32(w)+px(6))
			at.Right = at.Left + px(10)
		}
		if g, err := syscallUTF16(glyph); err == nil {
			text(g, glyphFont(iconFont(7), dpi), at, win.DT_CENTER)
		}
	}
	align := uint32(win.DT_LEFT)
	if right {
		align = win.DT_RIGHT
	}
	text(&buf[0], label, rc, align)
}

// leadsWithIcon reports whether a list view's rows begin with an icon or a
// check box rather than with text.
func leadsWithIcon(lv win.HWND) bool {
	return win.SendMessage(lv, win.LVM_GETEXTENDEDLISTVIEWSTYLE, 0, 0)&win.LVS_EX_CHECKBOXES != 0 ||
		win.SendMessage(lv, lvmGetImageList, win.LVSIL_SMALL, 0) != 0
}
