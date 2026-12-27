//go:build windows

package ui

import (
	"math"
	"slices"
	"sync"
	"syscall"
	"unsafe"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
)

const (
	lvmGetHeader    = 0x101F // LVM_GETHEADER
	lvmGetImageList = 0x1002 // LVM_GETIMAGELIST
	lvmGetItemCount = 0x1004 // LVM_GETITEMCOUNT
	classBufLen     = 64
)

func colorref(c walk.Color) uintptr {
	return uintptr(uint32(c.R()) | uint32(c.G())<<8 | uint32(c.B())<<16)
}

// listViews returns the native SysListView32 children of a Walk TableView.
// They never change for a table's lifetime, so the answer is cached.
func listViews(tv *walk.TableView) []win.HWND {
	if hs, ok := lvCache[tv]; ok && allWindows(hs) {
		return hs
	}
	hs := childrenOfClass(win.HWND(tv.Handle()), "SysListView32")
	if len(hs) > 0 {
		lvCache[tv] = hs
	}
	return hs
}

var (
	lvCache      = map[*walk.TableView][]win.HWND{}
	procIsWindow = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindow")
)

func allWindows(hs []win.HWND) bool {
	for _, h := range hs {
		if r, _, _ := procIsWindow.Call(uintptr(h)); r == 0 {
			return false
		}
	}
	return len(hs) > 0
}

// Go can create only about 2000 Windows callbacks per process and never frees
// them, so the enumeration callback is made once and reports through these
// package variables (only ever used on the UI thread).
var (
	enumOnce  sync.Once
	enumCB    uintptr
	enumClass string
	enumOut   []win.HWND
)

// childrenOfClass lists the descendants of parent whose window class is class.
func childrenOfClass(parent win.HWND, class string) []win.HWND {
	enumOnce.Do(func() {
		enumCB = syscall.NewCallback(func(child win.HWND, _ uintptr) uintptr {
			var buf [classBufLen]uint16
			n, _ := win.GetClassName(child, &buf[0], classBufLen)
			if n > 0 && syscall.UTF16ToString(buf[:n]) == enumClass {
				enumOut = append(enumOut, child)
			}
			return 1
		})
	})
	enumClass, enumOut = class, nil
	win.EnumChildWindows(parent, enumCB, 0)
	out := enumOut
	enumOut = nil
	return out
}

// styledTables lists every table gotm styled, so a palette change can recolour them.
var styledTables []*walk.TableView

// styleTable gives a Walk TableView gotm's dark look and turns on native
// double buffering, which is what stops rows blinking when values refresh.
func styleTable(tv *walk.TableView) {
	font := tv.Font()
	if font == nil || font.Family() != uiFamily() || font.PointSize() != 10 || font.Style() != 0 {
		tv.SetFont(uiFont(10))
	}
	for _, lv := range listViews(tv) {
		win.SendMessage(lv, win.LVM_SETEXTENDEDLISTVIEWSTYLE, win.LVS_EX_DOUBLEBUFFER, win.LVS_EX_DOUBLEBUFFER)
	}
	// The card around a table is its frame.
	h := win.HWND(tv.Handle())
	win.SetWindowLong(h, win.GWL_STYLE, win.GetWindowLong(h, win.GWL_STYLE)&^win.WS_BORDER)
	win.SetWindowPos(h, 0, 0, 0, 0, 0, win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOZORDER|win.SWP_NOACTIVATE|win.SWP_FRAMECHANGED)
	colorTable(tv)
	styledTables = append(styledTables, tv)
	tv.SetGridlines(false)
	tv.SetAlternatingRowBG(false)
	hookTable(tv)
	adoptBars(tv)
	fillLastColumn(tv)
	tv.SizeChanged().Attach(func() { fillLastColumn(tv) })
}

