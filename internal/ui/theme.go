//go:build windows

package ui

import (
	"math"
	"os"
	"strings"
	"sync"
	"unsafe"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"

	"gotm/internal/material"
)

// palette holds every colour gotm paints with. The values are Material 3
// colour roles computed from a seed colour (see internal/material); each field
// names the role it carries. While Windows' high-contrast mode is on, the
// palette is built from the system colours instead.
//
// The resource channel colours are Material "extended colours": a card, its
// graph and its legend must share one hue per resource, and the recorder plots
// several series at once. Their hues are fixed, so CPU stays blue and memory
// stays violet whatever the seed; only their tone follows the theme.
type palette struct {
	Bg                                       walk.Color // surface: the page ground
	Side                                     walk.Color // surface container: the navigation area and the title bar
	Card                                     walk.Color // surface container: every card, table and tile
	Sunken                                   walk.Color // surface: a well inside a card
	CardHi                                   walk.Color // the hover state layer over a card
	High                                     walk.Color // surface container highest: tracks, steppers, search fields
	Tint, OnTint                             walk.Color // secondary container and its content: selected rows, tabs, chips
	Edge                                     walk.Color // a card's outline: none in Material's filled card, visible in high contrast
	Line                                     walk.Color // outline variant: decorative dividers only
	Stroke                                   walk.Color // outline: control boundaries that must be seen
	Grid                                     walk.Color // graph grid lines
	Text, Muted                              walk.Color // on surface, on surface variant
	Disabled                                 walk.Color // on surface at 38%
	Accent                                   walk.Color // primary
	AccentHover                              walk.Color // primary under its hover state layer
	OnAccent                                 walk.Color // on primary
	AccentInk                                walk.Color // primary, as text and glyphs
	Second, OnSecond                         walk.Color // secondary and on secondary: a switched-on toggle
	Hero, OnHero                             walk.Color // primary container and its content: the one selected resource
	Focus                                    walk.Color // secondary: the keyboard focus ring
	Good, Warn, Bad                          walk.Color // extended green and amber, error
	GoodTint, WarnTint, BadTint              walk.Color // their containers
	OnBadTint                                walk.Color // on error container
	Inverse, OnInverse                       walk.Color // inverse surface and its content: tooltips on graphs
	CPU, Mem, GPU, Disk, Net, Power, Thermal walk.Color
	Clock                                    walk.Color // a calm cyan: clocks are information, not a warning
	RowAlt, RowSel, RowSelText, TableBG      walk.Color
}

func hex(v uint32) walk.Color { return walk.RGB(byte(v>>16), byte(v>>8), byte(v)) }

// brandSeed is the blue of gotm's icon; the default scheme grows from it.
const brandSeed = 0x2152e5

// Material state layers: the content colour laid over its container.
const (
	stateHover = 0.08
	statePress = 0.10
)

// over applies a state layer: ink, the colour of the content, over its ground.
func over(ground, ink walk.Color, state float64) walk.Color { return blend(ink, ground, state) }

// materialPalette derives gotm's palette from a seed colour.
// heroTone is the light scheme's hero container. Vibrant's own is close to neon
// for some hues (green, orange), too loud for the largest coloured area on a
// page, so its chroma is limited.
func heroTone(seed uint32) material.RGB {
	h := material.FromRGB(material.RGB(seed))
	h.Chroma, h.Tone = min(h.Chroma, 32), 90
	return h.RGB()
}

