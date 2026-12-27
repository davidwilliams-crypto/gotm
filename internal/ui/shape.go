//go:build windows

package ui

import (
	"math"
	"sync"
	"unsafe"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"

	"gotm/internal/art"
)

// GDI's RoundRect leaves stair-stepped corners, which the large radii and
// pills of Material 3 make obvious. The shapes here fill their straight parts
// with plain rectangles and blend anti-aliased corners over whatever is
// already painted. The corner coverage is computed once per radius in Go, and
// one small shared bitmap carries it to AlphaBlend, so painting any number of
// shapes creates no GDI objects.

// corners are radii in design units: top left, top right, bottom right,
// bottom left.
type corners [4]int

func allCorners(radius int) corners { return corners{radius, radius, radius, radius} }

// capRadius keeps a corner radius within half the shape's shorter side, so a
// radius never exceeds what the shape can hold and rFull gives a pill.
func capRadius(r rect, radius int) int {
	return max(0, min(radius, min(r.W, r.H)/2))
}

func fillRound(cv *walk.Canvas, r rect, radius int, c walk.Color) {
	fillShape(cv, r, allCorners(radius), c)
}

// strokeRound draws a one-pixel outline just inside r.
func strokeRound(cv *walk.Canvas, r rect, radius int, c walk.Color) {
	if r.W > 1 && r.H > 1 {
		paintShape(cv.HDC(), r.wr(), devCorners(r, allCorners(radius)), 1, c)
	}
}

// strokeThick draws an outline of w design units just inside r.
func strokeThick(cv *walk.Canvas, r rect, radius, w int, c walk.Color) {
	strokeCorners(cv, r, allCorners(radius), w, c)
}

func strokeCorners(cv *walk.Canvas, r rect, k corners, w int, c walk.Color) {
	if r.W > 2*w && r.H > 2*w {
		paintShape(cv.HDC(), r.wr(), devCorners(r, k), max(1, sc(w)), c)
	}
}

func fillShape(cv *walk.Canvas, r rect, k corners, c walk.Color) {
	if r.W > 0 && r.H > 0 {
		paintShape(cv.HDC(), r.wr(), devCorners(r, k), 0, c)
	}
}

// devCorners converts radii to device pixels, capped so that opposite corners
// never overlap.
func devCorners(r rect, k corners) corners {
	w := r.wr()
	limit := min(w.Width, w.Height) / 2
	for i, v := range k {
		if v >= rFull {
			k[i] = limit
		} else {
			k[i] = max(0, min(sc(v), limit))
		}
	}
	return k
}

// paintShape fills a rounded rectangle in device pixels, or outlines it with
// an inner stroke when stroke is not zero.
func paintShape(hdc win.HDC, w walk.Rectangle, k corners, stroke int, c walk.Color) {
	if w.Width <= 0 || w.Height <= 0 {
		return
	}
	x, y, r, b := w.X, w.Y, w.X+w.Width, w.Y+w.Height
	tl, tr, br, bl := k[0], k[1], k[2], k[3]
	box := func(x1, y1, x2, y2 int) {
		fillRectPixels(hdc, walk.Rectangle{X: x1, Y: y1, Width: x2 - x1, Height: y2 - y1}, c)
	}
	if stroke > 0 {
		box(x+tl, y, r-tr, y+stroke)
		box(x+bl, b-stroke, r-br, b)
		box(x, y+tl, x+stroke, b-bl)
		box(r-stroke, y+tr, r, b-br)
	} else {
		top, bottom := max(tl, tr), max(bl, br)
		box(x, y+top, r, b-bottom)
		box(x+tl, y, r-tr, y+min(top, tl, tr))
		// where two neighbouring radii differ, the taller corner leaves a
		// strip beside it on the other side
		box(x+tl, y+min(tl, tr), r-tr, y+top)
		if tl < tr {
			box(x, y+tl, x+tl, y+top)
		} else if tr < tl {
			box(r-tr, y+tr, r, y+top)
		}
		box(x+bl, b-bottom, r-br, b)
		if bl < br {
			box(x, b-bottom, x+bl, b-bl)
		} else if br < bl {
			box(r-br, b-bottom, r, b-br)
		}
	}
	corner := func(n, qx, qy, dx, dy int) {
		if n > 0 {
			disc.blit(hdc, n, stroke, qx, qy, dx, dy, c)
		}
	}
	corner(tl, 0, 0, x, y)
	corner(tr, 1, 0, r-tr, y)
	corner(br, 1, 1, r-br, b-br)
	corner(bl, 0, 1, x, b-bl)
}

// fillCircle paints an anti-aliased disc centred in design units.
func fillCircle(cv *walk.Canvas, cx, cy, d int, c walk.Color) {
	n := max(2, sc(d))
	paintShape(cv.HDC(), walk.Rectangle{X: sc(cx) - n/2, Y: sc(cy) - n/2, Width: n, Height: n}, allCorners(n/2), 0, c)
}

// drawTick paints a check mark for a box of side design units, centred in r.
func drawTick(cv *walk.Canvas, r rect, side int, c walk.Color) {
	paintTick(cv.HDC(), r.wr(), sc(side), c)
}

