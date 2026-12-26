//go:build windows

package metrics

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestHistoryDateRangesAndPeak(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	today := time.Now().UTC().Truncate(24 * time.Hour)
	h := NewAppHistory(path, true)
	for _, age := range []int{29, 7, 6, 0} {
		ts := today.AddDate(0, 0, -age).UnixMilli()
		h.Add(&Snapshot{T: ts, Procs: []Proc{
			{PID: 1, Name: "a", Path: "a.exe", Mem: 240, CPUTimeDelta: 4, IOBytesDelta: 100, readDelta: 65, NetworkBytes: 14},
			{PID: 2, Name: "a", Path: "A.exe", Mem: 60, bornDuringSample: true, CPUUnavailable: true, IOUnavailable: true, CPUTimeDelta: 1, IOBytesDelta: 50, readDelta: 15},
		}})
		h.Add(&Snapshot{T: ts + 5000, Procs: []Proc{{PID: 1, Name: "a", Path: "a.exe", Mem: 170, CPUUnavailable: true, IOUnavailable: true, NetworkUnavailable: true, IOBytesDelta: 999, NetworkBytes: 999, CPUTimeDelta: 999}}})
	}
	h.Close()
	h = NewAppHistory(path, true)
	h.Close()
	for _, tc := range []struct {
		days  int
		count uint64
	}{{1, 1}, {7, 2}, {30, 4}} {
		rows, err := h.TotalsSince(today.AddDate(0, 0, 1-tc.days))
		if err != nil || len(rows) != 1 {
			t.Fatalf("history: %v %v", rows, err)
		}
		a := rows[0]
		if a.Read != 80*tc.count || a.Write != 70*tc.count || a.IO != 150*tc.count || a.Network != 14*tc.count || a.CPU != 5*tc.count || a.LastSeen != today.UnixMilli()+5000 || a.PeakWorkingSet != 300 {
			t.Errorf("days %d: %+v", tc.days, a)
		}
	}
}

func TestWaitChainTypesAndIdentity(t *testing.T) {
	if unsafe.Sizeof(waitNode{}) != 280 {
		t.Fatal("wait chain ABI mismatch")
	}
	text := chainText([]waitNode{{Kind: 8, Status: 3, PID: 50, TID: 78}, {Kind: 3, Status: 6}, {Kind: 8, Status: 1, PID: 60, TID: 25}, {Kind: 999, Status: 99}}, true)
	for _, term := range []string{"PID 50 / thread 78 (blocked)", "Mutex (owned)", "access denied", "Cycle detected", "Unknown (unknown)"} {
		if !strings.Contains(text, term) {
			t.Error(text)
		}
	}
	for _, pid := range []uint32{0, 4, uint32(os.Getpid())} {
		target := Target{PID: pid, Start: 100}
		if _, err := WaitChains(context.Background(), target); err == nil {
			t.Errorf("protected wait chain PID %d", pid)
		}
		if _, err := saveAppDiagnostic(target, t.TempDir()); err == nil {
			t.Errorf("protected diagnostic PID %d", pid)
		}
	}
}

func BenchmarkHistoryAt1500Processes(b *testing.B) {
	h := NewAppHistory("", false)
	defer h.Close()
	s := &Snapshot{T: time.Now().UnixMilli(), Procs: make([]Proc, 1500)}
	for i := range s.Procs {
		s.Procs[i] = Proc{PID: uint32(i + 1), Path: "example.exe", Mem: 5500, IOBytesDelta: 12}
	}
	b.ReportAllocs()
	for b.Loop() {
		h.Add(s)
	}
}
