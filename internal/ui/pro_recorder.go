//go:build windows

package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"

	"gotm/internal/metrics"
)

// recorderPage is the flight recorder: a timeline of recent history. Click or
// drag on it to pick a moment and see which processes were busiest then.
type recorderPage struct {
	exportJob         singleFileJob
	app               *App
	root              *walk.Composite
	view              *canvasView
	plot              rect // plot used by the most recent paint, for mouse scrubbing
	rangeSecs         int
	selT              int64 // selected time (unix ms); 0 = follow live
	live              bool
	backgroundStarted bool

	bRec, bMark, bExport, bDisk, bClear *button
	bRange                              [4]*button
	bar                                 []*button
	rangeChoices                        [4]int

	// shownState is what the last invalidation showed; sync repaints only
	// when it changes (a paused recording draws the same image every tick).
	shownState recorderState
	// The plotted curves of the current window, rebuilt only when the
	// window's samples change, and their data version for the graph cache.
	plotWin                  recorderWindow
	plotVer                  uint64
	samples                  []metrics.RecSample
	times                    []int64
	cpuVals, memVals, gpuVal []float64
}

// recorderState is everything sync can change on the recorder canvas.
type recorderState struct {
	window                     recorderWindow
	held                       int
	newest, oldest             int64
	marks, rangeSecs           int
	selT                       int64
	live, on, persist, exports bool
	diskErr                    string
}

// recorderWindow identifies the samples plotted for one time span: samples
// are only ever appended, evicted from the front, cleared or merged in, and
// each of these changes the count or the end points.
type recorderWindow struct {
	from, to    int64
	n           int
	first, last int64
}

func newRecorderPage(a *App) *recorderPage {
	p := &recorderPage{app: a, rangeSecs: 900, live: true,
		rangeChoices: [4]int{300, 900, 3600, 10800}}
	p.view = newCanvasView(p.paint)
	p.view.onHide = p.releasePlot
	p.view.keyboard, p.view.keyName = true, "Flight recording. Left or Right selects a sample, Home the oldest, End returns to live, Space starts or pauses recording."
	p.view.acc, p.view.accName, p.view.accCtl = true, "Flight recording", ctlPane
	p.view.onClick = p.onClick
	p.view.onMove = func(x, y int) {
		if p.view.left {
			p.pick(x, y)
		}
	}

	p.bRec = newButton("Start recording", "", func() {
		a.rec.SetEnabled(!a.rec.Enabled())
		p.sync()
	})
	p.bRec.accent = true
	p.bRec.also = []string{"Recording"}
	p.bRec.tip = "Start or pause recording (Space)"
	p.bMark = newButton("Add marker", "", func() {
		when := time.Now().UnixMilli()
		if !p.live && p.selT != 0 {
			when = p.selT
		}
		a.rec.AddMark(time.UnixMilli(when).Format("15:04:05"), when)
		p.view.invalidate()
	})
	p.bExport = newButton("Export CSV", "", p.export)
	p.bDisk = newButton("Keep on disk", "", func() {
		a.saveConfig(func(c *configT) { c.RecorderDisk = !c.RecorderDisk })
		p.sync()
	})
	p.bDisk.toggle = true
	p.bDisk.also = []string{"Disk saving on"}
	p.bDisk.tip = "Keep recorded samples on disk"
	p.bExport.also = []string{"Exporting…"}
	p.bClear = newButton("Clear", "", func() {
		if !a.confirm("Clear recording", "Clear the recording and markers from memory?\n\nSaved recordings on disk are kept.") {
			return
		}
		a.rec.Clear()
		p.selT, p.live = 0, true
		p.view.invalidate()
	})
	p.bClear.danger = true
	labels := [4]string{"5 min", "15 min", "1 hour", "3 hours"}
	for i := range p.bRange {
		i := i
		p.bRange[i] = newButton(labels[i], "", func() {
			p.rangeSecs = p.rangeChoices[i]
			p.sync()
		})
		b := p.bRange[i]
		b.toggle, b.grouped, b.first, b.last = true, true, i == 0, i == len(p.bRange)-1
		b.width = rangeButton
	}
	return p
}

const rangeButton = 76 // the widest of the time range buttons

