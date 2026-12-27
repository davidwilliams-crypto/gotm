//go:build windows

package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/tailscale/walk"
)

func contrast(a, b walk.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// Text and small numeric labels need 4.5:1 on every ground they are painted
// on, control outlines and focus rings 3:1. Material derives contrast from
// tones, so it must hold for any seed, in both themes.
func TestMaterialContrast(t *testing.T) {
	for _, seed := range append(seedValues(), 0xffee00, 0x777777) {
		for _, dark := range []bool{true, false} {
			p := materialPalette(seed, dark)
			for _, c := range []struct {
				name   string
				fg, bg walk.Color
				min    float64
			}{
				{"on surface on Bg", p.Text, p.Bg, 4.5},
				{"on surface on Card", p.Text, p.Card, 4.5},
				{"on surface on Sunken", p.Text, p.Sunken, 4.5},
				{"on surface on High", p.Text, p.High, 4.5},
				{"on surface on CardHi", p.Text, p.CardHi, 4.5},
				{"on surface variant on Bg", p.Muted, p.Bg, 4.5},
				{"on surface variant on Card", p.Muted, p.Card, 4.5},
				{"on surface variant on Sunken", p.Muted, p.Sunken, 4.5},
				{"on surface variant on High", p.Muted, p.High, 4.5},
				{"on secondary container on Tint", p.OnTint, p.Tint, 4.5},
				{"on primary on Accent", p.OnAccent, p.Accent, 4.5},
				{"on primary on AccentHover", p.OnAccent, p.AccentHover, 4.5},
				{"on secondary on Second", p.OnSecond, p.Second, 4.5},
				{"on primary container on Hero", p.OnHero, p.Hero, 4.5},
				{"primary as text on Bg", p.AccentInk, p.Bg, 4.5},
				{"primary as text on Card", p.AccentInk, p.Card, 4.5},
				{"primary as text on Tint", p.AccentInk, p.Tint, 4.5},
				{"green on Card", p.Good, p.Card, 4.5},
				{"green on GoodTint", p.Good, p.GoodTint, 4.5},
				{"amber on Card", p.Warn, p.Card, 4.5},
				{"amber on WarnTint", p.Warn, p.WarnTint, 4.5},
				{"error on Bg", p.Bad, p.Bg, 4.5},
				{"error on Card", p.Bad, p.Card, 4.5},
				{"error on BadTint", p.Bad, p.BadTint, 4.5},
				{"on error container on BadTint", p.OnBadTint, p.BadTint, 4.5},
				{"inverse on surface on Inverse", p.OnInverse, p.Inverse, 4.5},
				{"selected row text on RowSel", p.RowSelText, p.RowSel, 4.5},
				{"outline on Bg", p.Stroke, p.Bg, 3},
				{"outline on Card", p.Stroke, p.Card, 3},
				{"focus on Bg", p.Focus, p.Bg, 3},
				{"focus on Card", p.Focus, p.Card, 3},
				{"CPU on Bg", p.CPU, p.Bg, 4.5},
				{"CPU on Card", p.CPU, p.Card, 4.5},
				{"Mem on Bg", p.Mem, p.Bg, 4.5},
				{"Mem on Card", p.Mem, p.Card, 4.5},
				{"GPU on Bg", p.GPU, p.Bg, 4.5},
				{"GPU on Card", p.GPU, p.Card, 4.5},
				{"Disk on Bg", p.Disk, p.Bg, 4.5},
				{"Disk on Card", p.Disk, p.Card, 4.5},
				{"Net on Bg", p.Net, p.Bg, 4.5},
				{"Net on Card", p.Net, p.Card, 4.5},
				{"Power on Bg", p.Power, p.Bg, 4.5},
				{"Power on Card", p.Power, p.Card, 4.5},
				{"Thermal on Bg", p.Thermal, p.Bg, 4.5},
				{"Thermal on Card", p.Thermal, p.Card, 4.5},
				{"Clock on Bg", p.Clock, p.Bg, 4.5},
				{"Clock on Card", p.Clock, p.Card, 4.5},
			} {
				if got := contrast(c.fg, c.bg); got < c.min {
					t.Errorf("seed %06x dark=%v: %s: contrast %.2f, want at least %.1f", seed, dark, c.name, got, c.min)
				}
			}
		}
	}
}

func TestCapRadius(t *testing.T) {
	if got := capRadius(rect{0, 0, 100, 24}, rFull); got != 12 {
		t.Errorf("pill radius = %d, want 12", got)
	}
	if got := capRadius(rect{0, 0, 100, 80}, rLg); got != rLg {
		t.Errorf("card radius = %d, want %d", got, rLg)
	}
	if got := capRadius(rect{0, 0, 3, 3}, rSm); got != 1 {
		t.Errorf("tiny radius = %d, want 1", got)
	}
}

// shapeCanvas is an off-screen canvas at a display scale, on a plain ground.
func shapeCanvas(t *testing.T, w, h, dpi int, ground walk.Color, paint func(cv *walk.Canvas)) *walk.Bitmap {
	t.Helper()
	old := gs
	gs = float64(dpi) / 96
	t.Cleanup(func() { gs = old })
	bmp, err := walk.NewBitmapForDPI(walk.Size{Width: sc(w), Height: sc(h)}, dpi)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bmp.Dispose)
	cv, err := walk.NewCanvasFromImage(bmp)
	if err != nil {
		t.Fatal(err)
	}
	defer cv.Dispose()
	fillRect(cv, rect{0, 0, w, h}, ground)
	paint(cv)
	return bmp
}

