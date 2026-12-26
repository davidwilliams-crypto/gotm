//go:build windows

package ui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/walk"
	"golang.org/x/sys/windows"

	"gotm/internal/config"
	"gotm/internal/metrics"
)

func TestActivationTimeoutDoesNotReuseReply(t *testing.T) {
	ownInstanceNamespace(t)
	old := activationWait
	activationWait = 20 * time.Millisecond
	defer func() { activationWait = old }()
	stale, err := windows.CreateEvent(nil, 1, 1, replyName(1))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(stale) }()
	if !GuardSingleInstance() {
		t.Fatal("failed primary")
	}
	if primary, recovery := ClaimLaunch(pgProcesses); primary || !recovery {
		t.Fatal("unresponsive primary should open recovery")
	}
}

func TestActivationSelectsProcessesBeforeReply(t *testing.T) {
	ownInstanceNamespace(t)
	runNativeTest(t, func() {
		mw, err := walk.NewMainWindow()
		if err != nil {
			panic(err)
		}
		defer mw.Dispose()
		a := navigationTestApp(mw)
		a.pages[0] = &pageDef{impl: &lazyTestPage{app: a}}
		a.navigate(0)
		pumpNativeUntil(t, func() bool { return a.opening == nil })
		ev, err := windows.CreateEvent(nil, 0, 0, replyName(501))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = windows.CloseHandle(ev) }()
		show := func() bool { return true }
		a.routeLaunch(501, pgProcesses+1, show)
		if result, _ := windows.WaitForSingleObject(ev, 0); result == windows.WAIT_OBJECT_0 {
			t.Fatal("ack before construction")
		}
		pumpNativeUntil(t, func() bool { return a.opening == nil })
		a.routeLaunch(501, pgProcesses+1, show)
		if result, err := windows.WaitForSingleObject(ev, 0); err != nil || result != windows.WAIT_OBJECT_0 || a.cur != pgProcesses {
			t.Fatalf("activation failed %d %v", result, err)
		}
	})
}

func TestAlertContinuityAcrossCoalescing(t *testing.T) {
	a, _ := windowlessApp()
	a.cfg.RefreshMs = 5000
	a.cfg.Alerts = []config.Alert{{Metric: "cpu", Above: 90, ForSeconds: 5, Enabled: true}}
	a.checkAlerts(&metrics.Snapshot{T: 10000, CPU: 97})
	a.updates.offer(&snapshotUpdate{snap: &metrics.Snapshot{T: 14000, CPU: 2}})
	a.updates.offer(&snapshotUpdate{snap: &metrics.Snapshot{T: 15000, CPU: 96}})
	u := a.updates.take()
	a.presentUpdate(u)
	if a.alertText != "" || a.alertSince[0] != 15000 {
		t.Fatal("coalesced low reading ignored")
	}
	a.checkAlerts(&metrics.Snapshot{T: 20000, CPU: 96})
	if a.alertText == "" {
		t.Fatal("continuous readings did not alert")
	}
	a.checkAlerts(&metrics.Snapshot{T: 25000, CPU: 96, Missing: metrics.Missing{CPUUnavailable: true}})
	if a.alertText != "" {
		t.Fatal("missing reading did not clear alert")
	}
	a.checkAlerts(&metrics.Snapshot{T: 30000, CPU: 96})
	a.checkAlerts(&metrics.Snapshot{T: 60000, CPU: 96})
	if a.alertText != "" {
		t.Fatal("alert bridged long gap")
	}
	h := &metrics.HistPoint{Missing: metrics.Missing{CPUUnavailable: true, MemUnavailable: true, DiskRateUnavailable: true, NetUnavailable: true}}
	for _, v := range []float64{histCPU(h), histMem(h), histDiskR(h), histDiskW(h), histNetRx(h), histNetTx(h)} {
		if !math.IsNaN(v) {
			t.Fatal("missing sample was plotted")
		}
	}
}

func TestNewTaskArgumentsAndWindowControls(t *testing.T) {
	file, args, err := splitTask("\"C:\\Program Files\\app.exe\" \"some path\" \"\"")
	if err != nil || file != "C:\\Program Files\\app.exe" || args != "\"some path\" \"\"" {
		t.Fatalf("%s %s %v", file, args, err)
	}
	if _, _, err = splitTask(" "); err == nil {
		t.Fatal("empty task")
	}
	a := &App{snap: &metrics.Snapshot{T: 1}}
	p := newProcsTab(a)
	p.bFreeze = newButton("Freeze", "", 90, nil)
	p.toggleFreeze()
	a.snap = &metrics.Snapshot{T: 2}
	if p.snapshot().T != 1 {
		t.Fatal("freeze advanced")
	}
	p.toggleFreeze()
	if p.snapshot().T != 2 {
		t.Fatal("unfreeze stale")
	}
}