func (p *recorderPage) build() decl.Widget {
	p.bar = []*button{p.bRec, p.bMark, p.bExport, p.bDisk, p.bClear}
	bar := append(buttonWidgets(p.bar), decl.HSpacer{})
	ranges := []decl.Widget{decl.Label{Text: "Time range", TextColor: T.Muted}, decl.HSpacer{Size: 8}}
	for _, b := range p.bRange {
		ranges = append(ranges, b.widget())
	}
	ranges = append(ranges, decl.HSpacer{})
	rangeRow := commandRow(ranges)
	rangeRow.Layout = decl.HBox{MarginsZero: true, Spacing: 2}
	return decl.Composite{
		AssignTo:      &p.root,
		StretchFactor: 1,
		Background:    decl.SolidColorBrush{Color: T.Bg},
		Layout:        decl.VBox{MarginsZero: true, SpacingZero: true},
		Children: []decl.Widget{
			p.app.heads[pgRecorder].declare(0, 76, 0, 76, 0),
			decl.Composite{
				StretchFactor: bodyStretch,
				Background:    decl.SolidColorBrush{Color: T.Bg},
				Layout:        decl.VBox{Margins: padBody, Spacing: 10},
				Children: []decl.Widget{
					commandRow(bar), rangeRow,
					p.view.declare(0, 0, 0, 0, bodyStretch),
				},
			},
			p.app.foots[pgRecorder].declare(0, footHeight, 0, footHeight, 0),
		},
	}
}

func (p *recorderPage) init() {
	p.app.registerRoot(pgRecorder, p.root)
	p.fitToolbar(p.app.bodyWidth())
	p.sync()
}

func (p *recorderPage) fitToolbar(width int) {
	if width > 0 {
		setForm(p.bar, formFor(p.bar, width), width)
		for _, b := range p.bRange { // beside their label in the smallest window
			b.width = clampI((width-92)/len(p.bRange), 60, rangeButton)
		}
		setForm(p.bRange[:], formFull, width)
	}
}

// Persistence and retention belong to the application session, even if the
// recorder's native controls have not been created yet.
func (p *recorderPage) startBackground() {
	if p.backgroundStarted {
		return
	}
	p.backgroundStarted = true
	p.app.rec.SetPersist(p.app.cfg.RecorderDisk)
	load := p.app.cfg.RecorderDisk
	go func() {
		p.app.rec.PruneDisk(72 * time.Hour)
		if load {
			p.app.rec.LoadDisk(3 * time.Hour)
			p.app.mw.Synchronize(p.sync)
		}
	}()
	p.sync()
}

func (p *recorderPage) shown()                   { p.sync(); p.view.invalidate() }
func (p *recorderPage) tick(*metrics.Snapshot)   { p.sync() }
func (p *recorderPage) focusTarget() walk.Window { return p.view.cw }
func (p *recorderPage) reload()                  { p.sync(); p.view.invalidate() }
func (p *recorderPage) pageKey(key walk.Key, mods walk.Modifiers) bool {
	if mods != 0 {
		return false
	}
	switch key {
	case walk.KeySpace:
		p.bRec.onClick()
		return true
	case walk.KeyEnd, walk.KeyReturn:
		p.live, p.selT = true, 0
	case walk.KeyLeft, walk.KeyRight, walk.KeyHome:
		// Step from the displayed sample (the newest while live) with a
		// binary search rather than copying the whole recording per key.
		from := int64(math.MaxInt64)
		if !p.live {
			from = p.selT
		}
		offset := 0
		switch key {
		case walk.KeyHome:
			from = math.MinInt64
		case walk.KeyLeft:
			offset = -1
		case walk.KeyRight:
			offset = 1
		}
		s, ok := p.app.rec.Step(from, offset)
		if !ok {
			return true
		}
		p.selT, p.live = s.T, false
	default:
		return false
	}
	p.view.keyHit = "plot"
	p.view.invalidate()
	return true
}

func (p *recorderPage) sync() {
	on := p.app.rec.Enabled()
	p.bRec.accent = !on
	p.bRec.set(true, on)
	if on {
		p.bRec.setText("Recording")
	} else {
		p.bRec.setText("Start recording")
	}
	persist := p.app.rec.Persist()
	p.bDisk.set(true, persist)
	if persist {
		p.bDisk.setText("Disk saving on")
	} else {
		p.bDisk.setText("Keep on disk")
	}
	hasSamples := p.app.rec.Len() > 0
	exporting := p.exportJob.active()
	p.bExport.set(hasSamples && !exporting, false)
	if exporting {
		p.bExport.setText("Exporting…")
	} else {
		p.bExport.setText("Export CSV")
	}
	p.bClear.set(hasSamples, false)
	p.bMark.set(hasSamples, false)
	for i, b := range p.bRange {
		b.set(true, p.rangeSecs == p.rangeChoices[i])
	}
	// The buttons above repaint themselves when they change. Repaint the
	// timeline only when something it draws has changed: while recording
	// the window moves every tick; while paused or off it stays put.
	if st := p.state(on, persist, exporting); st != p.shownState {
		p.shownState = st
		p.view.invalidate()
	}
}

