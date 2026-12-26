//go:build windows

package metrics

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
)

// wct.h, WAITCHAIN_NODE_INFO on Windows x64. ThreadObject shares its
// first bytes with a 272-byte union containing an aligned LARGE_INTEGER.
type waitNode struct {
	Kind, Status               uint32
	PID, TID, WaitMS, Switches uint32
	_                          [32]uint64
}

var (
	wctDLL      = windows.NewLazySystemDLL("advapi32.dll")
	openWCT     = wctDLL.NewProc("OpenThreadWaitChainSession")
	getChain    = wctDLL.NewProc("GetThreadWaitChain")
	closeWCT    = wctDLL.NewProc("CloseThreadWaitChainSession")
	threadOwner = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessIdOfThread")
)

func chainText(nodes []waitNode, cycle bool) string {
	kinds := [...]string{"Unknown", "Critical section", "Window message", "Mutex", "ALPC", "COM", "Thread wait", "Process wait", "Thread", "COM activation", "Unknown", "Socket I/O", "SMB I/O"}
	states := [...]string{"unknown", "access denied", "running", "blocked", "PID only", "PID only", "owned", "unowned", "abandoned", "unknown", "error"}
	var parts []string
	for _, n := range nodes {
		name, status := "Unknown", "unknown"
		if int(n.Kind) < len(kinds) {
			name = kinds[n.Kind]
		}
		if int(n.Status) < len(states) {
			status = states[n.Status]
		}
		if n.Kind == 8 {
			name = fmt.Sprintf("PID %d / thread %d", n.PID, n.TID)
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", name, status))
	}
	if cycle {
		parts = append(parts, "Cycle detected")
	}
	return strings.Join(parts, " → ")
}

// Query the thread while an open handle pins its identity, even if it exits
// between enumeration and the call to WCT.
func queryWait(session uintptr, pid, tid uint32) (string, error) {
	th, err := windows.OpenThread(windows.THREAD_QUERY_LIMITED_INFORMATION, false, tid)
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseHandle(th) }()
	owner, _, _ := threadOwner.Call(uintptr(th))
	if uint32(owner) != pid {
		return "", errors.New("thread exited")
	}
	var nodes [16]waitNode
	count := uint32(len(nodes))
	var cycle int32
	const crossProcess = 1 | 4 // WCT_OUT_OF_PROC_FLAG | WCT_OUT_OF_PROC_CS_FLAG
	ok, _, err := getChain.Call(session, 0, crossProcess, uintptr(tid), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&nodes[0])), uintptr(unsafe.Pointer(&cycle)))
	if ok == 0 {
		return "", err
	}
	if count < 1 || count > uint32(len(nodes)) || nodes[0].PID != pid || nodes[0].TID != tid {
		return "", errors.New("incomplete thread information")
	}
	if count == 1 && nodes[0].Status == 2 && cycle == 0 {
		return "", nil
	}
	return chainText(nodes[:count], cycle != 0), nil
}

// appWindowThreads prioritizes window owners, which are the most useful
// threads to inspect during a desktop hang.
func appWindowThreads(pid uint32) []uint32 {
	q := windowQuery{pid: pid, seen: map[uint32]bool{}}
	if err := windows.EnumWindows(collectWindowThread, unsafe.Pointer(&q)); err != nil {
		return nil
	}
	return q.threads
}

type windowQuery struct {
	pid     uint32
	seen    map[uint32]bool
	threads []uint32
}

var collectWindowThread = windows.NewCallback(func(hwnd win.HWND, q *windowQuery) uintptr {
	var p uint32
	tid := win.GetWindowThreadProcessId(hwnd, &p)
	if p == q.pid && tid != 0 && !q.seen[tid] && win.IsWindowVisible(hwnd) {
		q.threads = append(q.threads, tid)
		q.seen[tid] = true
	}
	return 1
})

// WaitChains inspects one verified process instance on a background worker.
// It never requests debug privileges or changes a thread's execution state.
func WaitChains(ctx context.Context, t Target) (string, error) {
	h, err := openTarget(t, windows.SYNCHRONIZE, "inspect", false)
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := openWCT.Find(); err != nil {
		return "", err
	}
	session, _, err := openWCT.Call(0, 0)
	if session == 0 {
		return "", err
	}
	defer func() { _, _, _ = closeWCT.Call(session) }()
	threads := appWindowThreads(t.PID)
	seen := map[uint32]bool{}
	for _, tid := range threads {
		seen[tid] = true
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	var e windows.ThreadEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Thread32First(snap, &e); err == nil; err = windows.Thread32Next(snap, &e) {
		if e.OwnerProcessID == t.PID && !seen[e.ThreadID] {
			threads = append(threads, e.ThreadID)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return "", err
	}
	var lines []string
	var last error
	checked := 0
	deadline := time.Now().Add(3 * time.Second)
	for i, tid := range threads {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if i >= 128 || time.Now().After(deadline) {
			break
		}
		line, err := queryWait(session, t.PID, tid)
		if err != nil {
			last = err
			continue
		}
		checked++
		if line != "" {
			lines = append(lines, line)
		}
	}
	if state, err := windows.WaitForSingleObject(h, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		return "", fmt.Errorf("%s has exited", t)
	}
	if checked == 0 {
		if last != nil {
			return "", fmt.Errorf("could not inspect the threads of %s: %w", t, last)
		}
		return "", fmt.Errorf("no readable threads for %s", t)
	}
	if len(lines) == 0 {
		lines = append(lines, "No blocked threads found in this sample.")
	}
	return fmt.Sprintf("%s\r\nChecked %d of %d threads. A wait can be normal.\r\n\r\n%s", t, checked, len(threads), strings.Join(lines, "\r\n\r\n")), nil
}
