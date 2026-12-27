//go:build windows

package ui

import (
	"math"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unsafe"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"
	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
)

// gotm's dialogs are ordinary Windows dialogs made of native controls, so the
// default button, Escape, Tab, access keys and screen readers work as
// everywhere else. Only their looks are gotm's: styleDialog recolours the
// controls and draws the buttons and check boxes through custom draw.

// dialogIcon is the app's icon. It is set once the app's own window exists;
// the recovery window runs without it and keeps the plain system dialogs.
var dialogIcon walk.Image

const surfaceField = "field" // a dialog's text box or list

// Kinds of dialog button.
const (
	buttonPlain = iota + 1
	buttonPrimary
	buttonDanger
)

var buttonNames = [...]string{buttonPlain: "plain", buttonPrimary: "primary", buttonDanger: "danger"}

// dialogButton declares a push button wide enough for its label.
func dialogButton(assign **walk.PushButton, text string, kind int, do func()) decl.PushButton {
	w := max(88, labelWidth(strings.ReplaceAll(text, "&", ""), uiSemibold(10), screenDPI())+40)
	b := decl.PushButton{Text: text, OnClicked: do, MinSize: decl.Size{Width: w, Height: 34}, MaxSize: decl.Size{Width: w, Height: 34}}
	if assign == nil {
		assign = new(*walk.PushButton)
	}
	b.AssignTo = assign
	b.Name = buttonNames[kind]
	return b
}

// fieldBox is the rounded container of a dialog's text box.
func fieldBox(height int, child decl.Widget) decl.Composite {
	return decl.Composite{
		Name:       surfaceField,
		Background: decl.SolidColorBrush{Color: T.High},
		MinSize:    decl.Size{Height: height}, MaxSize: decl.Size{Height: height},
		Layout:   decl.VBox{Margins: decl.Margins{Left: 12, Top: 8, Right: 12, Bottom: 8}, SpacingZero: true},
		Children: []decl.Widget{child},
	}
}

// scrollBox is the same for a list or a text of several lines, with a painted
// scroll bar in its margin; height 0 takes the room there is.
func scrollBox(height int, child decl.Widget) decl.Composite {
	bars := newBars()
	fieldBars = append(fieldBars, bars)
	bars.side.v.paintFn = func(cv *walk.Canvas, w, h int) {
		fillRect(cv, rect{0, 0, w + 1, h + 1}, T.High)
		bars.side.paint(cv)
	}
	c := fieldBox(height, decl.Composite{ // clips the control's own scroll bar
		Background:    decl.SolidColorBrush{Color: T.High},
		Layout:        decl.VBox{MarginsZero: true, SpacingZero: true},
		StretchFactor: bodyStretch,
		Children:      []decl.Widget{child},
	})
	c.Layout = decl.HBox{Margins: decl.Margins{Left: 12, Top: 8, Right: 3, Bottom: 8}, SpacingZero: true}
	c.Children = append(c.Children, bars.side.v.declare(scrollGutter, 0, scrollGutter, 0, 0))
	if height == 0 {
		c.StretchFactor = bodyStretch
	}
	return c
}

// fieldBars are the bars of scroll boxes whose dialog is still being made.
var fieldBars []*tableBars

// dialogText is a wrapped paragraph of the given width.
func dialogText(text string, width int, ink walk.Color) decl.Widget {
	f, dpi := uiFont(10), screenDPI()
	textWidthMu.Lock()
	hf := measureFont(f, dpi)
	textWidthMu.Unlock()
	const flags = win.DT_WORDBREAK | win.DT_EDITCONTROL | win.DT_NOPREFIX
	h := 0
	if hdc := win.GetDC(0); hdc != 0 {
		h = int(math.Ceil(float64(wrappedHeight(hdc, text, hf, width*dpi/96))*96/float64(dpi))) + 2
		win.ReleaseDC(0, hdc)
	}
	v := newCanvasView(nil)
	v.bgSide = true
	v.acc, v.accName, v.accCtl = true, text, ctlText
	v.paintFn = func(cv *walk.Canvas, w, h int) {
		textWidthMu.Lock()
		hf := measureFont(f, cv.DPI())
		textWidthMu.Unlock()
		drawTextPixels(cv.HDC(), text, hf, ink, rect{0, 0, w, h}.wr(), flags)
		v.addText(rect{0, 0, w, h}, text)
	}
	return v.declare(width, h, width, h, 0)
}

