//go:build windows

package ui

import (
	"fmt"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"
	"github.com/tailscale/win"
	"gotm/internal/metrics"
	"syscall"
	"testing"
	"time"
)

func navigationTestApp(mw *walk.MainWindow) *App {
	right, e := walk.NewComposite(mw)
	if e != nil {
		panic(e)
	}
	a := &App{mw: mw, right: right, pages: make([]*pageDef, pgCount), wraps: make([]*walk.Composite, pgCount), heads: make([]*canvasView, pgCount), foots: make([]*canvasView, pgCount), side: newCanvasView(func(*walk.Canvas, int, int) {}), sensors: metrics.NewSensorHubDeferred()}
	for i := 0; i < pgCount; i++ {
		a.heads[i] = newCanvasView(func(*walk.Canvas, int, int) {})
		a.foots[i] = newCanvasView(func(*walk.Canvas, int, int) {})
	}
	a.procs = newProcsTab(a)
	a.pages[pgProcesses] = &pageDef{title: "Processes", impl: a.procs}
	a.pages[pgDrivers] = &pageDef{title: "Drivers", impl: newDriversPage(a)}
	return a
}
func TestNativeTableOpeningProfile(t *testing.T) {
	runNativeTest(t, func() {
		mw, e := walk.NewMainWindow()
		if e != nil {
			panic(e)
		}
		defer mw.Dispose()
		mw.SetFont(uiFont(10))
		a := navigationTestApp(mw)
		before := len(styledTables)
		defer func() {
			for _, tv := range styledTables[before:] {
				delete(lvCache, tv)
			}
			styledTables = styledTables[:before]
		}()
		for _, id := range []int{pgProcesses, pgDrivers} {
			start := time.Now()
			if e := a.pageWidget(id).Create(decl.NewBuilder(a.right)); e != nil {
				panic(e)
			}
			built := time.Now()
			a.pages[id].impl.init()
			t.Logf("%s native create=%s init/style=%s", a.pages[id].title, built.Sub(start), time.Since(built))
		}
	})
}

func pumpNativeUntil(t *testing.T, ready func() bool) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for !ready() {
		msg := &pumpMsg
		if win.PeekMessage(msg, 0, 0, 0, win.PM_REMOVE) {
			win.TranslateMessage(msg)
			win.DispatchMessage(msg)
		} else {
			time.Sleep(time.Millisecond)
		}
		if time.Now().After(until) {
			t.Fatal("native navigation did not complete")
		}
	}
}
func TestNativeTableNavigationYieldsToMessages(t *testing.T) {
	runNativeTest(t, func() {
		mw, e := walk.NewMainWindow()
		if e != nil {
			panic(e)
		}
		defer mw.Dispose()
		mw.SetFont(uiFont(10))
		a := navigationTestApp(mw)
		a.snap = &metrics.Snapshot{Procs: make([]metrics.Proc, 2000)}
		for i := range a.snap.Procs {
			a.snap.Procs[i] = metrics.Proc{PID: uint32(i + 10), Name: "worker.exe", CPU: float64(i % 100)}
		}
		before := len(styledTables)
		defer func() {
			for _, tv := range styledTables[before:] {
				delete(lvCache, tv)
			}
			styledTables = styledTables[:before]
		}()
		const probe = win.WM_APP + 97
		h := win.HWND(mw.Handle())
		var prev uintptr
		during := 0
		callback := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
			if msg == probe {
				if a.opening != nil && a.wraps[pgProcesses] != nil && !a.pages[pgProcesses].initialized {
					during++
				}
				return 0
			}
			return win.CallWindowProc(prev, win.HWND(hwnd), uint32(msg), wp, lp)
		})
		prev = win.SetWindowLongPtr(h, win.GWLP_WNDPROC, callback)
		defer win.SetWindowLongPtr(h, win.GWLP_WNDPROC, prev)
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
					win.PostMessage(h, probe, 0, 0)
				}
			}
		}()
		start := time.Now()
		a.navigate(pgProcesses)
		build := a.opening
		if build == nil || a.wraps[pgProcesses] != nil {
			t.Fatal("navigation constructed native controls synchronously")
		}
		pumpNativeUntil(t, func() bool { return a.opening == nil })
		if !a.pages[pgProcesses].initialized || a.procs.tv.Columns().Len() != len(a.procs.model.cols) {
			t.Fatal("staged table incomplete")
		}
		if during == 0 {
			t.Fatal("native window messages were not dispatched between table creation stages")
		}
		t.Logf("staged Processes total=%s longest callback=%s callbacks=%d dispatched probes=%d", time.Since(start), build.maxSlice, build.slices, during)
		checkStepIsolation(t, build)
		if len(a.procs.model.rows) != 2000 {
			t.Errorf("first rows not built: %d", len(a.procs.model.rows))
		}
	})
}

// checkStepIsolation verifies that the large construction steps each ran in a
// timer callback of their own, in order, and logs every step's duration.
func checkStepIsolation(t *testing.T, b *pageConstruction) {
	t.Helper()
	perSlice := map[int]int{}
	for _, s := range b.timings {
		perSlice[s.slice]++
	}
	var order []string
	for _, s := range b.timings {
		if s.took > time.Millisecond {
			t.Logf("  step %-28s %8s (callback %d)", s.name, s.took, s.slice)
		}
		switch s.name {
		case "declarative.TableView", "init", "rows", "show", "focus":
			order = append(order, s.name)
			if perSlice[s.slice] != 1 {
				t.Errorf("step %s shared callback %d with %d other steps", s.name, s.slice, perSlice[s.slice]-1)
			}
		}
	}
	want := []string{"declarative.TableView", "init", "rows", "show", "focus"}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Errorf("isolated steps ran as %v, want %v", order, want)
	}
}

