//go:build windows

package metrics

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
	"gotm/internal/safepath"
)

var (
	dumpLock sync.Mutex // DbgHelp requires serialized calls.
	miniDump = windows.NewLazySystemDLL("dbghelp.dll").NewProc("MiniDumpWriteDump")
)

func verifyDesktopApp(h windows.Handle, t Target) error {
	var mine, session uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &mine) != nil || windows.ProcessIdToSessionId(t.PID, &session) != nil || mine == 0 || mine != session || len(appWindowThreads(t.PID)) == 0 {
		return errors.New("select an application with a visible window in your desktop session")
	}
	var token windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer func() { _ = token.Close() }()
	owner, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	if !owner.User.Sid.Equals(me.User.Sid) || token.IsElevated() {
		return errors.New("only your own non-elevated desktop apps can be diagnosed")
	}
	dir, err := windows.GetWindowsDirectory()
	path := processImagePath(h)
	if err != nil || path == "" || strings.HasPrefix(strings.ToLower(path), strings.ToLower(dir)+"\\") {
		return errors.New("cannot capture Windows components")
	}
	return nil
}

// AppMinidump saves a filtered stack diagnostic for a confirmed, visible
// application in this user's session. No full memory or handle data.
func AppMinidump(t Target) (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return "", err
	}
	return saveAppDiagnostic(t, filepath.Join(dir, "gotm", "Diagnostics"))
}

func saveAppDiagnostic(t Target, dir string) (string, error) {
	if !dumpLock.TryLock() {
		return "", errors.New("another diagnostic is running")
	}
	defer dumpLock.Unlock()
	if IsElevated() {
		return "", errors.New("open gotm without administrator privileges to save a diagnostic minidump")
	}
	h, err := openTarget(t, windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, "diagnose", false)
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := verifyDesktopApp(h, t); err != nil {
		return "", err
	}
	if err := miniDump.Find(); err != nil {
		return "", err
	}
	if safepath.IsLink(dir) || safepath.IsLink(filepath.Dir(dir)) || safepath.IsLink(filepath.Dir(filepath.Dir(dir))) {
		return "", errRedirectedPath
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, fmt.Sprintf("gotm-%d-*.dmp", t.PID))
	if err != nil {
		return "", err
	}
	const filterMemoryAndModulePaths = 0x8 | 0x80
	ok, _, callErr := miniDump.Call(uintptr(h), uintptr(t.PID), f.Fd(), filterMemoryAndModulePaths, 0, 0, 0)
	runtime.KeepAlive(f)
	err = f.Close()
	if ok == 0 || err != nil {
		if removeErr := os.Remove(f.Name()); removeErr != nil {
			return "", fmt.Errorf("could not remove incomplete diagnostic %s: %w", f.Name(), removeErr)
		}
		if ok == 0 {
			return "", fmt.Errorf("could not save the Windows diagnostic: %w", callErr)
		}
		return "", err
	}
	return f.Name(), nil
}