// nameTable gives the native list views inside tv an accessible name, so a
// screen reader says "Processes table" rather than just "list".
func nameTable(tv *walk.TableView, name string) {
	var svc *win.IAccPropServices
	hr := win.CoCreateInstance(&win.CLSID_AccPropServices, nil, win.CLSCTX_INPROC_SERVER,
		&win.IID_IAccPropServices, (*unsafe.Pointer)(unsafe.Pointer(&svc)))
	if win.FAILED(hr) || svc == nil {
		return
	}
	defer svc.Release()
	for _, lv := range listViews(tv) {
		svc.SetHwndPropStr(lv, win.OBJID_CLIENT, win.CHILDID_SELF, &win.PROPID_ACC_NAME, name)
	}
}

// colorTable applies the palette's table colours (also after a theme change).
func colorTable(tv *walk.TableView) {
	// Walk's container can paint before its native list views finish loading
	// or resizing. Color that surface too, not just the rows inside it.
	setBackground(tv, T.TableBG)
	if card, ok := tv.Parent().(*walk.Composite); ok && card.Name() == surfaceCard {
		frameSurface(card)
	}
	for _, lv := range listViews(tv) {
		tableControlTheme(lv, "DarkMode_Explorer")
		if hdr := win.HWND(win.SendMessage(lv, lvmGetHeader, 0, 0)); hdr != 0 {
			tableControlTheme(hdr, "DarkMode_ItemsView")
			styleHeader(lv, hdr)
		}
		win.SendMessage(lv, win.LVM_SETBKCOLOR, 0, colorref(T.TableBG))
		win.SendMessage(lv, win.LVM_SETTEXTBKCOLOR, 0, colorref(T.TableBG))
		win.SendMessage(lv, win.LVM_SETTEXTCOLOR, 0, colorref(T.Text))
		styleChecks(lv)
		roomyRows(lv)
		if b := barsOf[lv]; b != nil {
			b.refit() // high contrast shows the system's scroll bars, the palettes gotm's
		}
		// Rows repaint only when their content changes, so a new palette must
		// repaint the whole list once.
		win.InvalidateRect(lv, nil, true)
	}
}

const rowHeight = 26 // design units: comfortable, and still dense enough to compare rows

func rowPixels(lv win.HWND) int32 {
	return int32(math.Round(rowHeight * float64(win.GetDpiForWindow(lv)) / 96))
}

// roomyRows gives a table taller rows. A list view takes its row height from
// the tallest of its font and image lists, so tables without check boxes get
// an otherwise empty state image list of the wanted height.
func roomyRows(lv win.HWND) {
	if win.SendMessage(lv, win.LVM_GETEXTENDEDLISTVIEWSTYLE, 0, 0)&win.LVS_EX_CHECKBOXES != 0 {
		return // its check boxes carry the height (styleChecks)
	}
	h := rowPixels(lv)
	if old := win.SendMessage(lv, lvmGetImageList, win.LVSIL_STATE, 0); old != 0 {
		var cx, cy int32
		procImageListGetIconSize.Call(old, uintptr(unsafe.Pointer(&cx)), uintptr(unsafe.Pointer(&cy)))
		if cy == h {
			return
		}
	}
	himl := win.ImageList_Create(1, h, win.ILC_COLOR32, 1, 0)
	if himl == 0 {
		return
	}
	if old := win.SendMessage(lv, win.LVM_SETIMAGELIST, win.LVSIL_STATE, uintptr(himl)); old != 0 {
		win.ImageList_Destroy(win.HIMAGELIST(old))
	}
}

func tableControlTheme(hwnd win.HWND, class string) {
	if highContrast {
		win.SetWindowTheme(hwnd, nil, nil)
		return
	}
	allowDark(hwnd)
	darkControl(hwnd, class)
}

func recolorTables() {
	for _, tv := range styledTables {
		colorTable(tv)
		// colorTable invalidated the whole list: what it shows from now on is
		// the new palette, so the next tick need not repaint every row again.
		if f := paintSyncs[tv]; f != nil {
			f()
		}
	}
}

// paintSyncs holds, per table, the function that records its visible rows as
// painted after the whole list was invalidated (see paintDiff.markPainted).
var paintSyncs = map[*walk.TableView]func(){}

// onFullRepaint registers sync as tv's markPainted; it is dropped with tv.
func onFullRepaint(tv *walk.TableView, sync func()) {
	if _, ok := paintSyncs[tv]; !ok {
		tv.Disposing().Attach(func() { delete(paintSyncs, tv) })
	}
	paintSyncs[tv] = sync
}

