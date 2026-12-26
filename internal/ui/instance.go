//go:build windows

package ui

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"sync"
	"time"

	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
)

// Single-instance guard. With the Windows Task Manager replacement enabled,
// every Ctrl+Shift+Esc launches gotm again; a second copy must not fight the
// first over config.json and the recorder files. A named per-session mutex
// decides who runs; the loser asks the running instance to show its window
// and exits.

var (
	instanceMutex windows.Handle
	activateMsgId uint32
	activateOnce  sync.Once

	// activationWait bounds how long a second launch keeps asking the running
	// instance to show itself before giving up (the running instance may
	// still be building its window, and a closing one may hand the slot
	// over — see secondLaunch).
	activationWait = 4 * time.Second

	// Object names are variables so tests can use their own namespace
	// instead of fighting a real gotm running in the session.
	instanceMutexName   = `Local\gotm.single-instance`
	activationEventName = `Local\gotm.activation-reply`
)

const (
	emergencyWait = 1500 * time.Millisecond
	hwndBroadcast = 0xFFFF      // HWND_BROADCAST
	asfwAny       = ^uintptr(0) // AllowSetForegroundWindow(ASFW_ANY)
)

// activationMsg is the registered window message a second instance
// broadcasts; RegisterWindowMessage returns the same id in every process.
func activationMsg() uint32 {
	activateOnce.Do(func() {
		name, _ := windows.UTF16PtrFromString("gotm.ActivateWindow.v2")
		activateMsgId = win.RegisterWindowMessage(name)
	})
	return activateMsgId
}

func GuardSingleInstance() bool {
	primary, _ := ClaimLaunch(-1)
	return primary
}

// ClaimLaunch returns (primary, recovery). Only a primary may open writable
// stores. Mutex existence, independent of OS thread ownership, holds the slot.
func ClaimLaunch(page int) (bool, bool) {
	name, _ := windows.UTF16PtrFromString(instanceMutexName)
	h, err := windows.CreateMutex(nil, false, name)
	if err == nil {
		instanceMutex = h
		return true, false
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		defer func() { _ = windows.CloseHandle(h) }()
		return false, !secondLaunch(page)
	}
	// Another integrity level may hold the mutex without granting access.
	return false, true
}

func replyName(id uintptr) *uint16 {
	name, _ := windows.UTF16PtrFromString(fmt.Sprintf("%s.%x", activationEventName, id))
	return name
}

func secondLaunch(page int) bool {
	var nonce [8]byte
	rand.Read(nonce[:])
	id := uintptr(binary.LittleEndian.Uint64(nonce[:])) | 1
	ev, err := windows.CreateEvent(nil, 0, 0, replyName(id))
	if ev != 0 {
		defer func() { _ = windows.CloseHandle(ev) }()
	}
	if err != nil {
		return false
	}
	msg := activationMsg()
	if msg == 0 {
		return false
	}
	wait := activationWait
	// A stalled desktop needs a usable list promptly. The fallback has no
	// writable stores, so opening it during a slow initial load is safe.
	if page == pgProcesses {
		wait = min(wait, emergencyWait)
	}
	deadline := time.Now().Add(wait)
	_, _, _ = procAllowSetForegroundWindow.Call(asfwAny)
	for time.Now().Before(deadline) {
		win.PostMessage(hwndBroadcast, msg, id, uintptr(page+1))
		result, err := windows.WaitForSingleObject(ev, 100)
		if err != nil {
			return false
		}
		if result == windows.WAIT_OBJECT_0 {
			return true
		}
	}
	return false
}

// The sender retries during lazy page construction. Ignore stale messages
// after timeout, including those queued while a modal dialog was open.
func (a *App) handleLaunch(hwnd win.HWND, id, page uintptr) {
	if !win.IsWindowEnabled(hwnd) {
		return
	}
	a.routeLaunch(id, page, func() bool {
		a.userPresent()
		activateMainWindow(hwnd)
		return win.IsWindowVisible(hwnd)
	})
}

func (a *App) routeLaunch(id, page uintptr, show func() bool) {
	if id == 0 || page > uintptr(len(a.pages)) {
		return
	}
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, replyName(id))
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(ev) }()
	if !show() {
		return
	}
	if page != 0 {
		i := int(page) - 1
		if a.opening == nil || a.opening.id != i {
			if a.cur != i || !a.pages[i].initialized || a.opening != nil {
				a.navigate(i)
			}
		}
		if a.opening != nil || a.cur != i || !a.pages[i].initialized {
			return
		}
		if i == pgProcesses && a.procs != nil {
			a.procs.showSession("")
			if a.sampler != nil {
				a.sampler.Refresh()
			}
		}
	}
	_ = windows.SetEvent(ev)
}

// ReleaseSingleInstance drops the slot: used by tests, and by elevate() to
// hand the slot to the elevated replacement before it is launched.
func ReleaseSingleInstance() {
	if instanceMutex != 0 {
		windows.CloseHandle(instanceMutex)
		instanceMutex = 0
	}
}

var procAllowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// activateMainWindow is called from the main window's hook when a second
// instance asks this one to show itself.
func activateMainWindow(hwnd win.HWND) {
	if hwnd == 0 {
		return
	}
	win.ShowWindow(hwnd, win.SW_RESTORE) // unhides, un-minimizes and activates
	if win.SetForegroundWindow(hwnd) {
		return // the launching process handed us its foreground permission
	}
	// No permission was handed over (the launch may not have had any itself,
	// and Windows otherwise only flashes the taskbar): briefly attach to the
	// foreground thread — the standard fallback — and bring the window up.
	if fg := win.GetForegroundWindow(); fg != 0 {
		mine := win.GetCurrentThreadId()
		if other := win.GetWindowThreadProcessId(fg, nil); other != 0 && other != mine {
			win.AttachThreadInput(int32(mine), int32(other), true)
			win.BringWindowToTop(hwnd)
			win.SetForegroundWindow(hwnd)
			win.AttachThreadInput(int32(mine), int32(other), false)
		}
	}
}
