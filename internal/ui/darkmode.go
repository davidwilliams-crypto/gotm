//go:build windows

package ui

import (
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"gotm/internal/config"
)

// Windows has no documented switch for dark menus or dark list-view headers.
// The uxtheme exports below (by ordinal, Windows 10 1903+) are what Explorer,
// Notepad++ and others use; gotm looks them up defensively and does nothing
// when they are missing.
var (
	darkOnce            sync.Once
	pAllowDarkForWindow uintptr // ordinal 133: bool AllowDarkModeForWindow(HWND, bool)
	pSetPreferredMode   uintptr // ordinal 135: PreferredAppMode SetPreferredAppMode(mode)
	pFlushMenuThemes    uintptr // ordinal 136: void FlushMenuThemes()

	gdi32           = windows.NewLazySystemDLL("gdi32.dll")
	procGetWindowDC = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowDC")
)

const (
	preferForceDark  = 2
	preferForceLight = 3
)

// enableDarkMode looks the switches up and applies the current scheme to the
// process's menus and common controls. Call before the first window is created.
func enableDarkMode() {
	darkOnce.Do(func() {
		if windows.RtlGetVersion().BuildNumber < 18362 || highContrast {
			return // high-contrast themes keep the system look for menus and headers
		}
		h, err := windows.LoadLibraryEx("uxtheme.dll", 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
		if err != nil {
			return
		}
		pAllowDarkForWindow, _ = windows.GetProcAddressByOrdinal(h, 133)
		pSetPreferredMode, _ = windows.GetProcAddressByOrdinal(h, 135)
		pFlushMenuThemes, _ = windows.GetProcAddressByOrdinal(h, 136)
	})
	syncNativeMode()
}

// syncNativeMode makes context menus follow the scheme in use.
func syncNativeMode() {
	mode := uintptr(preferForceLight)
	if themeDark {
		mode = preferForceDark
	}
	if pSetPreferredMode != 0 {
		syscall.SyscallN(pSetPreferredMode, mode)
	}
	if pFlushMenuThemes != 0 {
		syscall.SyscallN(pFlushMenuThemes)
	}
}

// allowDark lets one window (and its scroll bars, header, tooltips) use the
// dark variants of its visual style while the scheme is dark.
func allowDark(hwnd win.HWND) {
	on := uintptr(0)
	if themeDark {
		on = 1
	}
	if pAllowDarkForWindow != 0 && hwnd != 0 {
		syscall.SyscallN(pAllowDarkForWindow, uintptr(hwnd), on)
	}
}

// systemUsesDark is the Windows setting "choose your default app mode".
func systemUsesDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && v == 0
}

// useAppearance selects the scheme the settings ask for.
func useAppearance(c config.Config) {
	seed, ok := c.AccentRGB()
	if !ok {
		seed = brandSeed
	}
	chooseScheme(seed, c.Theme == "dark" || c.Theme == "system" && systemUsesDark())
}

// ---- list-view hook -------------------------------------------------------------

// Walk replaces each list view's window procedure and forwards header
// custom-draw notifications away from comctl32's subclass chain, so the hook
// has to sit above Walk's procedure: it is installed with SetWindowLongPtr
// after Walk, and passes everything it does not handle down to Walk.
var (
	lvHookOnce sync.Once
	lvHookCB   uintptr
	lvPrev     = map[win.HWND]uintptr{}  // list view -> the procedure below ours
	headerOf   = map[win.HWND]win.HWND{} // list view -> its header
)

// styleHeader lets gotm draw lv's header itself (see header.go).
func styleHeader(lv, hdr win.HWND) {
	lvHookOnce.Do(func() { lvHookCB = syscall.NewCallback(lvHookProc) })
	headerOf[lv] = hdr
	hookHeader(hdr)
	if _, done := lvPrev[lv]; done {
		return
	}
	lvPrev[lv] = win.SetWindowLongPtr(lv, win.GWLP_WNDPROC, lvHookCB)
}

func lvHookProc(hwnd, msg, wp, lp uintptr) (ret uintptr) {
	defer uiaGuard(&ret, 0)
	h := win.HWND(hwnd)
	prev, hooked := lvPrev[h]
	if !hooked {
		// past WM_NCDESTROY the hook is unregistered; uiaHookProc guards the
		// same window, so mirror it instead of calling CallWindowProc(0, …)
		return win.DefWindowProc(h, uint32(msg), wp, lp)
	}
	// Diagnostic: any single list-view message that blocks the UI thread for a
	// perceptible time is named in the stall log (comctl32 internals are
	// otherwise invisible to goroutine dumps).
	t0 := time.Now()
	defer func() {
		if d := time.Since(t0); d > 150*time.Millisecond {
			stallLine(fmt.Sprintf("list view msg 0x%04X took %s", msg, d.Round(10*time.Millisecond)))
		}
	}()
	stallBeat.Store(time.Now().UnixMilli())
	if msg == win.WM_NCDESTROY {
		r := win.CallWindowProc(prev, h, uint32(msg), wp, lp)
		delete(lvPrev, h)
		delete(headerOf, h)
		delete(flexOf, h)
		delete(barsOf, h)
		return r
	}
	// Walk re-applies system colours to every table on WM_SETTINGCHANGE /
	// WM_THEMECHANGED (a wallpaper change, an accent change, a policy refresh),
	// which would paint the empty part of each table white.
	switch msg {
	case win.LVM_SETBKCOLOR, win.LVM_SETTEXTBKCOLOR:
		lp = colorref(T.TableBG)
	case win.LVM_SETTEXTCOLOR:
		lp = colorref(T.Text)
	}
	if msg == win.WM_NOTIFY && lp != 0 {
		nmh := (*win.NMHDR)(ptrFrom(lp))
		if !highContrast && nmh.Code == win.NM_CUSTOMDRAW && nmh.HwndFrom == headerOf[h] {
			return drawHeader((*win.NMCUSTOMDRAW)(ptrFrom(lp)))
		}
	}
	bars := barsOf[h]
	if bars == nil {
		return win.CallWindowProc(prev, h, uint32(msg), wp, lp)
	}
	return bars.follow(prev, h, uint32(msg), wp, lp)
}

// ptrFrom turns a message parameter that Windows documents as a pointer back
// into one (the memory belongs to the sender, not to Go).
func ptrFrom(u uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&u)) }