// newDialog fills in what every dialog of gotm's shares. A dialog opens at its
// least size, so that is kept within the screen's work area.
func newDialog(d decl.Dialog) decl.Dialog {
	if w, h := workArea(); w > 0 {
		d.MinSize.Width, d.MinSize.Height = min(d.MinSize.Width, w-40), min(d.MinSize.Height, h-40)
	}
	fieldBars = nil
	d.Background = decl.SolidColorBrush{Color: T.Side}
	d.Font = decl.Font{Family: uiFamily(), PointSize: 10}
	d.Layout = decl.VBox{Margins: decl.Margins{Left: 24, Top: 20, Right: 24, Bottom: 20}, Spacing: 14}
	return d
}

func dialogButtons(children ...decl.Widget) decl.Composite {
	return decl.Composite{
		Background: decl.SolidColorBrush{Color: T.Side},
		Layout:     decl.HBox{MarginsZero: true, Spacing: 8}, Children: children,
	}
}

// styleDialog gives a created dialog gotm's title bar, icon and controls.
func styleDialog(dlg *walk.Dialog) {
	if dialogIcon != nil {
		_ = dlg.SetIcon(dialogIcon)
	}
	h := win.HWND(dlg.Handle())
	titleBar(h)
	allowDark(h)
	dialogKinds(dlg)
	for _, b := range childrenOfClass(h, "Button") {
		hookDialog(b)
		hookDialog(win.GetParent(b))
	}
	for _, class := range []string{"Edit", "ListBox"} {
		for _, c := range childrenOfClass(h, class) {
			if !highContrast {
				allowDark(c)
				darkControl(c, "DarkMode_Explorer")
			}
			hookDialog(win.GetParent(c))
			for _, b := range fieldBars {
				if b.side.v.cw != nil && win.GetParent(win.GetParent(c)) == win.HWND(b.side.v.cw.Parent().Handle()) {
					hookDialog(c)
					b.lv = c
					b.connect()
				}
			}
		}
	}
	fieldBars = nil
	for _, c := range childrenOfClass(h, "ListBox") {
		const lbSetItemHeight = 0x01A0
		win.SendMessage(c, lbSetItemHeight, 0, uintptr(rowPixels(c)))
		win.SetWindowLong(c, win.GWL_STYLE, win.GetWindowLong(c, win.GWL_STYLE)&^win.WS_HSCROLL)
		flatFrame(c)
	}
}

// flatFrame removes a native control's border: its field box is its frame.
func flatFrame(h win.HWND) {
	win.SetWindowLong(h, win.GWL_EXSTYLE, win.GetWindowLong(h, win.GWL_EXSTYLE)&^win.WS_EX_CLIENTEDGE)
	win.SetWindowLong(h, win.GWL_STYLE, win.GetWindowLong(h, win.GWL_STYLE)&^win.WS_BORDER)
	win.SetWindowPos(h, 0, 0, 0, 0, 0, win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOZORDER|win.SWP_NOACTIVATE|win.SWP_FRAMECHANGED)
}

var (
	dialogHook  uintptr
	dialogPrev  = map[win.HWND]uintptr{}
	buttonKinds = map[win.HWND]int{}
)