func paintTick(hdc win.HDC, w walk.Rectangle, side int, c walk.Color) {
	if side > 0 {
		disc.blit(hdc, side, tickMark, 0, 0, w.X+(w.Width-side)/2, w.Y+(w.Height-side)/2, c)
	}
}

// ---- corner coverage ------------------------------------------------------------

type maskKey struct{ radius, stroke int }

// tickMark in place of a stroke asks for a check mark in a box of radius
// pixels a side; it is drawn from the first quarter of the sheet.
const tickMark = -1

// maskFor returns the coverage (0..255) of the top left quarter of a disc, or
// of a ring when stroke is not zero, row by row.
func maskFor(k maskKey) []byte {
	const sub = 8 // samples per pixel side
	n := k.radius
	if k.stroke == tickMark {
		return art.TickMask(n)
	}
	m := make([]byte, n*n)
	outer, inner := float64(n), float64(n-k.stroke)
	if k.stroke == 0 {
		inner = -1
	}
	for y := range n {
		for x := range n {
			// Most pixels are wholly inside or outside.
			far := math.Hypot(float64(n-x), float64(n-y))
			near := math.Hypot(float64(n-x-1), float64(n-y-1))
			if near >= outer || far <= inner {
				continue
			}
			if far <= outer && near >= inner {
				m[y*n+x] = 255
				continue
			}
			hit := 0
			for sy := range sub {
				for sx := range sub {
					d := math.Hypot(float64(n-x)-(float64(sx)+0.5)/sub, float64(n-y)-(float64(sy)+0.5)/sub)
					if d <= outer && d > inner {
						hit++
					}
				}
			}
			m[y*n+x] = byte(hit * 255 / (sub * sub))
		}
	}
	return m
}

// discSheet is the shared bitmap: it holds one tinted disc or ring at a time.
type discSheet struct {
	mu    sync.Mutex
	masks map[maskKey][]byte
	hdc   win.HDC
	bmp   win.HBITMAP
	side  int
	pix   []uint32
	held  maskKey // what the bitmap shows now
	color walk.Color
}

var disc = discSheet{masks: map[maskKey][]byte{}}

const maskCacheMax = 256 // a handful of radii at each display scale is normal

// blit blends (AC_SRC_OVER, which is zero) one quarter (qx, qy) of a disc of radius n over the target.
func (d *discSheet) blit(hdc win.HDC, n, stroke, qx, qy, dx, dy int, c walk.Color) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for range 2 {
		if !d.show(maskKey{n, stroke}, c) {
			return
		}
		blend := win.BLENDFUNCTION{SourceConstantAlpha: 255, AlphaFormat: win.AC_SRC_ALPHA}
		if win.AlphaBlend(hdc, int32(dx), int32(dy), int32(n), int32(n), d.hdc, int32(qx*n), int32(qy*n), int32(n), int32(n), blend) {
			return
		}
		// A memory DC dies with the thread that made it: build a new one once.
		d.release()
	}
}

func (d *discSheet) release() {
	if d.hdc != 0 {
		win.DeleteDC(d.hdc)
	}
	if d.bmp != 0 {
		win.DeleteObject(win.HGDIOBJ(d.bmp))
	}
	d.hdc, d.bmp, d.side, d.pix, d.held = 0, 0, 0, nil, maskKey{}
}

// show makes the bitmap hold the disc k in colour c.
func (d *discSheet) show(k maskKey, c walk.Color) bool {
	n := k.radius
	if d.side < 2*n {
		d.release()
		side := max(64, 2*n)
		var bi win.BITMAPINFO
		bi.BmiHeader = win.BITMAPINFOHEADER{BiWidth: int32(side), BiHeight: -int32(side), BiPlanes: 1, BiBitCount: 32, BiCompression: win.BI_RGB}
		bi.BmiHeader.BiSize = uint32(unsafe.Sizeof(bi.BmiHeader))
		var bits unsafe.Pointer
		d.hdc = win.CreateCompatibleDC(0)
		d.bmp = win.CreateDIBSection(d.hdc, &bi.BmiHeader, win.DIB_RGB_COLORS, &bits, 0, 0)
		if d.hdc == 0 || d.bmp == 0 || bits == nil {
			d.release()
			return false
		}
		win.SelectObject(d.hdc, win.HGDIOBJ(d.bmp))
		d.side, d.pix = side, unsafe.Slice((*uint32)(bits), side*side)
	}
	if d.held == k && d.color == c {
		return true
	}
	mask, ok := d.masks[k]
	if !ok {
		if len(d.masks) >= maskCacheMax {
			clear(d.masks)
		}
		mask = maskFor(k)
		d.masks[k] = mask
	}
	win.GdiFlush() // earlier blends may still be reading the bitmap
	var tint [256]uint32
	for a := range uint32(256) { // premultiplied BGRA
		mul := func(v byte) uint32 { return (uint32(v)*a + 127) / 255 }
		tint[a] = a<<24 | mul(c.R())<<16 | mul(c.G())<<8 | mul(c.B())
	}
	for y := range n {
		row, below := d.pix[y*d.side:][:2*n], d.pix[(2*n-1-y)*d.side:][:2*n]
		for x := range n {
			v := tint[mask[y*n+x]]
			row[x], row[2*n-1-x], below[x], below[2*n-1-x] = v, v, v, v
		}
	}
	d.held, d.color = k, c
	return true
}