// state summarizes what the timeline shows.
func (p *recorderPage) state(on, persist, exporting bool) recorderState {
	rec := p.app.rec
	st := recorderState{held: rec.Len(), marks: rec.MarkCount(), rangeSecs: p.rangeSecs,
		selT: p.selT, live: p.live, on: on, persist: persist, exports: exporting}
	st.newest, _ = rec.Newest()
	st.oldest, _ = rec.Oldest()
	from, to := p.window()
	st.window.from, st.window.to = from, to
	st.window.n, st.window.first, st.window.last = rec.WindowInfo(from, to)
	if persist {
		if err := rec.DiskErr(); err != nil {
			st.diskErr = err.Error()
		}
	}
	return st
}

// releasePlot frees the plotted samples while the page is hidden.
func (p *recorderPage) releasePlot() {
	p.samples, p.times, p.cpuVals, p.memVals, p.gpuVal = nil, nil, nil, nil, nil
	p.plotWin, p.plotVer = recorderWindow{}, 0
}

// curves returns the three timeline curves for [from, to], rebuilding
// their values only when that window's samples changed. Colours come from the
// current theme on every paint.
func (p *recorderPage) curves(from, to int64) []series {
	span := recorderWindow{from: from, to: to}
	span.n, span.first, span.last = p.app.rec.WindowInfo(from, to)
	if span != p.plotWin || p.plotVer == 0 {
		p.samples = p.app.rec.AppendSamples(p.samples[:0], from, to)
		n := len(p.samples)
		p.times = growSlice(p.times, n)
		p.cpuVals, p.memVals, p.gpuVal = growSlice(p.cpuVals, n), growSlice(p.memVals, n), growSlice(p.gpuVal, n)
		for i, s := range p.samples {
			p.times[i], p.cpuVals[i], p.memVals[i] = s.T, plottedValue(s.CPU, s.CPUUnavailable), plottedValue(s.Mem, s.MemUnavailable)
			p.gpuVal[i] = s.GPU
			if s.GPUUnavailable {
				p.gpuVal[i] = math.NaN()
			}
		}
		clear(p.samples) // keep only the values; drop the process lists
		// Describe what was actually copied (a sample may have arrived since).
		span.n, span.first, span.last = n, 0, 0
		if n > 0 {
			span.first, span.last = p.times[0], p.times[n-1]
		}
		p.plotWin = span
		p.plotVer = hashWords(uint64(from), uint64(to), uint64(n), uint64(span.first), uint64(span.last), p.plotVer+1) | 1
	}
	return []series{
		// the filled curve first: it would cover the others
		{vals: p.cpuVals, times: p.times, color: T.CPU, fill: true, ver: hashWords(p.plotVer, 3)},
		{vals: p.memVals, times: p.times, color: T.Mem, ver: hashWords(p.plotVer, 1)},
		{vals: p.gpuVal, times: p.times, color: T.GPU, ver: hashWords(p.plotVer, 2)},
	}
}

func growSlice[E any](s []E, n int) []E {
	if cap(s) < n {
		return make([]E, n)
	}
	return s[:n]
}

func (p *recorderPage) export() {
	if p.exportJob.active() {
		return
	}
	dlg := walk.FileDialog{
		Title:    "Export flight recording",
		FilePath: "gotm-recording.csv",
		Filter:   "CSV files (*.csv)|*.csv",
	}
	ok, err := dlg.ShowSave(p.app.mw)
	if err != nil {
		p.app.errBox("Export", err)
		return
	}
	if !ok {
		return
	}
	path := dlg.FilePath
	if filepath.Ext(path) == "" {
		path += ".csv"
	}
	p.exportAsync(path)
}