// dialogKinds walks the dialog: it remembers the emphasised buttons and
// frames the field boxes.
func dialogKinds(c walk.Container) {
	for i := range c.Children().Len() {
		w := c.Children().At(i)
		switch w := w.(type) {
		case *walk.PushButton:
			h := win.HWND(w.Handle())
			if kind := slices.Index(buttonNames[:], w.Name()); kind > 0 {
				buttonKinds[h] = kind
			}
			w.Disposing().Attach(func() { delete(buttonKinds, h) })
		case *walk.Composite:
			if w.Name() == surfaceField {
				h := win.HWND(w.Handle())
				win.SetWindowLong(h, win.GWL_STYLE, win.GetWindowLong(h, win.GWL_STYLE)|win.WS_CLIPCHILDREN)
				frameSurface(w)
			}
			dialogKinds(w)
		case *walk.TextEdit:
			flatFrame(win.HWND(w.Handle()))
		}
	}
}

// hookDialog puts dialogProc in front of a control or a container of controls.
func hookDialog(h win.HWND) {
	if _, done := dialogPrev[h]; done || h == 0 {
		return
	}
	if dialogHook == 0 {
		dialogHook = syscall.NewCallback(dialogProc)
	}
	dialogPrev[h] = win.SetWindowLongPtr(h, win.GWLP_WNDPROC, dialogHook)
}

func windowClass(h win.HWND) string {
	var class [32]uint16
	n, _ := win.GetClassName(h, &class[0], len(class))
	return syscall.UTF16ToString(class[:max(n, 0)])
}

func dialogProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer uiaGuard(&ret, 0)
	h := win.HWND(hwnd)
	prev, ok := dialogPrev[h]
	if !ok {
		return win.DefWindowProc(h, uint32(msg), wp, lp)
	}
	if msg == win.WM_NCDESTROY {
		r := win.CallWindowProc(prev, h, uint32(msg), wp, lp)
		delete(dialogPrev, h)
		delete(barsOf, h)
		return r
	}
	if bars := barsOf[h]; bars != nil {
		return bars.follow(prev, h, uint32(msg), wp, lp)
	}
	if msg == win.WM_WINDOWPOSCHANGING && lp != 0 && buttonKinds[h] != 0 {
		// Walk still adds the theme's margins; the row is as high as a button
		// and would cut off its edges.
		if p := (*win.WINDOWPOS)(ptrFrom(lp)); p.Flags&win.SWP_NOSIZE == 0 {
			if high := int32(commandH * int(win.GetDpiForWindow(h)) / 96); p.Cy > high {
				p.Y, p.Cy = p.Y+(p.Cy-high)/2, high
			}
		}
	}
	if highContrast {
		return win.CallWindowProc(prev, h, uint32(msg), wp, lp)
	}
	const wmCtlColorListBox = 0x0134
	switch msg {
	case win.WM_NOTIFY:
		// Push buttons ask how to be drawn; check boxes do not (see WM_PAINT).
		if nmh := (*win.NMHDR)(ptrFrom(lp)); lp != 0 && nmh.Code == win.NM_CUSTOMDRAW && windowClass(nmh.HwndFrom) == "Button" {
			return drawPushButton((*win.NMCUSTOMDRAW)(ptrFrom(lp)))
		}
	case wmCtlColorListBox:
		hdc := win.HDC(wp)
		win.SetTextColor(hdc, win.COLORREF(colorref(T.Text)))
		win.SetBkColor(hdc, win.COLORREF(colorref(T.High)))
		return uintptr(dcBrush(hdc, T.High))
	case win.BCM_GETIDEALSIZE:
		// Windows adds room for its own frame, which would not fit the row.
		if lp != 0 {
			size, dpi := (*win.SIZE)(ptrFrom(lp)), int(win.GetDpiForWindow(h))
			f, h96, extra := uiSemibold(10), commandH, 40
			if isCheckBox(h) {
				f, h96, extra = uiFont(10), 28, 34
			}
			label := strings.ReplaceAll(windowText(h), "&", "")
			size.CX, size.CY = int32((labelWidth(label, f, dpi)+extra)*dpi/96), int32(h96*dpi/96)
			return 1
		}
	case win.WM_PAINT:
		if isCheckBox(h) {
			var ps win.PAINTSTRUCT
			if hdc := win.BeginPaint(h, &ps); hdc != 0 {
				drawCheckBox(h, hdc)
			}
			win.EndPaint(h, &ps)
			return 0
		}
	case win.WM_ERASEBKGND:
		if isCheckBox(h) {
			return 1
		}
	case win.BM_SETCHECK, bmSetState, win.WM_SETFOCUS, win.WM_KILLFOCUS, win.WM_ENABLE, win.WM_UPDATEUISTATE, win.WM_MOUSEMOVE, win.WM_MOUSELEAVE, win.WM_LBUTTONUP:
		// the control may have painted itself straight away
		if isCheckBox(h) {
			before := win.SendMessage(h, win.BM_GETSTATE, 0, 0)
			r := win.CallWindowProc(prev, h, uint32(msg), wp, lp)
			if msg != win.WM_MOUSEMOVE || before != win.SendMessage(h, win.BM_GETSTATE, 0, 0) {
				win.InvalidateRect(h, nil, false)
			}
			return r
		}
	}
	return win.CallWindowProc(prev, h, uint32(msg), wp, lp)
}

