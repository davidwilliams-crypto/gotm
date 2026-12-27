//go:build windows

package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tailscale/walk"
	decl "github.com/tailscale/walk/declarative"

	"gotm/internal/metrics"
)

// Session rows are keyed by WTS session ID, including disconnected sessions
// and accounts that have more than one interactive login.
type usersTab struct {
	*gridPage
	sessions []metrics.UserSession
	last     time.Time
	busy     bool
}

func newUsersTab(a *App) *usersTab {
	g := newGridPage(a, pgUsers, []decl.TableViewColumn{
		col("User", 200), colR("Session", 80), col("State", 115), colR("Tasks", 72), colR("CPU", 76), colR("Memory", 105), colR("Network", 110), col("Station", 110), col("Client", 140),
	})
	t := &usersTab{gridPage: g}
	g.model.keyCol = 1
	g.filterPlaceholder = "Search users or sessions"
	g.onFilter = t.apply
	g.activate = t.tasks
	g.left = []*button{newButton("Show processes", "\uE9F5", t.tasks), newButton("Refresh", "\uE72C", t.reload)}
	return t
}

func (t *usersTab) tasks() {
	row := t.model.selectedRow()
	if len(row) < 2 {
		return
	}
	t.app.procs.showSession(row[1])
	t.app.navigate(pgProcesses)
}

func (t *usersTab) shown() { t.syncPaint(); t.reload() }
func (t *usersTab) reload() {
	if t.busy {
		return
	}
	t.busy = true
	t.last = time.Now()
	go func() {
		sessions := metrics.ReadSessions()
		walk.App().Synchronize(func() {
			if t.app.ioClosing.Load() {
				return
			}
			t.busy = false
			t.sessions = sessions
			t.apply()
		})
	}()
}

func (t *usersTab) tick(*metrics.Snapshot) {
	if time.Since(t.last) > 5*time.Second {
		t.reload()
	}
	t.apply()
}

type sessionUsage struct {
	tasks        int
	cpu, net     float64
	mem          uint64
	cpuOK, netOK bool
}

func usageBySession(procs []metrics.Proc) map[uint32]sessionUsage {
	sums := make(map[uint32]sessionUsage)
	for _, p := range procs {
		if p.PID == 0 {
			continue
		}
		v := sums[p.Session]
		v.tasks++
		v.mem += p.Mem
		if !p.CPUUnavailable {
			v.cpu += p.CPU
			v.cpuOK = true
		}
		if !p.NetworkUnavailable {
			v.net += p.Network
			v.netOK = true
		}
		sums[p.Session] = v
	}
	return sums
}

func (t *usersTab) apply() {
	q, s := t.filterText(), t.app.snap
	var usage map[uint32]sessionUsage
	if s != nil && !s.ProcessesUnavailable {
		usage = usageBySession(s.Procs)
	}
	var rows [][]string
	for _, u := range t.sessions {
		id := fmt.Sprint(u.ID)
		if !matchesAny(q, id, u.User, u.State, u.Station, u.Client) {
			continue
		}
		v := usage[u.ID]
		count, mem := "n/a", "n/a"
		if usage != nil {
			count, mem = fmt.Sprint(v.tasks), fmtBytes(v.mem)
		}
		rows = append(rows, []string{u.User, id, u.State, count, readingPct(v.cpu, !v.cpuOK), mem, readingRate(v.net, !v.netOK), u.Station, u.Client})
	}
	if !t.model.update(rows) {
		t.model.set(rows)
	}
	status := fmt.Sprintf("%d sessions · Double-click a session to see its processes", len(rows))
	if t.sessions == nil {
		status = "Windows sessions unavailable"
		if t.busy {
			status = "Reading sessions…"
		}
	}
	t.setResultStatus(status)
}

type historyTab struct {
	*gridPage
	persist *button
	period  *button
	days    int
	last    time.Time
}