func materialPalette(seed uint32, dark bool) palette {
	s := material.New(material.RGB(seed), dark)
	c := func(v material.RGB) walk.Color { return hex(uint32(v)) }
	// An extended colour reads its hue at the tone Material gives "primary",
	// and its container at the tone it gives "primary container".
	ink := func(hue, chroma float64) walk.Color {
		if dark {
			return c(material.HCT{Hue: hue, Chroma: chroma, Tone: 80}.RGB())
		}
		return c(material.HCT{Hue: hue, Chroma: chroma, Tone: 40}.RGB())
	}
	container := func(hue, chroma float64) walk.Color {
		if dark {
			return c(material.HCT{Hue: hue, Chroma: chroma, Tone: 25}.RGB())
		}
		return c(material.HCT{Hue: hue, Chroma: chroma, Tone: 92}.RGB())
	}
	card, on := c(s.Container), c(s.OnSurface)
	hero := c(s.PrimaryContainer)
	rowSel, rowSelText := c(s.SecondaryContainer), c(s.OnSecondaryContainer)
	if !dark {
		hero = c(heroTone(seed))
		// A selected row is one thin band among many: Material's light
		// container is too close to the card, and its ink paler than the
		// rows around it.
		h := material.FromRGB(s.SecondaryContainer)
		h.Tone = 84
		rowSel, rowSelText = c(h.RGB()), on
	}
	return palette{
		Bg:          c(s.Surface),
		Side:        card,
		Card:        card,
		Sunken:      c(s.Surface),
		CardHi:      over(card, on, stateHover),
		High:        c(s.ContainerHighest),
		Tint:        c(s.SecondaryContainer),
		OnTint:      c(s.OnSecondaryContainer),
		Edge:        card,
		Line:        c(s.OutlineVariant),
		Stroke:      c(s.Outline),
		Grid:        blend(c(s.OutlineVariant), card, 0.55),
		Text:        on,
		Muted:       c(s.OnSurfaceVariant),
		Disabled:    blend(on, card, 0.38),
		Accent:      c(s.Primary),
		AccentHover: over(c(s.Primary), c(s.OnPrimary), stateHover),
		OnAccent:    c(s.OnPrimary),
		AccentInk:   c(s.Primary),
		Second:      c(s.Secondary),
		OnSecond:    c(s.OnSecondary),
		Hero:        hero,
		OnHero:      c(s.OnPrimaryContainer),
		Focus:       c(s.Secondary),
		Good:        ink(155, 48),
		Warn:        ink(78, 60),
		Bad:         c(s.Error),
		GoodTint:    container(155, 30),
		WarnTint:    container(78, 36),
		BadTint:     c(s.ErrorContainer),
		OnBadTint:   c(s.OnErrorContainer),
		Inverse:     c(s.InverseSurface),
		OnInverse:   c(s.InverseOnSurface),
		CPU:         ink(272, 60),
		Mem:         ink(345, 56),
		GPU:         ink(185, 44),
		Disk:        ink(140, 50),
		Net:         ink(62, 56),
		Power:       ink(92, 56),
		Thermal:     ink(35, 60),
		Clock:       ink(230, 44),
		RowAlt:      card, // Material lists have no zebra stripes
		RowSel:      rowSel,
		RowSelText:  rowSelText,
		TableBG:     card,
	}
}

// The scheme in use: a seed colour, and dark or light. Settings change them
// through App.retheme.
var (
	themeSeed uint32 = brandSeed
	themeDark        = true
)

// basePalette is the Material palette for the chosen seed and mode. It is
// recomputed only when one of them changes: a scheme takes a few milliseconds.
var basePalette = sync.OnceValue(func() palette { return materialPalette(brandSeed, true) })

func chooseScheme(seed uint32, dark bool) {
	if seed == themeSeed && dark == themeDark {
		return
	}
	themeSeed, themeDark = seed, dark
	basePalette = sync.OnceValue(func() palette { return materialPalette(seed, dark) })
}

// Material corner sizes, in design units. The shape helpers cap a radius at
// half the shape's shorter side, so rFull always gives a pill.
const (
	rXs   = 4   // extra small: tiny tiles, inner corners of a connected group
	rSm   = 8   // small: pressed buttons, graph tiles
	rMd   = 12  // medium: chips, small cards
	rLg   = 16  // large: cards and tables
	rXl   = 20  // large increased: the hero card
	rFull = 999 // full: buttons, tabs, badges, tracks
)

// T is the palette in use. Everything reads it at paint time, so swapping it
// and repainting is enough to re-theme the owner-drawn surfaces.
var T = basePalette()

// highContrast is true while the high-contrast palette is active.
var highContrast bool

// highContrastOn asks Windows whether a high-contrast theme is active.
// GOTM_HIGH_CONTRAST=1 forces the system-colour palette for testing.
func highContrastOn() bool {
	if os.Getenv("GOTM_HIGH_CONTRAST") != "" {
		return true
	}
	var hc struct {
		Size   uint32
		Flags  uint32
		Scheme *uint16
	}
	hc.Size = uint32(unsafe.Sizeof(hc))
	if r, _, _ := procSystemParametersInfo.Call(win.SPI_GETHIGHCONTRAST, uintptr(hc.Size), uintptr(unsafe.Pointer(&hc)), 0); r == 0 {
		return false
	}
	return hc.Flags&1 != 0 // HCF_HIGHCONTRASTON
}