// ---- tree indentation ---------------------------------------------------------

// Walk fills each virtual list-view item in LVN_GETDISPINFO but never its
// indent. The hook below sits above Walk's table procedure (the list views
// notify their parent, which is the TableView window) and adds the indent
// after Walk has filled the text and the icon, so in tree view the icon and
// the name move together, the way the native control does it.
var (
	tvHookOnce sync.Once
	tvHookCB   uintptr
	tvPrev     = map[win.HWND]uintptr{}
	tvIndent   = map[win.HWND]func(row int) int{}
	tvImage    = map[win.HWND]func(row int) int32{}
	tvImageLVs = map[win.HWND][]win.HWND{}
)

// indentRows makes the first column of tv indent each row by depth(row) icon widths.
func indentRows(tv *walk.TableView, depth func(row int) int) {
	hookTable(tv)
	tvIndent[tv.Handle()] = depth
}

// iconRows shows the shared process icon list in tv's first column; slot
// gives each row's image-list index. Walk's own image handling is bypassed
// (the model has no Image method) so icon slots can be reused safely.
func iconRows(tv *walk.TableView, post func(func()) bool, resolved func(), slot func(row int) int32) {
	hookTable(tv)
	lvs := listViews(tv)
	procIcons.attach(lvs, post, resolved)
	h := win.HWND(tv.Handle())
	tvImage[h] = slot
	tvImageLVs[h] = lvs
}

func hookTable(tv *walk.TableView) {
	tvHookOnce.Do(func() { tvHookCB = syscall.NewCallback(tvHookProc) })
	h := win.HWND(tv.Handle())
	if _, done := tvPrev[h]; done {
		return
	}
	tvPrev[h] = win.SetWindowLongPtr(h, win.GWLP_WNDPROC, tvHookCB)
}

func tvHookProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer uiaGuard(&ret, 0)
	h := win.HWND(hwnd)
	prev, hooked := tvPrev[h]
	if !hooked {
		// past WM_NCDESTROY the hook is unregistered; call nothing's wndproc
		return win.DefWindowProc(h, uint32(msg), wp, lp)
	}
	if msg == win.WM_DESTROY {
		for _, lv := range tvImageLVs[h] { // children still exist here
			procIcons.release(lv)
		}
	}
	if msg == win.WM_NOTIFY {
		// Walk handles its list views' notifications here (column click and
		// sort, item activation, selection): repaints they cause must not
		// paint re-entrantly (paintDiff.refresh).
		listNotifyDepth++
		defer func() { listNotifyDepth-- }()
	}
	r := win.CallWindowProc(prev, h, uint32(msg), wp, lp)
	if msg == win.WM_NCDESTROY {
		delete(tvPrev, h)
		delete(tvIndent, h)
		delete(emptyOf, h)
		delete(meterOf, h)
		delete(tvImage, h)
		delete(tvImageLVs, h)
		return r
	}
	if msg == win.WM_NOTIFY && lp != 0 {
		nmh := (*win.NMHDR)(ptrFrom(lp))
		if nmh.Code == win.NM_CUSTOMDRAW && headerOf[nmh.HwndFrom] != 0 {
			draw := (*win.NMLVCUSTOMDRAW)(ptrFrom(lp))
			selected := draw.Nmcd.DwDrawStage&win.CDDS_ITEM != 0 && rowSelected(nmh.HwndFrom, draw.Nmcd.DwItemSpec)
			switch draw.Nmcd.DwDrawStage {
			case win.CDDS_PREPAINT:
				r |= win.CDRF_NOTIFYPOSTPAINT
			case win.CDDS_POSTPAINT:
				coverColumnLines(nmh.HwndFrom, draw.Nmcd.Hdc)
				paintEmpty(h, nmh.HwndFrom, draw.Nmcd.Hdc)
			case win.CDDS_ITEMPREPAINT:
				if selected {
					fillSelected(nmh.HwndFrom, draw.Nmcd.Hdc, draw.Nmcd.DwItemSpec)
				}
			case win.CDDS_ITEMPOSTPAINT | win.CDDS_SUBITEM:
				if m, ok := meterOf[h]; ok && draw.ISubItem == m.col {
					paintCellMeter(nmh.HwndFrom, draw.Nmcd.Hdc, draw.Nmcd.DwItemSpec, m, selected)
				}
			}
			if selected {
				// Suppress only the theme's selection overlay for this paint.
				// LVIS_SELECTED remains set for keyboard and screen-reader clients.
				draw.Nmcd.UItemState &^= win.CDIS_SELECTED
				draw.ClrTextBk = win.COLORREF(T.RowSel)
				draw.ClrText = win.COLORREF(T.RowSelText)
			}
		}
		if nmh.Code == win.LVN_GETDISPINFO {
			di := (*win.NMLVDISPINFO)(ptrFrom(lp))
			if di.Item.Mask&win.LVIF_TEXT != 0 && farColumn(nmh.HwndFrom, di.Item.ISubItem) {
				padFar(di.Item.PszText, int(di.Item.CchTextMax))
			}
			if di.Item.ISubItem == 0 {
				if f := tvIndent[h]; f != nil {
					di.Item.IIndent = int32(f(int(di.Item.IItem)))
					di.Item.Mask |= win.LVIF_INDENT
				}
				if f := tvImage[h]; f != nil && di.Item.Mask&win.LVIF_IMAGE != 0 {
					di.Item.IImage = f(int(di.Item.IItem))
				}
			}
		}
	}
	return r
}

