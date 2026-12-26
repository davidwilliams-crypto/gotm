//go:build windows

package metrics

import (
	"context"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestBaselineAndMissingCounters(t *testing.T) {
	s := NewSampler(5000, 60)
	s.tick(false)
	ch, cancel := s.Subscribe()
	defer cancel()
	var init *Snapshot
	select {
	case init = <-ch:
	default:
		t.Fatal("late subscription did not get the baseline")
	}
	if init == nil || !init.Pending || !init.CPUUnavailable || len(init.Procs) == 0 || len(s.History()) != 0 {
		t.Fatal("missing identity snapshot or baseline recorded as history")
	}
	for _, p := range init.Procs {
		if !p.CPUUnavailable || !p.IOUnavailable {
			t.Fatal("rate without baseline")
		}
	}
	r := NewRecorder(time.Hour, time.Second, t.TempDir())
	defer func() { _ = r.Close(context.Background()) }()
	r.SetEnabled(true)
	r.Add(init)
	if r.Len() != 0 {
		t.Fatal("recorded baseline")
	}
	s.tick(true)
	snap := <-ch
	if snap.Pending || !snap.DiskUnavailable || !snap.DiskRateUnavailable || !snap.NetUnavailable || !s.History()[0].NetUnavailable {
		t.Fatal("unavailable PDH readings became zero")
	}
	snap.CPUUnavailable, snap.MemUnavailable = true, true
	r.Add(snap)
	path := filepath.Join(t.TempDir(), "values.csv")
	if err := r.ExportCSV(path, 0, snap.T+1); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("export: %v %d rows", err, len(rows))
	}
	for i := 1; i <= 6; i++ {
		if rows[1][i] != "" {
			t.Fatalf("missing column %d displayed %q", i, rows[1][i])
		}
	}
}

func TestRefreshAtSlowInterval(t *testing.T) {
	s := NewSampler(5000, 60)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan bool, 2)
	go s.loop(ctx, func(publish bool) { ready <- publish })
	if <-ready {
		t.Fatal("missing baseline")
	}
	s.Refresh()
	select {
	case v := <-ready:
		if !v {
			t.Fatal("wanted new readings")
		}
	case <-time.After(time.Second):
		t.Fatal("F5 waited a full interval")
	}
}

func TestGroupedIdentityAndUnavailable(t *testing.T) {
	a := Proc{PID: 64, PPID: 21, Start: 20, Name: "helper.exe", Session: 1, User: "A", Path: "first", GPUEngine: "adapter"}
	b := Proc{PID: 65, Start: 30, Name: "Helper.exe", Session: 2, User: "B", Path: "second", Hung: true, NetworkUnavailable: true}
	v := View{Layout: LayoutGroup}
	single := BuildRows([]Proc{a}, v)[0]
	if single.Start != 20 || single.PPID != 21 || single.GPUEngine != "adapter" {
		t.Fatal("lost single-process identity")
	}
	r := BuildRows([]Proc{a, b}, v)[0]
	if !r.MixedPath || r.Path != "" || r.User != "Mixed" || !r.MixedSession || !r.Hung || !r.NetworkUnavailable || r.GPUEngine != "" || r.Start != 0 {
		t.Fatalf("mixed group: %+v", r)
	}
	targets := r.Targets()
	if len(targets) != 2 || targets[0].Start != 20 || targets[1].Start != 30 {
		t.Fatalf("targets %+v", targets)
	}
}

func TestNetworkTraceLayoutAndTraffic(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("amd64 trace")
	}
	var p traceProperties
	var r traceRecord
	var l traceLog
	if unsafe.Offsetof(p.Name) != 120 || unsafe.Offsetof(p.NameOffset) != 116 || unsafe.Offsetof(l.Mode) != 28 || unsafe.Offsetof(l.Callback) != 424 || unsafe.Sizeof(l) != 448 || unsafe.Offsetof(r.Length) != 86 || unsafe.Offsetof(r.Data) != 96 || unsafe.Sizeof(r) != 112 {
		t.Fatal("Windows trace ABI mismatch")
	}
	data := []byte{42, 0, 0, 0, 0, 4, 0, 0}
	for _, id := range []uint16{10, 11, 26, 27, 42, 43, 58, 59} {
		pid, n, ok := decodeTraffic(id, 0, data)
		if !ok || pid != 42 || n != 1024 {
			t.Fatalf("invalid traffic on ID %d", id)
		}
	}
	for _, bad := range []traceRecord{{ID: 12, Length: 8}, {ID: 11, Length: 7}, {ID: 11, Version: 1, Length: 8}} {
		if _, _, ok := decodeTraffic(bad.ID, bad.Version, data[:bad.Length]); ok {
			t.Fatal("unsupported event")
		}
	}
	m := &networkMeter{counts: map[uint32]networkBytes{}}
	const key = 0xa17e
	networkSessions.Store(uintptr(key), m)
	defer networkSessions.Delete(uintptr(key))
	rec := traceRecord{Timestamp: 116444736001000000, Provider: networkProvider, Context: key, Data: &data[0], Length: 8, ID: 10}
	receiveNetworkEvent(&rec)
	rec.ID = 59
	receiveNetworkEvent(&rec)
	procs := []Proc{{PID: 42, Start: 90, NetworkUnavailable: true}, {PID: 42, Start: 110, NetworkUnavailable: true}}
	applyNetworkCounts(procs, m.counts, 2)
	if procs[0].Network != 1024 || procs[0].NetworkUnavailable || !procs[1].NetworkUnavailable {
		t.Fatal("rate or PID reuse failure")
	}
}