// applyTheme selects the palette for the current system state and reports
// whether anything changed. It runs before the first window is built and
// again on WM_SYSCOLORCHANGE / WM_THEMECHANGED.
func applyTheme() bool {
	hc, before := highContrastOn(), T
	if hc {
		T = highContrastPalette()
	} else {
		T = basePalette()
	}
	changed := hc != highContrast || T != before
	highContrast = hc
	return changed
}

const (
	colorWindow        = 5
	colorWindowText    = 8
	colorHighlight     = 13
	colorHighlightText = 14
	colorBtnFace       = 15
	colorGrayText      = 17
)

func sysColor(i int) walk.Color {
	c := win.GetSysColor(i)
	return walk.RGB(byte(c), byte(c>>8), byte(c>>16))
}

// luma is the relative brightness of a colour, 0 (black) to 1 (white).
func luma(c walk.Color) float64 {
	return (0.2126*float64(c.R()) + 0.7152*float64(c.G()) + 0.0722*float64(c.B())) / 255
}

// highContrastPalette builds gotm's palette from the user's high-contrast
// theme: their window, text, selection and disabled-text colours carry the
// meaning they have everywhere else, outlines use the text colour so every
// card and separator is visible, and the resource hues are darkened or
// lightened until they stand out from the chosen background.
func highContrastPalette() palette {
	bg := sysColor(colorWindow)
	txt := sysColor(colorWindowText)
	hi := sysColor(colorHighlight)
	hiT := sysColor(colorHighlightText)
	gray := sysColor(colorGrayText)
	side := sysColor(colorBtnFace)
	// Resource colours also carry small numeric labels. Keep their hues
	// identifiable while giving each a readable contrast on the user's window.
	bgLum := luminance(bg)
	toward := walk.RGB(0, 0, 0)
	if bgLum < 0.18 {
		toward = walk.RGB(255, 255, 255)
	}
	vivid := func(c walk.Color) walk.Color {
		for i := 0; i < 24; i++ {
			ink := luminance(c)
			if (max(ink, bgLum)+0.05)/(min(ink, bgLum)+0.05) >= 4.5 {
				break
			}
			c = blend(toward, c, 0.16)
		}
		return c
	}
	base := basePalette()
	p := base
	p.Bg, p.Side, p.Card, p.Sunken = bg, side, bg, bg
	p.CardHi, p.Tint, p.OnTint = blend(hi, bg, 0.22), blend(hi, bg, 0.45), txt
	p.Second, p.OnSecond = hi, hiT
	p.High, p.Hero, p.OnHero = bg, blend(hi, bg, 0.45), txt
	p.Inverse, p.OnInverse = bg, txt
	p.Edge, p.Line, p.Stroke, p.Grid = txt, txt, txt, gray
	p.Text, p.Muted, p.Disabled = txt, txt, gray
	p.Accent, p.AccentHover, p.OnAccent = hi, hi, hiT
	p.AccentInk, p.Focus = txt, hi
	p.GoodTint, p.WarnTint, p.BadTint, p.OnBadTint = bg, bg, bg, txt
	p.Good, p.Warn, p.Bad = vivid(base.Good), vivid(base.Warn), vivid(base.Bad)
	p.CPU, p.Mem, p.GPU = vivid(base.CPU), vivid(base.Mem), vivid(base.GPU)
	p.Disk, p.Net = vivid(base.Disk), vivid(base.Net)
	p.Power, p.Thermal, p.Clock = vivid(base.Power), vivid(base.Thermal), vivid(base.Clock)
	p.RowAlt = blend(txt, bg, 0.06)
	p.RowSel, p.RowSelText, p.TableBG = hi, hiT, bg
	return p
}

func luminance(c walk.Color) float64 {
	linear := func(channel byte) float64 {
		v := float64(channel) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R()) + 0.7152*linear(c.G()) + 0.0722*linear(c.B())
}

// blend mixes fg over bg at alpha a (0..1); GDI has no alpha, so tints are
// pre-composited against the known surface colour.
func blend(fg, bg walk.Color, a float64) walk.Color {
	m := func(f, b byte) byte { return byte(float64(b) + (float64(f)-float64(b))*a + 0.5) }
	return walk.RGB(m(fg.R(), bg.R()), m(fg.G(), bg.G()), m(fg.B(), bg.B()))
}