// cellMeter draws a small bar in front of the right-aligned numbers of one
// column.
type cellMeter struct {
	col  int32
	part func(row int) float64 // 0..1
}

var meterOf = map[win.HWND]cellMeter{} // table -> its column with bars

func paintCellMeter(lv win.HWND, hdc win.HDC, item uintptr, m cellMeter, selected bool) {
	rc := win.RECT{Top: m.col} // left = LVIR_BOUNDS
	if sendPtr(lv, win.LVM_GETSUBITEMRECT, item, uintptr(unsafe.Pointer(&rc))) == 0 {
		return
	}
	px := func(v int) int { return v * int(win.GetDpiForWindow(lv)) / 96 }
	h := max(3, px(6))
	r := walk.Rectangle{X: int(rc.Left) + px(16), Y: (int(rc.Top+rc.Bottom) - h) / 2, Width: int(rc.Right-rc.Left) - px(16+68), Height: h}
	if r.Width < px(24) {
		return
	}
	ink, ground := T.Accent, T.TableBG
	if selected {
		ink, ground = T.RowSelText, T.RowSel
	}
	paintShape(hdc, r, allCorners(h/2), 0, blend(ink, ground, 0.24))
	if part := max(0, min(1, m.part(int(item)))); part > 0 {
		r.Width = max(h, int(float64(r.Width)*part+0.5))
		paintShape(hdc, r, allCorners(h/2), 0, ink)
	}
}

// rowSelected asks the list view: the selected flag that custom draw passes
// along is also set for rows that are not selected.
func rowSelected(lv win.HWND, item uintptr) bool {
	return win.SendMessage(lv, win.LVM_GETITEMSTATE, item, win.LVIS_SELECTED)&win.LVIS_SELECTED != 0
}

// fillSelected lays the selection under the whole row. The list view itself
// colours only the text cells and leaves the icon or check box on the card.
func fillSelected(lv win.HWND, hdc win.HDC, item uintptr) {
	var row win.RECT // left = LVIR_BOUNDS, the whole row
	if sendPtr(lv, win.LVM_GETITEMRECT, item, uintptr(unsafe.Pointer(&row))) != 0 {
		fillRectPixels(hdc, walk.Rectangle{X: int(row.Left), Y: int(row.Top), Width: int(row.Right - row.Left), Height: int(row.Bottom - row.Top)}, T.RowSel)
	}
}

// A right-aligned column would end a hair before the left-aligned text of the
// next one ("PID Process"). A list view has no cell padding to set, so numbers
// carry it as trailing spaces, and the header leaves the same room.
const farPad = "  "