const bmSetState = 0x00F3 // BM_SETSTATE

func windowText(h win.HWND) string {
	var buf [256]uint16
	n := sendPtr(h, win.WM_GETTEXT, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	return windows.UTF16ToString(buf[:n])
}

func isCheckBox(h win.HWND) bool {
	const typeMask, checkBox, autoCheckBox = 0xF, 2, 3
	t := win.GetWindowLong(h, win.GWL_STYLE) & typeMask
	return (t == checkBox || t == autoCheckBox) && windowClass(h) == "Button"
}

// controlLook is what a push button and a check box have in common.
type controlLook struct {
	px             func(int) int
	hot, down, off bool
	ring           bool   // show the keyboard focus
	flags          uint32 // for the label
}

func lookOf(h win.HWND, hot, down bool) controlLook {
	const wmQueryUIState, hideFocus, hidePrefix = 0x0129, 1, 2
	dpi, cues := float64(win.GetDpiForWindow(h)), win.SendMessage(h, wmQueryUIState, 0, 0)
	l := controlLook{
		px:  func(v int) int { return int(math.Round(float64(v) * dpi / 96)) },
		hot: hot, down: down, off: !win.IsWindowEnabled(h),
		ring:  win.GetFocus() == h && cues&hideFocus == 0,
		flags: win.DT_SINGLELINE | win.DT_VCENTER,
	}
	if cues&hidePrefix != 0 {
		l.flags |= win.DT_HIDEPREFIX
	}
	return l
}

func (l controlLook) fill(c, ink walk.Color) walk.Color {
	switch {
	case l.off:
	case l.down:
		return over(c, ink, statePress+stateHover)
	case l.hot:
		return over(c, ink, stateHover)
	}
	return c
}

// drawCheckBox paints a native check box the way gotm's own controls look.
func drawCheckBox(h win.HWND, target win.HDC) {
	const pushed, hot = 0x4, 0x200 // BST_PUSHED, BST_HOT
	state := win.SendMessage(h, win.BM_GETSTATE, 0, 0)
	l := lookOf(h, state&hot != 0, state&pushed != 0)
	px, dpi := l.px, int(win.GetDpiForWindow(h))
	var rc win.RECT
	win.GetClientRect(h, &rc)
	r := walk.Rectangle{Width: int(rc.Right), Height: int(rc.Bottom)}
	hdc, done := offScreen(target, r)
	defer done()
	fillRectPixels(hdc, r, T.Side)
	side := px(18)
	box := walk.Rectangle{Y: (r.Height - side) / 2, Width: side, Height: side}
	ink := T.Text
	if l.off {
		ink = blend(T.Text, T.Side, 0.38)
	}
	if state&win.BST_CHECKED != 0 {
		fill, mark := l.fill(T.Accent, T.OnAccent), T.OnAccent
		if l.off {
			fill, mark = ink, T.Side
		}
		paintShape(hdc, box, allCorners(px(4)), 0, fill)
		paintTick(hdc, box, side, mark)
	} else {
		edge := T.Muted
		if l.off {
			edge = ink
		}
		paintShape(hdc, box, allCorners(px(4)), 0, l.fill(T.Side, T.Text))
		paintShape(hdc, box, allCorners(px(4)), max(1, px(2)), edge)
	}
	textWidthMu.Lock()
	font := measureFont(uiFont(10), dpi)
	textWidthMu.Unlock()
	at := walk.Rectangle{X: side + px(8), Width: r.Width - side - px(8), Height: r.Height}
	dialogLabel(hdc, windowText(h), font, ink, at, l.flags)
	if l.ring {
		// around the label, where Windows shows it too
		w := (labelWidth(strings.ReplaceAll(windowText(h), "&", ""), uiFont(10), dpi) + 10) * dpi / 96
		paintShape(hdc, walk.Rectangle{X: at.X - px(5), Y: px(1), Width: min(w, r.Width-at.X+px(5)), Height: r.Height - 2*px(1)}, allCorners(px(6)), px(2), T.Focus)
	}
}

// drawPushButton paints a native push button the way gotm's own look.
func drawPushButton(d *win.NMCUSTOMDRAW) uintptr {
	if d.DwDrawStage != win.CDDS_PREPAINT {
		return win.CDRF_DODEFAULT
	}
	h, hdc := d.Hdr.HwndFrom, d.Hdc
	l := lookOf(h, d.UItemState&win.CDIS_HOT != 0, d.UItemState&win.CDIS_SELECTED != 0)
	px := l.px
	r := walk.Rectangle{X: int(d.Rc.Left), Y: int(d.Rc.Top), Width: int(d.Rc.Right - d.Rc.Left), Height: int(d.Rc.Bottom - d.Rc.Top)}
	fillRectPixels(hdc, r, T.Side)
	textWidthMu.Lock()
	font := measureFont(uiSemibold(10), int(win.GetDpiForWindow(h)))
	textWidthMu.Unlock()
	fill, ink := T.High, T.Text
	switch {
	case l.off:
		fill, ink = blend(T.Text, T.Side, 0.06), blend(T.Text, T.Side, 0.38)
	case buttonKinds[h] == buttonPrimary:
		fill, ink = T.Accent, T.OnAccent
	case buttonKinds[h] == buttonDanger:
		fill, ink = T.BadTint, T.OnBadTint
	}
	pill := allCorners(min(r.Width, r.Height) / 2)
	paintShape(hdc, r, pill, 0, l.fill(fill, ink))
	dialogLabel(hdc, windowText(h), font, ink, r, l.flags|win.DT_CENTER)
	if l.ring {
		in := px(2)
		inner := walk.Rectangle{X: r.X + in, Y: r.Y + in, Width: r.Width - 2*in, Height: r.Height - 2*in}
		paintShape(hdc, inner, allCorners(min(inner.Width, inner.Height)/2), px(2), ink)
	}
	return win.CDRF_SKIPDEFAULT
}

// offScreen gives a bitmap to draw r on; done copies it to the target.
func offScreen(target win.HDC, r walk.Rectangle) (hdc win.HDC, done func()) {
	hdc = win.CreateCompatibleDC(target)
	bm := win.CreateCompatibleBitmap(target, int32(r.Width), int32(r.Height))
	if hdc == 0 || bm == 0 {
		win.DeleteDC(hdc)
		win.DeleteObject(win.HGDIOBJ(bm))
		return target, func() {}
	}
	old := win.SelectObject(hdc, win.HGDIOBJ(bm))
	return hdc, func() {
		win.BitBlt(target, 0, 0, int32(r.Width), int32(r.Height), hdc, 0, 0, win.SRCCOPY)
		win.SelectObject(hdc, old)
		win.DeleteObject(win.HGDIOBJ(bm))
		win.DeleteDC(hdc)
	}
}

// dialogLabel draws a control's label with its access key underlined when
// Windows shows those.
func dialogLabel(hdc win.HDC, s string, f win.HFONT, ink walk.Color, r walk.Rectangle, flags uint32) {
	p, err := syscallUTF16(s)
	if err != nil {
		return
	}
	defer win.SelectObject(hdc, win.SelectObject(hdc, win.HGDIOBJ(f)))
	win.SetBkMode(hdc, win.TRANSPARENT)
	win.SetTextColor(hdc, win.COLORREF(colorref(ink)))
	rc := win.RECT{Left: int32(r.X), Top: int32(r.Y), Right: int32(r.X + r.Width), Bottom: int32(r.Y + r.Height)}
	win.DrawTextEx(hdc, p, -1, &rc, flags|win.DT_END_ELLIPSIS, nil)
}

// ---- messages -------------------------------------------------------------------

var procMessageBeep = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBeep")

// message shows a message box in gotm's own style and answers with the walk
// dialog command chosen. It understands the icon, Yes/No and default-button
// styles gotm uses. Without the app's window, or if the dialog cannot be
// made, it is the system's message box.
func message(owner walk.Form, title, text string, style walk.MsgBoxStyle) int {
	if dialogIcon == nil || highContrast || owner == nil {
		return recoveryBox(owner, title, text, style)
	}
	glyph, ink := "\uE946", T.AccentInk
	switch {
	case style&0xF0 == walk.MsgBoxIconWarning:
		glyph, ink = "\uE7BA", T.Warn
	case style&0xF0 == walk.MsgBoxIconQuestion:
		glyph = "\uE9CE"
	}
	mark := newCanvasView(func(cv *walk.Canvas, w, h int) {
		drawText(cv, glyph, iconFont(18), ink, rect{0, 0, w, 30}, taCenter)
	})
	mark.bgSide = true
	var dlg *walk.Dialog
	var yes, no *walk.PushButton
	result := walk.DlgCmdCancel
	end := func(answer int) func() {
		return func() { result = answer; dlg.Accept() }
	}
	d := newDialog(decl.Dialog{AssignTo: &dlg, Title: title, FixedSize: true, DefaultButton: &no, CancelButton: &no})
	buttons := []decl.Widget{decl.HSpacer{}}
	if style&0xF == walk.MsgBoxYesNo {
		buttons = append(buttons, dialogButton(&yes, "&Yes", buttonPrimary, end(walk.DlgCmdYes)), dialogButton(&no, "&No", buttonPlain, end(walk.DlgCmdNo)))
	} else {
		buttons = append(buttons, dialogButton(&no, "OK", buttonPrimary, end(walk.DlgCmdOK)))
	}
	d.Children = []decl.Widget{
		decl.Composite{
			Background: decl.SolidColorBrush{Color: T.Side},
			Layout:     decl.HBox{MarginsZero: true, Spacing: 16, Alignment: decl.AlignHNearVNear},
			Children: []decl.Widget{mark.declare(32, 32, 32, 32, 0), decl.Composite{
				Background: decl.SolidColorBrush{Color: T.Side},
				Layout:     decl.VBox{Margins: decl.Margins{Top: 6}, SpacingZero: true}, // level with the icon
				Children:   []decl.Widget{dialogText(text, 400, T.Text), decl.VSpacer{}},
			}},
		},
		dialogButtons(buttons...),
	}
	if err := d.Create(owner); err != nil {
		return recoveryBox(owner, title, text, style)
	}
	styleDialog(dlg)
	dlg.Starting().Attach(func() { _ = no.SetFocus() })
	procMessageBeep.Call(uintptr(style & 0xF0))
	dlg.Run()
	return result
}

// sentence makes a Go error presentable: capitalised, unless it starts with a
// name such as "notepad.exe", and with a full stop.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	word, _, _ := strings.Cut(s, " ")
	if strings.IndexFunc(word, func(r rune) bool { return !unicode.IsLower(r) }) < 0 {
		r := []rune(s)
		r[0] = unicode.ToUpper(r[0])
		s = string(r)
	}
	if last := s[len(s)-1]; last != '.' && last != '!' && last != '?' && !strings.Contains(s, "\n") {
		s += "."
	}
	return s
}