// A rounded shape must cover its middle and straight edges exactly, leave its
// corner pixel alone, step through partial coverage along the curve, and stay
// inside its rectangle.
func TestShapesAreAntiAliased(t *testing.T) {
	black, white := walk.RGB(0, 0, 0), walk.RGB(255, 255, 255)
	for _, dpi := range []int{96, 144, 192} {
		for _, k := range []corners{allCorners(16), allCorners(rFull), {rFull, 4, 4, rFull}, {4, rFull, 0, 12}} {
			bmp := shapeCanvas(t, 60, 44, dpi, black, func(cv *walk.Canvas) { fillShape(cv, rect{10, 6, 40, 32}, k, white) })
			img, err := bmp.ToImage()
			if err != nil {
				t.Fatal(err)
			}
			at := func(x, y int) int { r, _, _, _ := img.At(x, y).RGBA(); return int(r >> 8) }
			x0, y0, x1, y1 := sc(10), sc(6), sc(50), sc(38)
			soft := 0
			for y := range sc(44) {
				for x := range sc(60) {
					v := at(x, y)
					if (x < x0 || x >= x1 || y < y0 || y >= y1) && v != 0 {
						t.Fatalf("dpi %d %v: painted outside at %d,%d", dpi, k, x, y)
					}
					if v > 0 && v < 255 {
						soft++
					}
				}
			}
			if soft < 8 {
				t.Errorf("dpi %d %v: only %d partly covered pixels", dpi, k, soft)
			}
			mx, my := (x0+x1)/2, (y0+y1)/2
			for _, p := range [][2]int{{mx, my}, {mx, y0}, {mx, y1 - 1}, {x0, my}, {x1 - 1, my}} {
				if v := at(p[0], p[1]); v < 250 {
					t.Errorf("dpi %d %v: %v has coverage %d, want full", dpi, k, p, v)
				}
			}
			for i, p := range [][2]int{{x0, y0}, {x1 - 1, y0}, {x1 - 1, y1 - 1}, {x0, y1 - 1}} {
				if v := at(p[0], p[1]); k[i] == 0 && v != 255 || k[i] >= 4 && v > 120 {
					t.Errorf("dpi %d %v: corner %d has coverage %d", dpi, k, i, v)
				}
			}
			// nothing inside may be left uncovered
			for y := y0; y < y1; y++ {
				first, last := -1, -1
				for x := x0; x < x1; x++ {
					if at(x, y) == 255 {
						if first < 0 {
							first = x
						}
						last = x
					}
				}
				for x := first; first >= 0 && x <= last; x++ {
					if at(x, y) != 255 {
						t.Fatalf("dpi %d %v: hole at %d,%d", dpi, k, x, y)
					}
				}
			}
		}
	}
}