// farColumn reports whether a column's text is right-aligned.
func farColumn(lv win.HWND, col int32) bool {
	c := win.LVCOLUMN{Mask: win.LVCF_FMT}
	return sendPtr(lv, win.LVM_GETCOLUMN, uintptr(col), uintptr(unsafe.Pointer(&c))) != 0 &&
		c.Fmt&win.LVCFMT_JUSTIFYMASK == win.LVCFMT_RIGHT
}

// padFar appends farPad to a cell's text if the buffer has room for it.
func padFar(text *uint16, size int) {
	if text == nil || size <= 0 {
		return
	}
	buf := unsafe.Slice(text, size)
	for i, c := range buf {
		if c != 0 {
			continue
		}
		if i > 0 && i+len(farPad) < size {
			for j := range len(farPad) {
				buf[i+j] = ' '
			}
			buf[i+len(farPad)] = 0
		}
		return
	}
}

// coverColumnLines paints over the vertical rules the system theme draws
// between columns: Material separates columns with space alone.
func coverColumnLines(lv win.HWND, hdc win.HDC) {
	if highContrast {
		return
	}
	hdr := headerOf[lv]
	var rc, head win.RECT
	win.GetClientRect(lv, &rc)
	win.GetClientRect(hdr, &head)
	const hdmGetItemRect = win.HDM_FIRST + 7
	// The header window slides left as the table scrolls sideways.
	var own, slid win.RECT
	win.GetWindowRect(lv, &own)
	win.GetWindowRect(hdr, &slid)
	scroll := int(own.Left - slid.Left)
	var xs []int
	n := win.SendMessage(hdr, win.HDM_GETITEMCOUNT, 0, 0)
	for i := uintptr(0); i < n && n < 1000; i++ {
		var r win.RECT
		sendPtr(hdr, hdmGetItemRect, i, uintptr(unsafe.Pointer(&r)))
		if x := int(r.Right) - scroll - 2; x > -2 && x <= int(rc.Right) { // the rule is 2 pixels inside the column
			xs = append(xs, x)
			fillRectPixels(hdc, walk.Rectangle{X: x, Y: int(head.Bottom), Width: 2, Height: int(rc.Bottom - head.Bottom)}, T.TableBG)
		}
	}
	// A selected row's fill is unbroken.
	last := win.SendMessage(lv, win.LVM_GETTOPINDEX, 0, 0) + win.SendMessage(lv, win.LVM_GETCOUNTPERPAGE, 0, 0) + 1
	from := int32(win.SendMessage(lv, win.LVM_GETTOPINDEX, 0, 0)) - 1
	for {
		from = int32(win.SendMessage(lv, win.LVM_GETNEXTITEM, uintptr(from), win.LVNI_SELECTED))
		if from < 0 || uintptr(from) > last {
			return
		}
		var row win.RECT // left = LVIR_BOUNDS, the whole row
		if sendPtr(lv, win.LVM_GETITEMRECT, uintptr(from), uintptr(unsafe.Pointer(&row))) == 0 || row.Top < head.Bottom {
			continue
		}
		for _, x := range xs {
			fillRectPixels(hdc, walk.Rectangle{X: x, Y: int(row.Top), Width: 2, Height: int(row.Bottom - row.Top)}, T.RowSel)
		}
	}
}

// flexInfo remembers, per list view, which columns absorb spare width and how
// wide they were designed to be.
type flexInfo struct {
	cols []int // equally wide columns share the change
	base int32
}

var flexOf = map[win.HWND]*flexInfo{}