func newHistoryTab(a *App) *historyTab {
	g := newGridPage(a, pgHistory, []decl.TableViewColumn{
		col("Application", 230), colR("CPU seconds", 125), colR("I/O", 115), colR("Network", 115), colR("Read", 108), colR("Written", 108), colR("Peak memory", 132), col("Last seen", 164), col("Image path", 510),
	})
	t := &historyTab{gridPage: g, days: 30}
	g.model.keyCol = 9
	g.model.sortCol, g.model.sortDesc = 1, true
	g.filterPlaceholder = "Search app history"
	g.onFilter = t.reload
	t.persist = newButton("Save history", "\uE74E", func() {
		if !a.cfg.HistoryDisk && !a.confirm("Save app history", "Save application names, executable paths and observed usage totals for up to 30 days in your gotm settings folder?") {
			return
		}
		a.saveConfig(func(c *configT) { c.HistoryDisk = !c.HistoryDisk })
	})
	t.persist.toggle = true
	t.persist.tip = "Keep up to 30 days of totals on this PC"
	t.persist.active = a.cfg.HistoryDisk
	t.period = newButton("Last 30 days", "\uE70D", func() {
		var items []menuItem
		for _, option := range []struct {
			days  int
			label string
		}{{1, "Today (UTC)"}, {7, "Last 7 days"}, {30, "Last 30 days"}} {
			items = append(items, menuItem{text: option.label, checked: t.days == option.days, do: func() {
				t.days = option.days
				t.period.setText(option.label)
				t.reload()
			}})
		}
		popupMenu(t.period.v.cw, items)
	})
	t.period.alone = "\uE787"
	t.period.glyphRight, t.period.also, t.period.tip = true, []string{"Last 30 days", "Last 7 days", "Today (UTC)"}, "Choose the period to add up"
	g.left = []*button{t.period, t.persist, newButton("Clear history", "\uE74D", func() {
		if a.confirm("Clear app history", "Remove all collected application totals, including saved history?") {
			a.history.Reset()
			t.reload()
		}
	})}
	return t
}

func (t *historyTab) shown() { t.syncPaint(); t.reload() }
func (t *historyTab) tick(*metrics.Snapshot) {
	if time.Since(t.last) >= time.Second {
		t.reload()
	}
}

func (t *historyTab) reload() {
	t.last = time.Now()
	if t.app.history == nil {
		return
	}
	t.persist.set(true, t.app.cfg.HistoryDisk)
	sums, err := t.app.history.TotalsSince(time.Now().UTC().AddDate(0, 0, 1-t.days))
	slices.SortFunc(sums, func(a, b metrics.AppUsage) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Path, b.Path))
	})
	q := t.filterText()
	var rows [][]string
	for _, v := range sums {
		if !matchesAny(q, v.Name, v.Path) {
			continue
		}
		cpu, io, net := "n/a", "n/a", "n/a"
		if v.HasCPU {
			cpu = fmt.Sprintf("%.2f", float64(v.CPU)/1e7)
		}
		if v.HasIO {
			io = fmtBytes(v.IO)
		}
		if v.HasNetwork {
			net = fmtBytes(v.Network)
		}
		read, written, peak, seen := "n/a", "n/a", "n/a", "n/a"
		// Older files contain only combined I/O. Never present the
		// missing split as a measured zero.
		if v.HasIO && v.Read+v.Write == v.IO && v.LastSeen != 0 {
			read, written = fmtBytes(v.Read), fmtBytes(v.Write)
		}
		if v.LastSeen != 0 {
			peak = fmtBytes(v.PeakWorkingSet)
			seen = time.UnixMilli(v.LastSeen).Local().Format("2006-01-02 15:04:05")
		}
		rows = append(rows, []string{v.Name, cpu, io, net, read, written, peak, seen, v.Path, v.Path + "|" + v.Name})
	}
	if !t.model.update(rows) {
		t.model.set(rows)
	}
	status := "Observed while gotm runs · Saving off · Unavailable intervals excluded"
	if t.app.cfg.HistoryDisk {
		status = "Observed while gotm runs · Saving on · Unavailable intervals excluded"
	}
	if err != nil {
		status = "History · " + err.Error()
	}
	t.setResultStatus(status)
}

