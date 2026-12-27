//go:build windows

package ui

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/tailscale/win"
)

// pumpMsg is what the tests' message pumps read into. It must not be a local
// variable: while Windows waits to fill it in, it calls window procedures
// written in Go, which can move the stack (see sendPtr).
var pumpMsg win.MSG

// deepen makes a goroutine's stack outgrow its place, so Go moves it.
//
//go:noinline
func deepen(n int) byte {
	var pad [4096]byte
	pad[n%len(pad)] = byte(n)
	if n == 0 {
		return pad[0]
	}
	return deepen(n-1) + pad[n%len(pad)]
}

// A control's answer must reach the caller's variable even when a window
// procedure written in Go moves the stack while the message is handled.
func TestSendPtrSurvivesAMovedStack(t *testing.T) {
	const ask = win.WM_USER + 77
	proc := syscall.NewCallback(func(h win.HWND, msg uint32, wp, lp uintptr) uintptr {
		if msg != ask {
			return win.DefWindowProc(h, msg, wp, lp)
		}
		deepen(64) // 256 KB
		*(*win.RECT)(ptrFrom(lp)) = win.RECT{Left: 1, Top: 2, Right: 3, Bottom: 4}
		return 1
	})
	done := make(chan win.RECT)
	go func() { // a new goroutine starts with a small stack
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		class, _ := syscall.UTF16PtrFromString("STATIC")
		h := win.CreateWindowEx(0, class, nil, win.WS_POPUP, 0, 0, 10, 10, 0, 0, 0, nil)
		defer win.DestroyWindow(h)
		win.SetWindowLongPtr(h, win.GWLP_WNDPROC, proc)
		var rc win.RECT
		sendPtr(h, ask, 0, uintptr(unsafe.Pointer(&rc)))
		done <- rc
	}()
	if got, want := <-done, (win.RECT{Left: 1, Top: 2, Right: 3, Bottom: 4}); got != want {
		t.Errorf("the answer went to %v, want %v", got, want)
	}
}