// window is the time span drawn. Until the recording covers the chosen range,
// it shows what has been recorded (at least a minute) rather than a nearly
// empty chart with a sliver of data at its right edge.
func (p *recorderPage) window() (from, to int64) {
	to = time.Now().UnixMilli()
	if s := p.app.snap; s != nil {
		to = s.T
	}
	if !p.app.rec.Enabled() {
		if last, ok := p.app.rec.Nearest(to); ok {
			to = last.T
		}
	}
	from = to - int64(p.rangeSecs)*1000
	if oldest, ok := p.app.rec.Oldest(); ok && oldest > from {
		from = oldest
		if to-from < 60_000 {
			from = to - 60_000
		}
	}
	return from, to
}

// humanDur prints 45 s, 15 min, 1 h 30 min.
func humanDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d%time.Hour == 0:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
}

func (p *recorderPage) pick(x, y int) {
	x, y = int(float64(x)/gs), int(float64(y)/gs) // mouse is in pixels, layout in design units
	pr := p.plot
	if pr.W <= 0 || y < pr.Y-14 || y >= pr.Y+pr.H+14 {
		return
	}
	from, to := p.window()
	f := float64(x-pr.X) / float64(pr.W)
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	p.selT = from + int64(f*float64(to-from))
	p.live = false
	p.view.invalidate()
}

func (p *recorderPage) onClick(id string, _ walk.MouseButton) {
	switch id {
	case "plot":
		p.pick(p.view.mx, p.view.my)
	case "live":
		p.live, p.selT = true, 0
		p.view.invalidate()
	}
}

