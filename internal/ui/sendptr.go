//go:build windows

package ui

import "github.com/tailscale/win"

// sendPtr is win.SendMessage for a message that carries the address of a Go
// variable, written as uintptr(unsafe.Pointer(&x)) in the call itself. The
// control may call back into gotm's window procedures while it handles the
// message, and those can make Go move this goroutine's stack: a variable on it
// would leave the control writing to memory that is no longer ours. The
// directive below puts such a variable on the heap, where it stays put.
//
//go:uintptrescapes
func sendPtr(h win.HWND, msg uint32, wp, lp uintptr) uintptr {
	return win.SendMessage(h, msg, wp, lp)
}