type diagnosticsTab struct {
	*gridPage
	failures []metrics.AppFailure
	err      error
	busy     bool
	last     time.Time
	bWait    *button
}

func newDiagnosticsTab(a *App) *diagnosticsTab {
	g := newGridPage(a, pgDiagnostics, []decl.TableViewColumn{
		col("When", 165), col("Status", 130), col("Application", 210), col("Faulting module", 180), col("Exception", 112), col("Image path", 460),
	})
	t := &diagnosticsTab{gridPage: g}
	g.model.keyCol = 6
	g.onFilter = t.apply
	g.filterPlaceholder = "Search hangs, crashes or modules"
	g.activate = t.inspect
	g.context = []decl.MenuItem{decl.Action{Text: "Analyze wait chain…", OnTriggered: t.inspect}}
	t.bWait = newButton("Analyze wait chain", "\uE9D9", t.inspect)
	t.bWait.enabled, t.bWait.tip = false, "Show what an app that is not responding is waiting for"
	g.onSelect = t.syncButtons
	g.left = []*button{newButton("Refresh", "\uE72C", t.reload), t.bWait}
	return t
}

// syncButtons offers the wait chain only for a program that hangs right now.
func (t *diagnosticsTab) syncButtons() {
	row := t.model.selectedRow()
	t.bWait.set(len(row) > 6 && row[0] == "Now", false)
}

func (t *diagnosticsTab) shown() { t.syncPaint(); t.reload() }
func (t *diagnosticsTab) tick(*metrics.Snapshot) {
	if time.Since(t.last) > 30*time.Second {
		t.reload()
	}
	t.apply()
}

func (t *diagnosticsTab) reload() {
	if t.busy {
		return
	}
	t.busy = true
	t.last = time.Now()
	go func() {
		events, err := metrics.ReadFailures()
		walk.App().Synchronize(func() {
			if t.app.ioClosing.Load() {
				return
			}
			t.failures, t.err, t.busy = events, err, false
			t.apply()
		})
	}()
}

func (t *diagnosticsTab) apply() {
	q := t.filterText()
	var rows [][]string
	if s := t.app.snap; s != nil {
		for _, p := range s.Procs {
			if !p.Hung {
				continue
			}
			row := []string{"Now", "Not responding", fmt.Sprintf("%s (%d)", p.Name, p.PID), "", "", p.Path, fmt.Sprintf("%d-%d", p.PID, p.Start)}
			if matchesAny(q, row...) {
				rows = append(rows, row)
			}
		}
	}
	for i, e := range t.failures {
		row := []string{e.When, e.Kind, e.Name, e.Module, exceptionCode(e.Code), plainPath(e.Path), fmt.Sprintf("%s-%d", e.When, i)}
		if matchesAny(q, row[:6]...) {
			rows = append(rows, row)
		}
	}
	if !t.model.update(rows) {
		t.model.set(rows)
	}
	t.syncButtons()
	status := "Visible windows on this desktop · Latest 100 application errors and hangs"
	if t.busy {
		status = "Reading Windows Application log…"
	} else if t.err != nil {
		status = "Windows Application log · " + t.err.Error()
	}
	t.setResultStatus(status)
}

// exceptionCode writes a code from the event log, "c0000409", the usual way.
func exceptionCode(s string) string {
	if n, err := strconv.ParseUint(s, 16, 32); err == nil {
		return fmt.Sprintf("0x%08X", n)
	}
	return s
}

// plainPath drops the prefix by which some programs ask for a literal path.
func plainPath(s string) string { return strings.TrimPrefix(s, `\\?\`) }