func TestNativeNavigationCancelsPartialTable(t *testing.T) {
	runNativeTest(t, func() {
		mw, e := walk.NewMainWindow()
		if e != nil {
			panic(e)
		}
		defer mw.Dispose()
		a := navigationTestApp(mw)
		before := len(styledTables)
		defer func() {
			for _, tv := range styledTables[before:] {
				delete(lvCache, tv)
			}
			styledTables = styledTables[:before]
		}()
		home := &lazyTestPage{app: a, id: pgPerformance}
		a.pages[pgPerformance] = &pageDef{title: "Performance", impl: home}
		if e := a.ensurePage(pgPerformance); e != nil {
			panic(e)
		}
		a.navigate(pgProcesses)
		pumpNativeUntil(t, func() bool { return a.procs.tv != nil })
		if a.pages[pgProcesses].initialized {
			t.Fatal("fixture did not pause during native table construction")
		}
		partial, table := a.wraps[pgProcesses], a.procs.tv
		// Settings and palette changes can arrive while native columns are partial.
		a.cfg.Columns = []string{"cpu", "gpu"}
		a.procs.applyColumns()
		old := T
		defer func() { T = old }()
		T.Bg = walk.RGB(248, 248, 248)
		a.navigate(pgPerformance)
		if a.opening != nil || a.wraps[pgProcesses] != nil || !partial.IsDisposed() || !table.IsDisposed() || a.procs.tv != nil || a.procs.filter != nil {
			t.Fatal("abandoned native page retained assigned controls")
		}
		if _, ok := pageBuilders[win.HWND(mw.Handle())]; ok {
			t.Fatal("abandoned builder retained")
		}
		a.navigate(pgProcesses)
		pumpNativeUntil(t, func() bool { return a.opening == nil })
		if a.procs.tv == nil || a.procs.tv == table || !a.procs.model.ready || a.procs.tv.Columns().Len() != len(a.procs.model.cols) {
			t.Fatal("reopened table incomplete")
		}
		for i, c := range a.procs.model.cols {
			want := c.key == "name" || c.key == "cpu" || c.key == "gpu"
			if a.procs.tv.Columns().At(i).Visible() != want {
				t.Fatalf("column %s lost pending setting", c.key)
			}
		}
		if bg, ok := a.procs.root.Background().(*walk.SolidColorBrush); !ok || bg.Color() != T.Bg {
			t.Fatal("reopened page lost current theme")
		}
	})
}
func TestDirectTableStartupBuildsShellBeforeTable(t *testing.T) {
	runNativeTest(t, func() {
		mw, e := walk.NewMainWindow()
		if e != nil {
			panic(e)
		}
		defer mw.Dispose()
		a := navigationTestApp(mw)
		if e := a.initialPageWidget(pgProcesses).Create(decl.NewBuilder(a.right)); e != nil {
			panic(e)
		}
		if a.procs.tv != nil || a.wraps[pgProcesses] != nil || a.loading.cw == nil {
			t.Fatal("direct table startup constructed more than shell")
		}
		// Shortcut dispatch must be harmless until the target controls exist.
		a.focusSearch()
		a.focusPage()
		a.copyRows()
		a.navigate(pgProcesses)
		if a.procs.tv != nil || a.pages[pgProcesses].initialized {
			t.Fatal("direct table launch blocked on native controls")
		}
		a.cancelPageBuild()
	})
}

// Both ends of a connection matter equally: their columns share the spare
// width, and the process that owns it stays in view in a 1000 pixel window.
func TestConnectionEndpointsShareTheWidth(t *testing.T) {
	runNativeTest(t, func() {
		mw, e := walk.NewMainWindow()
		if e != nil {
			panic(e)
		}
		defer mw.Dispose()
		if e = mw.SetLayout(walk.NewVBoxLayout()); e != nil {
			panic(e)
		}
		a := navigationTestApp(mw)
		p := newConnsPage(a)
		before := len(styledTables)
		defer func() {
			for _, tv := range styledTables[before:] {
				delete(lvCache, tv)
			}
			styledTables = styledTables[:before]
		}()
		a.pages[pgConnections] = &pageDef{title: "Connections", impl: p}
		if e = a.pageWidget(pgConnections).Create(decl.NewBuilder(a.right)); e != nil {
			panic(e)
		}
		p.init()
		win.ShowWindow(mw.Handle(), win.SW_SHOWNOACTIVATE)
		dpi := p.tv.DPI()
		for _, width := range []int{724, 1000, 1500} {
			win.SetWindowPos(p.tv.Handle(), 0, 0, 0, int32(width*dpi/96), int32(300*dpi/96), win.SWP_NOZORDER|win.SWP_NOACTIVATE)
			fillLastColumn(p.tv)
			shown := false
			for _, lv := range listViews(p.tv) {
				if !win.IsWindowVisible(lv) || win.SendMessage(lv, win.LVM_GETCOLUMNWIDTH, 1, 0) == 0 {
					continue // the unused half for frozen columns
				}
				shown = true
				var w [7]int
				total := 0
				for i := range w {
					w[i] = int(win.SendMessage(lv, win.LVM_GETCOLUMNWIDTH, uintptr(i), 0))
					total += w[i]
				}
				if w[1] != w[2] || total > width*dpi/96 || total < width*dpi/96-40*dpi/96 {
					t.Errorf("table of %d: columns %v add up to %d of %d", width, w, total, width*dpi/96)
				}
			}
			if !shown {
				t.Errorf("no visible list view to measure") // no Fatal: the native goroutine is shared
			}
		}
	})
}
