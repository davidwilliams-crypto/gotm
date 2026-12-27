//go:build windows

package metrics

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tailscale/win"
	"golang.org/x/sys/windows"
)

// RecoveryTasks has no dependency on PDH, GPU providers, config or disk.
func RecoveryTasks() ([]Target, error) {
	raw, err := readProcesses(new([]byte))
	if err != nil {
		return nil, err
	}
	tasks := make([]Target, 0, len(raw))
	for _, r := range raw {
		if !IsProtected(r.PID) && r.CreateTime > 0 {
			tasks = append(tasks, Target{PID: r.PID, Name: r.Name, Start: (r.CreateTime - 116444736000000000) / 10000})
		}
	}
	slices.SortStableFunc(tasks, func(a, b Target) int { return strings.Compare(a.Name, b.Name) })
	return tasks, nil
}

var restartingShell atomic.Bool
var shellWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetShellWindow")

func shellPID() (uint32, error) {
	hwnd, _, _ := shellWindow.Call()
	if hwnd == 0 {
		return 0, nil
	}
	var pid uint32
	if win.GetWindowThreadProcessId(win.HWND(hwnd), &pid) == 0 || pid == 0 {
		return 0, errors.New("could not identify the desktop shell")
	}
	return pid, nil
}

// RestartExplorer never searches for a target by basename. Only the current
// desktop shell is eligible, and its identity is checked on the action handle.
func RestartExplorer() error {
	if !restartingShell.CompareAndSwap(false, true) {
		return errors.New("a desktop restart is already in progress")
	}
	defer restartingShell.Store(false)
	if _, other := ElevatedAs(); other {
		return errors.New("open gotm as the signed-in user to restart Explorer")
	}
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return err
	}
	explorer := filepath.Join(dir, "explorer.exe")
	pid, err := shellPID()
	if err != nil {
		return err
	}
	if pid != 0 {
		tasks, err := RecoveryTasks()
		if err != nil {
			return err
		}
		idx := slices.IndexFunc(tasks, func(t Target) bool { return t.PID == pid })
		if idx < 0 {
			return errors.New("the shell has changed or is protected")
		}
		h, err := openTarget(tasks[idx], windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, "restart", false)
		if err != nil {
			return err
		}
		defer func() { _ = windows.CloseHandle(h) }()
		if current, err := shellPID(); err != nil || current != pid || !strings.EqualFold(processImagePath(h), explorer) {
			return errors.New("could not verify the Windows Explorer desktop shell")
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
		if err != nil || !owner.User.Sid.Equals(me.User.Sid) {
			return errors.New("only the desktop owner can restart this shell")
		}
		if err := windows.TerminateProcess(h, 0); err != nil {
			return err
		}
		if result, err := windows.WaitForSingleObject(h, 3000); err != nil || result != windows.WAIT_OBJECT_0 {
			return errors.New("the Explorer process has not exited yet")
		}
		for range 15 {
			time.Sleep(100 * time.Millisecond)
			if now, _ := shellPID(); now != 0 && now != pid {
				return nil
			}
		}
	}
	file, err := windows.UTF16PtrFromString(explorer)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("start Explorer: %w", err)
	}
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		if now, _ := shellPID(); now != 0 && now != pid {
			return nil
		}
	}
	return errors.New("the desktop has not been restored yet. Try Run new task and enter explorer.exe")
}