func (p *recorderPage) paint(cv *walk.Canvas, w, h int) {
	rec := p.app.rec
	from, to := p.window()
	on, hasSamples := rec.Enabled(), rec.Len() > 0
	var curves []series
	if hasSamples {
		curves = p.curves(from, to)
	}
	state, ink := "Recording off", T.Muted
	switch {
	case on && hasSamples:
		state, ink = "Recording on", T.Bad
	case on:
		state, ink = "Starting…", T.Bad
	case hasSamples:
		state, ink = "Paused", T.Warn
	}
	badge := rect{0, 6, textWidth(cv, state, uiSemibold(10)) + 28 + 16, 30}
	fillRound(cv, badge, rFull, T.Card)
	cardEdge(cv, badge, rFull)
	fillRound(cv, rect{12, 17, 8, 8}, 4, ink)
	drawText(cv, state, uiSemibold(10), ink, rect{28, 6, badge.W - 34, 30}, taLeft)
	switch state {
	case "Paused":
		state = "Recording paused"
	case "Starting…":
		state = "Starting recording"
	}
	p.view.addText(badge, state)

	plotY := 56
	if hasSamples {
		plotY += p.paintLegend(cv, w, badge.X+badge.W+12, from, to)
	}
	if err := rec.DiskErr(); rec.Persist() && err != nil {
		r := rect{0, plotY - 14, w, 26}
		fillRound(cv, r, rSm, T.WarnTint)
		warning := "Disk warning · Some samples are only in memory. " + err.Error()
		drawText(cv, warning, uiFont(9), T.Warn, rect{r.X + 10, r.Y, r.W - 20, r.H}, taLeft)
		p.view.addText(r, warning)
		plotY += 34
	}

	// On a short window reserve room for the selected sample and its return
	// button. The normal height leaves room for the two full detail panels.
	plotH := min(max(120, min(h/2-40, h-318)), max(30, h-plotY-148))
	pr := rect{12, plotY, w - 24, plotH}
	card := rect{pr.X - 12, pr.Y - 12, pr.W + 24, pr.H + 50}
	p.plot = rect{}
	if !hasSamples {
		card.H = max(54, h-card.Y-8)
		fillRound(cv, card, rLg, T.Card)
		cardEdge(cv, card, rLg)
		note := emptyNote{"\uE7C8", "Nothing recorded yet", "Start recording, then select any moment to see how busy this PC was and which processes were behind it."}
		if on {
			note = emptyNote{"\uE7C8", "Waiting for the first sample…", "The timeline appears in a moment."}
		}
		drawEmpty(cv.HDC(), cv.DPI(), card.wr(), note, T.Card)
		p.view.addText(card.inset(8), note.title+". "+note.hint)
		return
	}
	p.plot = pr
	fillRound(cv, card, rLg, T.Card)
	cardEdge(cv, card, rLg)

	// While scrubbing or after a paused tick the curves come from the graph
	// cache; only the markers, cursor and details below are drawn anew.
	plotSeries(cv, pr, curves, graphStyle{bg: T.Card, max: 100, timeFrom: from, timeTo: to, grid: true, lineW: 2})
	drawText(cv, "100%", uiFont(8), T.Muted, rect{pr.X + 6, pr.Y + 2, 50, 14}, taLeft)
	drawText(cv, "0", uiFont(8), T.Muted, rect{pr.X + 6, pr.Y + pr.H - 16, 30, 14}, taLeft)

	tf := "15:04"
	if to-from < 10*60_000 { // a short span needs seconds, or every label reads the same
		tf = "15:04:05"
	}
	divisions := 4
	if pr.W < 380 {
		divisions = 2
	}
	for i := 0; i <= divisions; i++ {
		t := time.UnixMilli(from + int64(i)*(to-from)/int64(divisions))
		x := pr.X + i*pr.W/divisions - 32
		align := taCenter
		if i == 0 {
			x, align = pr.X, taLeft
		} else if i == divisions {
			x, align = pr.X+pr.W-64, taRight
		}
		drawText(cv, t.Format(tf), uiFont(8), T.Muted, rect{x, pr.Y + pr.H + 6, 64, 22}, align)
	}

	// markers
	for _, m := range rec.Marks() {
		if m.T < from || m.T > to {
			continue
		}
		x := pr.X + int(timePosition(m.T, from, to)*float64(pr.W))
		fillRect(cv, rect{x, pr.Y, 1, pr.H}, T.Warn)
		labelX := min(x+4, pr.X+pr.W-70)
		drawText(cv, m.Label, uiFont(8), T.Warn, rect{labelX, pr.Y + 2, 70, 14}, taLeft)
	}

	// selection cursor
	selT := p.selT
	if p.live || selT == 0 {
		selT = to
	}
	if selT >= from && selT <= to {
		x := pr.X + int(timePosition(selT, from, to)*float64(pr.W))
		fillRect(cv, rect{x - 1, pr.Y, 2, pr.H}, T.Text)
		fillRound(cv, rect{x - 5, pr.Y - 8, 10, 10}, 5, T.Text)
	}
	plotName := "Timeline, live"
	if p.live && !on {
		plotName = "Timeline, latest"
	} else if !p.live {
		plotName = "Timeline, at " + time.UnixMilli(selT).Format("15:04:05")
	}
	s, ok := rec.Nearest(selT)
	if ok {
		plotName += fmt.Sprintf(", CPU %s, memory %s, GPU %s", readingPct(s.CPU, s.CPUUnavailable), readingPct(s.Mem, s.MemUnavailable), recordedGPUText(s))
	}
	p.view.addItem(rect{pr.X, pr.Y - 14, pr.W, pr.H + 28}, "plot", plotName, ctlSlider, false)

	// detail panel for the selected moment
	if !ok {
		return
	}
	dy := card.Y + card.H + 12
	dh := h - dy - 8
	if dh < 164 || w < 586 {
		p.paintCompactDetail(cv, s, rect{0, dy, w, dh})
		return
	}
	left := rect{0, dy, min(330, (w-12)*45/100), dh}
	rightX := left.X + left.W + 12
	right := rect{rightX, dy, w - rightX, dh}
	fillRound(cv, left, rLg, T.Card)
	cardEdge(cv, left, rLg)
	p.paintMoment(cv, s, rect{left.X + 16, left.Y + 8, left.W - 32, 28})
	y := left.Y + 44
	step := 28
	if left.H < 190 {
		step = max(20, (left.H-70)/4)
	}
	stat := func(label string, v float64, c walk.Color, unit string, missing bool) {
		if missing {
			drawText(cv, label, uiFont(10), T.Muted, rect{left.X + 16, y, 120, 22}, taLeft)
			drawText(cv, "n/a", uiSemibold(10), T.Text, rect{left.X + left.W - 70, y, 54, 22}, taRight)
			p.view.addText(rect{left.X + 16, y, left.W - 32, 22}, label+" unavailable")
			y += step
			return
		}
		drawText(cv, label, uiFont(10), T.Muted, rect{left.X + 16, y, 120, 22}, taLeft)
		progress(cv, rect{left.X + 110, y + 9, left.W - 110 - 80, 4}, v/100, c, T.Card)
		drawText(cv, fmt.Sprintf("%.0f%s", v, unit), uiSemibold(10), T.Text, rect{left.X + left.W - 70, y, 54, 22}, taRight)
		p.view.addText(rect{left.X + 16, y, left.W - 32, 22}, fmt.Sprintf("%s %.0f%s", label, v, unit))
		y += step
	}
	stat("CPU", s.CPU, T.CPU, "%", s.CPUUnavailable)
	stat("Memory", s.Mem, T.Mem, "%", s.MemUnavailable)
	stat("GPU", s.GPU, T.GPU, "%", s.GPUUnavailable)
	stat("Disk busy", s.DiskP, T.Disk, "%", s.DiskUnavailable)
	drawText(cv, "Disk "+readingRate(s.DiskBps, s.DiskRateUnavailable)+"   Network "+readingRate(s.NetBps, s.NetUnavailable), uiFont(9), T.Muted,
		rect{left.X + 16, y + 2, left.W - 32, 20}, taLeft)
	p.view.addText(rect{left.X + 16, y + 2, left.W - 32, 20}, "Disk "+readingRate(s.DiskBps, s.DiskRateUnavailable)+", network "+readingRate(s.NetBps, s.NetUnavailable))

	p.paintProcesses(cv, s.Top, right)
}