func BenchmarkCard(b *testing.B) {
	bmp, _ := walk.NewBitmapForDPI(walk.Size{Width: 400, Height: 200}, 144)
	defer bmp.Dispose()
	cv, _ := walk.NewCanvasFromImage(bmp)
	defer cv.Dispose()
	for b.Loop() {
		fillRound(cv, rect{4, 4, 200, 100}, rLg, T.Card)
		strokeRound(cv, rect{4, 4, 200, 100}, rLg, T.Stroke)
	}
}

// Every page's name fits the sidebar in full, selected (semibold) or not, at
// both of its widths.
func TestSidebarNamesFit(t *testing.T) {
	for _, client := range []int{900, 1280} {
		room := navLabel(rect{10, 0, sidebarWidth(client) - 20, 30}).W
		for i, title := range pageTitles {
			if title == "" {
				t.Errorf("page %d has no title", i)
			}
			if w := labelWidth(title, uiSemibold(10), 144); w > room {
				t.Errorf("window %d: %q needs %d units, has %d", client, title, w, room)
			}
		}
	}
}

// A long path loses folders from its middle; the drive and the file stay.
func TestShortenPathKeepsDriveAndFile(t *testing.T) {
	line := `a.exe   PID 1   ·   me   ·   session 1   ·   C:\` + strings.Repeat(`folder name\`, 12) + `a.exe`
	got := shortenPath(line, 400)
	if labelWidth(got, uiFont(10), screenDPI()) > 400 || !strings.Contains(got, `·   C:\…\`) || !strings.HasSuffix(got, `\a.exe`) {
		t.Errorf("shortened to %q", got)
	}
	for _, same := range []string{`b.exe   PID 2   ·   me   ·   session 0   ·   unavailable path`, `c.exe   PID 3   ·   me   ·   session 0   ·   C:\c.exe`, "plain"} {
		if got := shortenPath(same, 640); got != same {
			t.Errorf("%q became %q", same, got)
		}
	}
}

func TestSentence(t *testing.T) {
	for in, want := range map[string]string{
		"access is denied":          "Access is denied.",
		"notepad.exe is protected":  "notepad.exe is protected.",
		"The operation completed.":  "The operation completed.",
		"":                          "",
		"one line\nand another one": "One line\nand another one",
	} {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFailureTextIsReadable(t *testing.T) {
	for in, want := range map[string]string{"c0000409": "0xC0000409", "0": "0x00000000", "": "", "n/a": "n/a"} {
		if got := exceptionCode(in); got != want {
			t.Errorf("exceptionCode(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{`\\?\C:\a b\c.exe`: `C:\a b\c.exe`, `C:\c.exe`: `C:\c.exe`, `\\server\c.exe`: `\\server\c.exe`} {
		if got := plainPath(in); got != want {
			t.Errorf("plainPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// A wide fact takes two columns and moves to the next row when only one is left.
func TestWideFactsKeepTwoColumns(t *testing.T) {
	narrow, wide := fact{name: "a"}, fact{name: "b", wide: true}
	cells, rows := factCells([]fact{narrow, narrow, narrow, wide, wide}, 4)
	want := []factCell{{0, 0, 1}, {0, 1, 1}, {0, 2, 1}, {1, 0, 2}, {1, 2, 2}}
	if rows != 2 || !slices.Equal(cells, want) {
		t.Errorf("got %v in %d rows, want %v in 2", cells, rows, want)
	}
	if _, rows := factCells([]fact{wide, wide}, 1); rows != 2 {
		t.Errorf("one column: %d rows, want 2", rows)
	}
}

func TestDriverDateMatchesTheOtherDates(t *testing.T) {
	for in, want := range map[string]string{"11-21-2026": "2026-11-21", "6-3-2025": "2025-06-03", "": "", "2025-06-03": "2025-06-03"} {
		if got := isoDate(in); got != want {
			t.Errorf("isoDate(%q) = %q, want %q", in, got, want)
		}
	}
}
