//go:build windows

package ui

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/walk"
	"github.com/tailscale/win"
	"gotm/internal/metrics"
)

// The child owns a test-only mutex. Its message thread stops pumping while
// two workers touch a bounded amount of memory. No production window is hung.
func runStalledWindow(t *testing.T) {
	runNativeTest(t, func() {
		if !GuardSingleInstance() {
			t.Error("test slot unavailable")
			return
		}
		mw, err := walk.NewMainWindow()
		if err != nil {
			t.Error(err)
			return
		}
		defer mw.Dispose()
		if err := mw.SetLayout(walk.NewVBoxLayout()); err != nil {
			t.Error(err)
			return
		}
		if err := mw.SetBoundsPixels(walk.Rectangle{X: -10000, Y: -10000, Width: 320, Height: 200}); err != nil {
			t.Error(err)
			return
		}
		win.ShowWindow(win.HWND(mw.Handle()), win.SW_SHOWNOACTIVATE)
		stop := make(chan struct{})
		defer close(stop)
		ready := make(chan bool, 2)
		for range 2 {
			go func() {
				data := make([]byte, 32<<20)
				for i := 0; i < len(data); i += 4096 {
					data[i] = 1
				}
				ready <- true
				for {
					select {
					case <-stop:
						return
					default:
					}
					for i := 0; i < len(data); i += 4096 {
						data[i]++
					}
					runtime.KeepAlive(data)
				}
			}()
		}
		<-ready
		<-ready
		fmt.Println("STALLED")
		time.Sleep(20 * time.Second)
	})
}

// Opt in because this includes a real activation timeout and load generation.
// The only minidump generated belongs to the disposable child and is removed.
func TestStalledPrimaryRecovery(t *testing.T) {
	if os.Getenv("GOTM_RECOVERY_STRESS") != "1" {
		t.Skip("set GOTM_RECOVERY_STRESS=1 for the isolated two-process recovery drill")
	}
	ownInstanceNamespace(t)
	if os.Getenv("GOTM_STALLED_CHILD") == "1" {
		runStalledWindow(t)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStalledPrimaryRecovery$")
	cmd.Env = append(os.Environ(), "GOTM_STALLED_CHILD=1")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || strings.TrimSpace(line) != "STALLED" {
		t.Fatalf("test child unavailable %q %v", line, err)
	}
	start := time.Now()
	if primary, recovery := ClaimLaunch(pgProcesses); primary || !recovery {
		t.Fatal("expected independent recovery")
	}
	timeout := time.Since(start)
	var target metrics.Target
	tasks, err := metrics.RecoveryTasks()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if task.PID == uint32(cmd.Process.Pid) {
			target = task
			break
		}
	}
	if target.Start == 0 {
		t.Fatal("stalled test process missing")
	}
	runNativeTest(t, func() {
		window, list, err := createRecovery()
		if err != nil {
			t.Error(err)
			return
		}
		defer window.Dispose()
		names, ok := list.Model().([]string)
		if !ok || list.CurrentIndex() != -1 {
			t.Error("bad recovery list")
			return
		}
		for index, name := range names {
			if strings.HasSuffix(name, fmt.Sprintf("PID %d", target.PID)) {
				if err := list.SetCurrentIndex(index); err != nil || list.CurrentIndex() != index {
					t.Error("recovery row unavailable")
				}
				t.Logf("acknowledgement timeout %v, selectable recovery row %v, %d processes", timeout, time.Since(start), len(names))
				return
			}
		}
		t.Error("missing process in recovery list")
	})
	if timeout < emergencyWait || time.Since(start) > emergencyWait+2*time.Second {
		t.Error("slow recovery")
	}
	report, err := metrics.WaitChains(ctx, target)
	if err != nil || !strings.Contains(report, "Checked ") {
		t.Fatalf("wait chain %q %v", report, err)
	}
	t.Log(strings.Split(report, "\r\n")[1])
	if metrics.IsElevated() {
		t.Fatal("run the diagnostic drill without elevation")
	}
	stale := target
	stale.Start--
	if _, err := metrics.AppMinidump(stale); err == nil {
		t.Fatal("accepted stale identity")
	}
	path, err := metrics.AppMinidump(target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
	}()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var header [32]byte
	// Windows 11 DbgHelp may also include MiniDumpWithAvxXStateContext.
	const avxState = uint64(0x00200000)
	if _, err := f.ReadAt(header[:], 0); err != nil || string(header[:4]) != "MDMP" || binary.LittleEndian.Uint64(header[24:])&^avxState != 0x88 {
		t.Errorf("unexpected filtered minidump header signature=%q flags=%#x error=%v", header[:4], binary.LittleEndian.Uint64(header[24:]), err)
	}
}