// paintLegend draws the shown span and the colour key right of x, or the key
// on a line of its own; it returns the extra height that takes.
func (p *recorderPage) paintLegend(cv *walk.Canvas, w, x int, from, to int64) (extra int) {
	keys := []struct {
		name  string
		color walk.Color
	}{{"CPU", T.CPU}, {"Memory", T.Mem}, {"GPU", T.GPU}}
	font := uiFont(9)
	const swatch, gap = 17, 14
	keyW := -gap
	for _, k := range keys {
		keyW += swatch + textWidth(cv, k.name, font) + gap
	}
	keyX, keyY := w-keyW, 6
	if keyX < x {
		keyX, keyY, extra = 0, 34, 28
	} else if room := keyX - x - gap; room >= 110 {
		span := humanDur(time.Duration(to-from)*time.Millisecond) + " shown"
		if room >= 210 && len(p.times) > 1 {
			span += fmt.Sprintf(" · avg %.1f s", float64(p.times[len(p.times)-1]-p.times[0])/1000/float64(len(p.times)-1))
		}
		r := rect{x, 6, room, 30}
		drawText(cv, span, font, T.Muted, r, taLeft)
		p.view.addText(r, span)
	}
	for _, k := range keys {
		label := textWidth(cv, k.name, font)
		fillRound(cv, rect{keyX, keyY + 13, 12, 4}, 2, k.color)
		drawText(cv, k.name, font, T.Muted, rect{keyX + swatch, keyY, label + 2, 30}, taLeft)
		keyX += swatch + label + gap
	}
	return extra
}

func (p *recorderPage) paintProcesses(cv *walk.Canvas, procs []metrics.RecProc, right rect) {
	fillRound(cv, right, rLg, T.Card)
	cardEdge(cv, right, rLg)
	title := rect{right.X + 16, right.Y + 8, right.W - 32, 24}
	drawText(cv, "Busiest processes", uiSemibold(11), T.Text, title, taLeft)
	p.view.addText(title, "Busiest processes at this sample")
	ty := right.Y + 44
	if len(procs) == 0 {
		r := rect{right.X + 16, ty, right.W - 32, 22}
		drawText(cv, "No process data for this sample", uiFont(10), T.Muted, r, taLeft)
		p.view.addText(r, "No process data for this sample")
		return
	}
	memX := right.X + right.W - 96
	cpuX, pidX := memX-60, memX-130
	showPID := right.W >= 440
	nameEnd := pidX - 6
	if !showPID {
		nameEnd = cpuX - 6
	}
	nameW := nameEnd - (right.X + 16)
	drawText(cv, "Process", uiFont(9), T.Muted, rect{right.X + 16, ty, nameW, 20}, taLeft)
	if showPID {
		drawText(cv, "PID", uiFont(9), T.Muted, rect{pidX, ty, 60, 20}, taRight)
	}
	drawText(cv, "CPU", uiFont(9), T.Muted, rect{cpuX, ty, 48, 20}, taRight)
	drawText(cv, "Memory", uiFont(9), T.Muted, rect{memX, ty, 80, 20}, taRight)
	ty += 22
	maxRows := (right.H - 70) / 24
	for i, pr := range procs {
		if i >= maxRows {
			break
		}
		c := T.Text
		if pr.CPU >= 25 {
			c = T.Warn
		}
		drawText(cv, pr.Name, uiFont(10), c, rect{right.X + 16, ty, nameW, 22}, taLeft)
		if showPID {
			drawText(cv, fmt.Sprint(pr.PID), uiFont(10), T.Muted, rect{pidX, ty, 60, 22}, taRight)
		}
		drawText(cv, readingPct(pr.CPU, pr.CPUUnavailable), uiFont(10), c, rect{cpuX, ty, 48, 22}, taRight)
		drawText(cv, fmtBytes(pr.Mem), uiFont(10), T.Muted, rect{memX, ty, 80, 22}, taRight)
		p.view.addText(rect{right.X + 16, ty, right.W - 32, 22}, fmt.Sprintf("%s, PID %d, CPU %s, memory %s", pr.Name, pr.PID, readingPct(pr.CPU, pr.CPUUnavailable), fmtBytes(pr.Mem)))
		ty += 24
	}
}

