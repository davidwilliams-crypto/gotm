//go:build windows

package ui

import "github.com/tailscale/walk"

// Small Material 3 components painted inside owner-drawn pages. Each draws
// one state; the page registers the hit area and the accessible item.

// cardEdge outlines a card where fills alone cannot separate it from the page.
// A Material filled card has no outline of its own.
func cardEdge(cv *walk.Canvas, r rect, radius int) {
	if highContrast {
		strokeRound(cv, r, radius, T.Edge)
	}
}

// progress is a linear indicator: the active part, a gap, the rest of the
// track in a quiet tone of the same colour, and a stop dot at its end.
func progress(cv *walk.Canvas, r rect, part float64, c, ground walk.Color) {
	if r.W < 12 {
		return
	}
	part = max(0, min(1, part))
	active := int(float64(r.W)*part + 0.5)
	if part > 0 {
		active = max(active, r.H)
	}
	if highContrast {
		strokeRound(cv, r, rFull, T.Edge)
		fillRound(cv, rect{r.X, r.Y, active, r.H}, rFull, c)
		return
	}
	if rest := r.W - active - 4; active == 0 {
		fillRound(cv, r, rFull, blend(c, ground, 0.24))
	} else if rest >= r.H {
		fillRound(cv, rect{r.X + active + 4, r.Y, rest, r.H}, rFull, blend(c, ground, 0.24))
	}
	if r.W-active > r.H*3 {
		fillRound(cv, rect{r.X + r.W - r.H, r.Y, r.H, r.H}, rFull, c)
	}
	fillRound(cv, rect{r.X, r.Y, active, r.H}, rFull, c)
}

// filterChip is outlined when off; when on it is filled and shows a check mark.
func filterChip(cv *walk.Canvas, r rect, text string, on, hover bool, ground walk.Color) {
	radius := min(rMd, r.H/3)
	fill, ink := ground, T.Muted
	switch {
	case highContrast && on:
		fill, ink = T.Accent, T.OnAccent
	case highContrast:
		ink = T.Text
	case on:
		fill, ink = T.Tint, T.OnTint
	}
	if hover && !highContrast {
		fill = over(fill, ink, stateHover)
	}
	fillRound(cv, r, radius, fill)
	if !on || highContrast {
		strokeRound(cv, r, radius, T.Stroke)
	}
	font := uiSemibold(9)
	if w := textWidth(cv, text, font); on && r.W >= w+34 {
		x := r.X + (r.W-w-20)/2
		drawTick(cv, rect{x, r.Y, 14, r.H}, 16, ink)
		drawText(cv, text, font, ink, rect{x + 20, r.Y, r.X + r.W - x - 20, r.H}, taLeft)
		return
	}
	drawText(cv, text, font, ink, r, taCenter)
}

// groupCorners are the corners of one button of a connected group: round at
// the group's ends and all around the chosen one.
func groupCorners(on, first, last bool) corners {
	k := allCorners(rXs)
	if first || on {
		k[0], k[3] = rFull, rFull
	}
	if last || on {
		k[1], k[2] = rFull, rFull
	}
	return k
}

// groupItem is one button of a connected group: the outer ends are round, the
// inner corners small, and the chosen one becomes a full pill.
func groupItem(cv *walk.Canvas, r rect, text string, on, hover, first, last bool) {
	fill, ink := T.High, T.Muted
	switch {
	case highContrast && on:
		fill, ink = T.Accent, T.OnAccent
	case highContrast:
		ink = T.Text
	case on:
		fill, ink = T.Second, T.OnSecond
	}
	if hover && !highContrast {
		fill = over(fill, ink, stateHover)
	}
	k := groupCorners(on, first, last)
	fillShape(cv, r, k, fill)
	if highContrast {
		paintShape(cv.HDC(), r.wr(), devCorners(r, k), 1, T.Stroke)
	}
	drawText(cv, text, uiSemibold(9), ink, r, taCenter)
}

const switchW, switchH = 44, 26

// toggleSwitch is a Material switch at desktop density.
func toggleSwitch(cv *walk.Canvas, x, y int, on, hover bool) {
	r := rect{x, y, switchW, switchH}
	if on {
		handle := T.OnAccent
		fillRound(cv, r, rFull, T.Accent)
		if highContrast {
			strokeRound(cv, r, rFull, T.Stroke)
		} else if hover {
			handle = T.Hero
		}
		fillCircle(cv, x+switchW-switchH/2, y+switchH/2, 20, handle)
		drawTick(cv, rect{x + switchW - switchH, y, switchH, switchH}, 16, T.Accent)
		return
	}
	handle := T.Stroke
	if hover {
		handle = T.Muted
	}
	fillRound(cv, r, rFull, T.High)
	strokeThick(cv, r, rFull, 2, T.Stroke)
	fillCircle(cv, x+switchH/2, y+switchH/2, 13, handle)
}