func TestNetworkTracePermissionOrShutdown(t *testing.T) {
	s := NewSampler(1000, 60)
	err := s.StartNetwork()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
		if s.network != nil {
			t.Fatal("left an unauthorized consumer running")
		}
		t.Log("Windows denied ETW control, per-process rate unavailable")
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	s.StopNetwork()
	select {
	case <-s.network.done:
	case <-time.After(2 * time.Second):
		t.Fatal("consumer did not close")
	}
}

func TestAppUsagePersistenceAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	now := time.Now().UnixMilli()
	snap := &Snapshot{T: now, Procs: []Proc{{PID: 1, Path: "one", Name: "a", CPUTimeDelta: 100, IOBytesDelta: 4, NetworkBytes: 500}, {PID: 2, Path: "ONE", Name: "a", CPUTimeDelta: 10, IOBytesDelta: 2, NetworkBytes: 60}}}
	h := NewAppHistory(path, false)
	h.Add(snap)
	h.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("history saved without opt-in %v", err)
	}
	h = NewAppHistory(path, true)
	h.Add(&Snapshot{T: now - 31*86400000, Procs: []Proc{{PID: 75, Name: "expired"}}})
	h.Add(snap)
	h.Add(&Snapshot{T: now + 1})
	h.Close()
	h = NewAppHistory(path, true)
	h.Close()
	totals, err := h.Totals()
	if err != nil || len(totals) != 1 || totals[0].CPU != 110 || totals[0].Network != 560 || totals[0].IO != 6 {
		t.Fatalf("usage %v %v", totals, err)
	}
	h = NewAppHistory(path, false)
	h.Reset()
	h.Close()
	h = NewAppHistory(path, true)
	h.Close()
	if totals, err = h.Totals(); err != nil || len(totals) != 0 {
		t.Fatalf("saved data after reset %v %v", totals, err)
	}
}

func TestWindowsFailureAndStartupImpact(t *testing.T) {
	var e appEvent
	err := xml.Unmarshal([]byte("<Event><System><Provider Name='Application Error'/><EventID>1000</EventID><TimeCreated SystemTime='2026-12-12T18:05:20.325Z'/></System><EventData><Data Name='AppName'>a.exe</Data><Data Name='ModuleName'>b.dll</Data><Data Name='ExceptionCode'>c0000005</Data></EventData></Event>"), &e)
	if err != nil {
		t.Fatal(err)
	}
	f, ok := parseFailure(e)
	if !ok || f.Name != "a.exe" || f.Module != "b.dll" || f.Code != "c0000005" {
		t.Fatalf("bad event %+v", f)
	}
	item := StartupItem{Enabled: true, Command: "\"C:\\Program Files\\Demo.exe\" /flag"}
	path := "c:\\program files\\demo.exe"
	if StartupImpact(item, nil, nil) != "Not measured" || StartupImpact(item, map[string]string{path: "Slow"}, nil) != "Slow" || StartupImpact(item, nil, map[string]uint64{path: 13000000}) != "High CPU · 1300 ms" {
		t.Fatal("unreliable startup rating")
	}
	item.Enabled = false
	if StartupImpact(item, nil, nil) != "Disabled" {
		t.Fatal("disabled startup")
	}
}

func TestReadWindowsDiagnostics(t *testing.T) {
	f, err := ReadFailures()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Skip("Application log unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(f) > 100 {
		t.Fatal("unbounded event query")
	}
	t.Logf("parsed %d recent failures", len(f))
	tasks, err := RecoveryTasks()
	if err != nil || len(tasks) == 0 {
		t.Fatal("no independent recovery list", err)
	}
	for _, tg := range tasks {
		if tg.Start == 0 || IsProtected(tg.PID) {
			t.Fatal("invalid recovery target")
		}
	}
}

func TestADLDisplayGroup(t *testing.T) {
	var entries []adlAdapterInfo
	for i := range 3 {
		a := adlAdapterInfo{Index: int32(i), Bus: 17, VendorID: adlVendorAMD, Present: 1}
		copy(a.DriverPath[:], "\\Registry\\Machine\\System\\CurrentControlSet\\Control\\Video\\{12345678-1234-1234-1234-123456789012}\\0000")
		a.UDID[0] = byte('a' + i)
		if i == 2 {
			a.Device = 1
		}
		entries = append(entries, a)
	}
	if got := adlPickAdapters(entries); len(got) != 2 {
		t.Fatal(got)
	}
}