func TestServiceCapabilities(t *testing.T) {
	for _, tc := range []struct {
		s                    metrics.Service
		start, stop, restart bool
	}{
		{metrics.Service{State: "Stopped", StartType: "Disabled"}, false, false, false},
		{metrics.Service{State: "Stopped", StartType: "Manual"}, true, false, false},
		{metrics.Service{State: "Running", StartType: "Automatic"}, false, false, false},
		{metrics.Service{State: "Running", StartType: "Disabled", CanStop: true}, false, true, false},
		{metrics.Service{State: "Running", StartType: "Automatic", CanStop: true}, false, true, true},
	} {
		if serviceCan(tc.s, "start") != tc.start || serviceCan(tc.s, "stop") != tc.stop || serviceCan(tc.s, "restart") != tc.restart {
			t.Fatal(tc)
		}
	}
}

func TestUsersAreSeparatedBySession(t *testing.T) {
	sums := usageBySession([]metrics.Proc{{PID: 0, CPU: 99}, {PID: 7, Session: 1, CPU: 12, Network: 45}, {PID: 8, Session: 2, CPU: 7, Mem: 8000, NetworkUnavailable: true}})
	if len(sums) != 2 || sums[1].cpu != 12 || sums[1].net != 45 || sums[2].netOK || sums[2].mem != 8000 {
		t.Fatal(sums)
	}
}

func TestReplacementPagesOpenAndRefresh(t *testing.T) {
	path := t.TempDir()
	runNativeTest(t, func() {
		mw, err := walk.NewMainWindow()
		if err != nil {
			panic(err)
		}
		defer mw.Dispose()
		a := navigationTestApp(mw)
		a.snap = &metrics.Snapshot{T: time.Now().UnixMilli(), Procs: []metrics.Proc{{PID: 80, Start: 123, Name: "testing.exe", Session: 1, Hung: true, NetworkUnavailable: true}}}
		a.history = metrics.NewAppHistory(path+"/usage.json", false)
		defer a.history.Close()
		a.history.Add(a.snap)
		users, usage, diagnostics := newUsersTab(a), newHistoryTab(a), newDiagnosticsTab(a)
		// Use deterministic fixtures for the background WTS/event queries.
		users.busy, diagnostics.busy = true, true
		users.sessions = []metrics.UserSession{{ID: 1, User: "Fixture"}}
		a.pages[pgUsers] = &pageDef{impl: users}
		a.pages[pgHistory] = &pageDef{impl: usage}
		a.pages[pgDiagnostics] = &pageDef{impl: diagnostics}
		for _, g := range []*gridPage{users.gridPage, usage.gridPage, diagnostics.gridPage} {
			a.navigate(g.id)
			pumpNativeUntil(t, func() bool { return a.opening == nil })
			if a.cur != g.id || len(g.model.rows) != 1 {
				t.Errorf("page %d, got %v", g.id, g.model.rows)
			}
		}
		a.navigate(pgUsers)
		if err := users.tv.SetCurrentIndex(0); err != nil {
			t.Error(err)
			return
		}
		users.tasks()
		pumpNativeUntil(t, func() bool { return a.opening == nil })
		if a.cur != pgProcesses || a.procs.sessionFilter != "1" || len(a.procs.model.rows) != 1 {
			t.Error("session drill-down failed")
		}
	})
}

func TestIndependentRecoveryControls(t *testing.T) {
	runNativeTest(t, func() {
		mw, list, err := createRecovery()
		if err != nil {
			t.Error(err)
			return
		}
		defer mw.Dispose()
		if list.CurrentIndex() != -1 {
			t.Error("recovery preselected a task")
		}
		if items, ok := list.Model().([]string); !ok || len(items) == 0 {
			t.Error("no task list")
		}
		if !pinWindow(mw, true) || !pinWindow(mw, false) {
			t.Error("could not toggle topmost")
		}
	})
}

func TestGroupedTargetChoices(t *testing.T) {
	a := metrics.Proc{PID: 112, Start: 24, Name: "helper.exe", Path: "one", Session: 1, User: "Alice"}
	b := metrics.Proc{PID: 113, Start: 28, Name: "helper.exe", Path: "two", Session: 2, User: "Bob"}
	protected := metrics.Proc{PID: 4, Start: 1234, Name: "System"}
	stale := metrics.TargetOf(b)
	stale.Start--
	snap := &metrics.Snapshot{Procs: []metrics.Proc{a, b, protected}}
	choices, lines := targetChoices(snap, []metrics.Target{metrics.TargetOf(a), metrics.TargetOf(protected), stale, metrics.TargetOf(b)})
	if len(choices) != 2 || choices[1] != metrics.TargetOf(b) || len(lines) != 2 || !strings.Contains(lines[0], "Alice") || !strings.Contains(lines[1], "session 2") || !strings.Contains(lines[1], "two") {
		t.Fatalf("unexpected targets %v %v", choices, lines)
	}
}