// ---- fonts ------------------------------------------------------------------

type fontKey struct {
	family string
	pt     int
	style  walk.FontStyle
}

var (
	fontMu    sync.Mutex
	fontCache = map[fontKey]*walk.Font{}
)

func fontOf(family string, pt int, style walk.FontStyle) *walk.Font {
	k := fontKey{family, pt, style}
	fontMu.Lock()
	defer fontMu.Unlock()
	if f, ok := fontCache[k]; ok {
		return f
	}
	f, err := walk.NewFont(family, pt, style)
	if err != nil {
		f, _ = walk.NewFont("Segoe UI", pt, style)
	}
	fontCache[k] = f
	return f
}

func uiFont(pt int) *walk.Font     { return fontOf(uiFamily(), pt, 0) }
func uiSemibold(pt int) *walk.Font { return fontOf(uiStrongFamily(), pt, 0) }
func iconFont(pt int) *walk.Font   { return fontOf(iconFamily(), pt, 0) }
func monoFont(pt int) *walk.Font   { return fontOf("Cascadia Mono", pt, 0) }

var (
	iconOnce sync.Once
	iconFam  string
)

// iconFamily prefers Segoe Fluent Icons (Windows 11), falling back to MDL2.
func iconFamily() string {
	iconOnce.Do(func() {
		iconFam = "Segoe MDL2 Assets"
		if f, err := walk.NewFont("Segoe Fluent Icons", 12, 0); err == nil && f != nil {
			// NewFont succeeds for missing families, so probe the registry key list instead
			if fontInstalled("Segoe Fluent Icons") {
				iconFam = "Segoe Fluent Icons"
			}
			f.Dispose() // probe only; one font, once
		}
	})
	return iconFam
}

// ---- title bar and dark mode plumbing -------------------------------------------

const (
	dwmaUseImmersiveDarkMode = 20
	dwmaCaptionColor         = 35
	dwmaTextColor            = 36
	dwmaColorDefault         = 0xFFFFFFFF
)

// titleBar asks DWM for a caption that matches the palette: dark to match the
// sidebar, or the system's own caption in high-contrast mode.
func titleBar(hwnd win.HWND) {
	on := int32(0)
	if luma(T.Side) < 0.5 {
		on = 1
	}
	win.DwmSetWindowAttribute(hwnd, win.DWMWINDOWATTRIBUTE(dwmaUseImmersiveDarkMode), unsafe.Pointer(&on), 4)
	col, txt := uint32(dwmaColorDefault), uint32(dwmaColorDefault)
	if !highContrast {
		col = uint32(T.Side.R()) | uint32(T.Side.G())<<8 | uint32(T.Side.B())<<16
		txt = uint32(T.Text.R()) | uint32(T.Text.G())<<8 | uint32(T.Text.B())<<16
	}
	win.DwmSetWindowAttribute(hwnd, win.DWMWINDOWATTRIBUTE(dwmaCaptionColor), unsafe.Pointer(&col), 4)
	win.DwmSetWindowAttribute(hwnd, win.DWMWINDOWATTRIBUTE(dwmaTextColor), unsafe.Pointer(&txt), 4)
}

// darkControl switches a native control (edit, list view, scrollbar…) to the
// system visual style that matches the scheme, given its dark name. In high-contrast mode the system style stays.
func darkControl(hwnd win.HWND, class string) {
	if highContrast {
		return
	}
	if class == "" {
		class = "DarkMode_Explorer"
	}
	if !themeDark {
		class = strings.TrimPrefix(class, "DarkMode_")
	}
	p, err := syscallUTF16(class)
	if err != nil {
		return
	}
	win.SetWindowTheme(hwnd, p, nil)
}

// ---- seeds --------------------------------------------------------------------

// seedChoice is one colour Settings offers to grow the scheme from.
type seedChoice struct {
	Name string
	RGB  uint32
}

var seedChoices = []seedChoice{
	{"gotm blue", brandSeed},
	{"Violet", 0x7c4dff},
	{"Rose", 0xd81b60},
	{"Orange", 0xe65100},
	{"Green", 0x2e7d32},
	{"Teal", 0x00838f},
}

func seedValues() []uint32 {
	out := make([]uint32, len(seedChoices))
	for i, s := range seedChoices {
		out[i] = s.RGB
	}
	return out
}
