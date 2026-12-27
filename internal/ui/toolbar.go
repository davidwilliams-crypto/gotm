//go:build windows

package ui

import (
	"math"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"
	"github.com/tailscale/win"
)

// Every button in a command row takes the same form, the richest one the row
// has room for, so a row never mixes labelled buttons with bare icons.
type buttonForm int

const (
	formFull  buttonForm = iota // icon and label
	formLabel                   // label alone
	formIcon                    // icon alone; a button without one keeps its label
)

const (
	commandGap = 5
	commandH   = 34
	iconButton = 40 // width of a button that shows only its icon
	// searchRoom is the narrowest search bar that shares a row with commands.
	searchRoom = 236
	searchMin  = 166
)

// labelWidth measures text off screen, in design units.
func labelWidth(s string, f *walk.Font, dpi int) int {
	hdc := win.GetDC(0)
	if hdc == 0 {
		return len(s) * 8
	}
	defer win.ReleaseDC(0, hdc)
	textWidthMu.Lock()
	defer textWidthMu.Unlock()
	px, ok := measureTextPixels(hdc, s, measureFont(f, dpi))
	if !ok {
		return len(s) * 8
	}
	return int(math.Ceil(float64(px) * 96 / float64(dpi)))
}

func (b *button) dpi() int {
	if b.v.cw != nil {
		return b.v.cw.DPI()
	}
	return screenDPI()
}

// size is the button's natural width in a form, with room for every label it
// can show, so that it never changes size when its label does.
func (b *button) size(form buttonForm) int {
	if b.width > 0 {
		return b.width
	}
	if b.text == "" || form == formIcon && b.glyph != "" && (!b.glyphRight || b.alone != "") {
		return iconButton
	}
	font, dpi := uiSemibold(10), b.dpi()
	text := labelWidth(b.text, font, dpi)
	for _, s := range b.also {
		text = max(text, labelWidth(s, font, dpi))
	}
	switch {
	case b.glyphRight:
		return text + 16 + 30
	case form == formFull && b.glyph != "":
		return text + 14 + 24 + 16
	}
	return text + 32
}

// rowWidth is the width of a row of buttons in a form.
func rowWidth(buttons []*button, form buttonForm) int {
	w := -commandGap
	for _, b := range buttons {
		if !b.away {
			w += b.size(form) + commandGap
		}
	}
	return max(0, w)
}

// formFor is the richest form in which the buttons fit a width.
func formFor(buttons []*button, width int) buttonForm {
	for form := formFull; form < formIcon; form++ {
		if rowWidth(buttons, form) <= width {
			return form
		}
	}
	return formIcon
}

// setForm gives the buttons one form. When even the icons do not fit, the
// buttons may shrink further.
func setForm(buttons []*button, form buttonForm, width int) {
	tight := rowWidth(buttons, form) > width
	for _, b := range buttons {
		w := b.size(form)
		least := w
		if tight {
			least = min(w, iconButton)
		}
		if b.form != form {
			b.form = form
			b.v.invalidate()
		}
		if cw := b.v.cw; cw != nil && (cw.MinSize().Width != least || cw.MaxSize().Width != w) {
			_ = cw.SetMinMaxSize(walk.Size{Width: least, Height: commandH}, walk.Size{Width: w, Height: commandH})
		}
	}
}

// rowPixelsWide is rowWidth after each part has been rounded to whole pixels.
func rowPixelsWide(buttons []*button, form buttonForm, in *walk.Composite) int {
	px := 0
	for _, b := range buttons {
		if !b.away {
			px += in.IntFrom96DPI(b.size(form)) + in.IntFrom96DPI(commandGap)
		}
	}
	return max(0, px-in.IntFrom96DPI(commandGap))
}

func buttonWidgets(buttons []*button) []decl.Widget {
	out := make([]decl.Widget, len(buttons))
	for i, b := range buttons {
		out[i] = b.widget()
	}
	return out
}

// toolbar is a table page's search bar with the page's commands at the far
// end of the same row, or in a row of their own when they do not fit there.
type toolbar struct {
	row, below, cmds *walk.Composite
	buttons          []*button
	stacked          bool
	search           int // the width the search bar needs for its placeholder
}

func (t *toolbar) build(search decl.Widget, buttons []*button) []decl.Widget {
	t.buttons = buttons
	cmds := commandRow(buttonWidgets(buttons))
	cmds.AssignTo = &t.cmds
	row := commandRow([]decl.Widget{search, decl.HSpacer{}, cmds})
	row.AssignTo = &t.row
	below := commandRow(nil)
	below.AssignTo = &t.below // hidden by the first fit
	below.Layout = decl.HBox{MarginsZero: true, Spacing: commandGap, Alignment: decl.AlignHNearVCenter}
	return []decl.Widget{row, below}
}

// fit places the commands for a page body of the given width.
func (t *toolbar) fit(width int) {
	if t.cmds == nil {
		return
	}
	if width > 0 { // 0: the window has no size yet
		beside := width - max(searchRoom, t.search) - 2*commandGap
		form := formFor(t.buttons, beside)
		stacked := form == formIcon
		if stacked {
			form = formFor(t.buttons, width)
		}
		if stacked != t.stacked {
			to := t.row
			if stacked {
				to = t.below
			}
			if t.cmds.SetParent(to) != nil {
				return
			}
			t.stacked = stacked
		}
		setForm(t.buttons, form, width)
		// Exactly as wide as its buttons: a row spreads spare room between them.
		w := t.cmds.IntTo96DPI(rowPixelsWide(t.buttons, form, t.cmds)) + 1
		if t.cmds.MaxSize().Width != w {
			_ = t.cmds.SetMinMaxSize(walk.Size{Width: min(w, width), Height: commandH}, walk.Size{Width: w, Height: commandH})
		}
	}
	// Not Walk's SetVisible: it does nothing while the page itself is hidden,
	// which is when a page is built.
	if windowShown(t.below) != t.stacked {
		show := int32(win.SW_HIDE)
		if t.stacked {
			show = win.SW_SHOWNA
		}
		win.ShowWindow(t.below.Handle(), show)
		t.below.RequestLayout()
	}
}

func commandRow(children []decl.Widget) decl.Composite {
	return decl.Composite{
		Background: decl.SolidColorBrush{Color: T.Bg},
		Layout:     decl.HBox{MarginsZero: true, Spacing: commandGap},
		MinSize:    decl.Size{Height: commandH},
		MaxSize:    decl.Size{Height: commandH},
		Children:   children,
	}
}