func (p *recorderPage) paintMoment(cv *walk.Canvas, s metrics.RecSample, row rect) {
	when := time.UnixMilli(s.T).Format("Mon 15:04:05")
	title := "Selected · " + when
	if p.live {
		title = "Latest · " + when
		if p.app.rec.Enabled() {
			title = "Live · " + when
		}
	} else {
		label := "Go live"
		if !p.app.rec.Enabled() {
			label = "Go to latest"
		}
		r := rect{row.X + row.W - 90, row.Y, 90, row.H}
		bg, ink := T.Tint, T.OnTint
		if highContrast {
			bg, ink = T.Bg, T.Text
		}
		if p.view.hover == "live" || p.view.down == "live" {
			bg = over(bg, ink, stateHover)
		}
		fillRound(cv, r, rFull, bg)
		if highContrast {
			strokeRound(cv, r, rFull, T.Stroke)
		}
		drawText(cv, label, uiSemibold(9), ink, r, taCenter)
		p.view.addItem(r, "live", label, ctlButton, false)
		p.view.ringRadius(rFull)
		row.W -= r.W + 8
	}
	drawText(cv, title, uiSemibold(11), T.Text, row, taLeft)
	p.view.addText(row, title)
}

func (p *recorderPage) paintCompactDetail(cv *walk.Canvas, s metrics.RecSample, panel rect) {
	if panel.H < 28 {
		return
	}
	row := rect{panel.X + 8, panel.Y, panel.W - 16, 28}
	p.paintMoment(cv, s, row)
	row.Y += 32
	row.H = 20
	if row.Y+row.H > panel.Y+panel.H {
		return
	}
	for i, v := range []string{
		"CPU " + readingPct(s.CPU, s.CPUUnavailable), "Memory " + readingPct(s.Mem, s.MemUnavailable), "GPU " + recordedGPUText(s), "Disk " + readingPct(s.DiskP, s.DiskUnavailable),
	} {
		cell := rect{row.X + i*row.W/4, row.Y, row.W / 4, row.H}
		drawText(cv, v, uiFont(10), T.Text, cell, taLeft)
		p.view.addText(cell, v)
	}
	row.Y += 24
	remaining := panel.Y + panel.H - row.Y
	if remaining >= 2*row.H+8 || len(s.Top) == 0 && remaining >= row.H {
		rates := "Disk " + readingRate(s.DiskBps, s.DiskRateUnavailable) + "   Network " + readingRate(s.NetBps, s.NetUnavailable)
		drawText(cv, rates, uiFont(9), T.Muted, row, taLeft)
		p.view.addText(row, rates)
		row.Y += 28
		remaining -= 28
	}
	if remaining >= 94 {
		p.paintProcesses(cv, s.Top, rect{panel.X, row.Y, panel.W, remaining})
	} else if len(s.Top) > 0 && remaining >= row.H {
		top := fmt.Sprintf("Busiest · %s  %s CPU", s.Top[0].Name, readingPct(s.Top[0].CPU, s.Top[0].CPUUnavailable))
		drawText(cv, top, uiFont(9), T.Muted, row, taLeft)
		p.view.addText(row, top)
	}
}

func recordedGPUText(s metrics.RecSample) string {
	if s.GPUUnavailable {
		return "n/a"
	}
	return fmt.Sprintf("%.0f%%", s.GPU)
}