// fillLastColumn hands the table's spare width to its widest text column (the
// one whose content benefits most, or several of the same width), so a wide window shows no empty band on
// the right and right-aligned numbers stay next to their neighbours.
func fillLastColumn(tv *walk.TableView) {
	for _, lv := range listViews(tv) {
		if !win.IsWindowVisible(lv) {
			continue
		}
		hdr := win.HWND(win.SendMessage(lv, lvmGetHeader, 0, 0))
		n := int(win.SendMessage(hdr, win.HDM_GETITEMCOUNT, 0, 0))
		if n <= 0 {
			continue
		}
		widths := make([]int32, n)
		for i := range widths {
			widths[i] = int32(win.SendMessage(lv, win.LVM_GETCOLUMNWIDTH, uintptr(i), 0))
		}
		fi := flexOf[lv]
		if fi == nil || fi.cols[len(fi.cols)-1] >= n {
			fi = &flexInfo{base: slices.Max(widths)}
			for i, w := range widths {
				if w == fi.base {
					fi.cols = append(fi.cols, i)
				}
			}
			flexOf[lv] = fi
		}
		var rc win.RECT
		win.GetClientRect(tv.Handle(), &rc)
		if highContrast || barsOf[lv] == nil {
			// Keep room for the system's scroll bar even before the rows that
			// need it arrive: its appearance does not resize the table.
			rc.Right -= win.GetSystemMetricsForDpi(win.SM_CXVSCROLL, win.GetDpiForWindow(lv))
		}
		var others int32
		for i, w := range widths {
			if !slices.Contains(fi.cols, i) {
				others += w
			}
		}
		want := (rc.Right - rc.Left - others - 4) / int32(len(fi.cols))
		// Giving up to a third of the column avoids a sideways scroll bar for
		// the sake of a few pixels; below that the table scrolls instead.
		if want < fi.base*2/3 {
			want = fi.base
		}
		for _, i := range fi.cols {
			if want != widths[i] {
				win.SendMessage(lv, win.LVM_SETCOLUMNWIDTH, uintptr(i), uintptr(want))
			}
		}
	}
}

// redrawVisible repaints just the rows currently on screen, without erasing
// the control: the cheap path for "values changed, order did not".
func redrawVisible(tv *walk.TableView) {
	for _, lv := range listViews(tv) {
		first := win.SendMessage(lv, win.LVM_GETTOPINDEX, 0, 0)
		per := win.SendMessage(lv, win.LVM_GETCOUNTPERPAGE, 0, 0)
		win.SendMessage(lv, win.LVM_REDRAWITEMS, first, first+per+1)
	}
}

// rowStyle returns the colours for a row in a gotm table.
func rowStyle(row, selected int) (bg, fg walk.Color) {
	switch {
	case row == selected:
		return T.RowSel, T.RowSelText
	case row%2 == 1:
		return T.RowAlt, T.Text
	}
	return T.TableBG, T.Text
}

// Walk's SetCurrentIndex synchronizes its current row, native selection and
// notifications, but unconditionally ensures the row is visible. Suppress
// only that message while restoring selection, including notifications that
// synchronize the frozen and normal halves. All calls run on the UI thread.
var (
	quietSelectOnce sync.Once
	quietSelectCB   uintptr
	quietSelectPrev = map[win.HWND]uintptr{}
)

func quietSelectProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer uiaGuard(&ret, 0)
	if msg == win.LVM_ENSUREVISIBLE {
		return win.TRUE
	}
	return win.CallWindowProc(quietSelectPrev[win.HWND(hwnd)], win.HWND(hwnd), uint32(msg), wp, lp)
}

// selectQuietly uses the toolkit API so both Walk and the native controls
// agree on selection, without moving the reader's viewport.
func selectQuietly(tv *walk.TableView, i int) {
	quietSelectOnce.Do(func() { quietSelectCB = syscall.NewCallback(quietSelectProc) })
	var hooked []win.HWND
	for _, lv := range listViews(tv) {
		if _, alreadyHooked := quietSelectPrev[lv]; alreadyHooked {
			continue
		}
		if prev := win.SetWindowLongPtr(lv, win.GWLP_WNDPROC, quietSelectCB); prev != 0 {
			quietSelectPrev[lv] = prev
			hooked = append(hooked, lv)
		}
	}
	defer func() {
		for _, lv := range hooked {
			win.SetWindowLongPtr(lv, win.GWLP_WNDPROC, quietSelectPrev[lv])
			delete(quietSelectPrev, lv)
		}
	}()
	_ = tv.SetCurrentIndex(i)
}
