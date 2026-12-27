// gotm is a native Windows task manager written in Go. A metrics core reads
// the system directly (NtQuerySystemInformation, PDH, SCM, registry) and a
// Win32 front end (Walk) shows it: no browser, no local server.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/tailscale/walk"
	"golang.org/x/sys/windows"

	"gotm/internal/config"
	"gotm/internal/metrics"
	"gotm/internal/ui"
)

// version is overridden at build time: -ldflags "-X main.version=1.2.3".
var version = "0.9.14-dev"

func init() {
	// Take the current directory out of the DLL search path (the classic
	// planted-DLL attack). gotm's own loads name System32 explicitly, so this
	// is the only directory the search order could add. SetDefaultDllDirectories
	// would be stricter, but it makes LoadLibraryEx(LOAD_WITH_ALTERED_SEARCH_PATH)
	// fail process-wide, and AMD's Ryzen Monitoring SDK loads its device
	// library that way: with it in place the SDK's Init fails with error 87.
	_ = windows.SetDllDirectory("")
}

func main() {
	opts, err := parseLaunchOptions(os.Args[1:])
	if err != nil {
		if err != flag.ErrHelp {
			os.Exit(2)
		}
		return
	}
	if opts.probe != "" {
		ryzenProbe(opts.probe)
		return
	}
	ui.StartTab = -1
	if n, ok := ui.PageIDs[opts.tab]; ok {
		ui.StartTab = n
	}
	if opts.showVersion {
		fmt.Println("gotm", version)
		return
	}

	// One gotm per session: a second launch (Ctrl+Shift+Esc while the Task
	// Manager replacement routes here, a stray shortcut) activates the running
	// window instead of racing it for config and recording files.
	if !opts.recovery {
		primary, recovery := ui.ClaimLaunch(ui.StartTab)
		if !primary && !recovery {
			return
		}
		opts.recovery = recovery
	}

	// Walk requires InitApp to be the first toolkit call, on the main goroutine.
	if _, err := walk.InitApp(); err != nil {
		fmt.Fprintln(os.Stderr, "gotm:", err)
		os.Exit(1)
	}

	if opts.recovery {
		runRecovery()
		return
	}
	if err := runPrimary(); err != nil {
		ui.ReleaseSingleInstance()
		msg, _ := windows.UTF16PtrFromString("gotm could not start. Opening recovery.\n\n" + err.Error())
		_, _ = windows.MessageBox(0, msg, nil, windows.MB_ICONERROR)
		runRecovery()
	}
}

func runPrimary() error {
	store := config.Open()
	c := store.Get()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	sampler := metrics.NewSampler(c.RefreshMs, c.HistorySeconds)
	if err := sampler.StartNetwork(); err == nil {
		defer sampler.StopNetwork()
	}
	go sampler.Run(ctx)

	return ui.Run(version, store, sampler)
}

func runRecovery() {
	if err := ui.RunRecovery(); err != nil {
		msg, _ := windows.UTF16PtrFromString("gotm recovery could not start. " + err.Error())
		_, _ = windows.MessageBox(0, msg, nil, windows.MB_ICONERROR)
	}
}

type launchOptions struct {
	recovery    bool
	showVersion bool
	tab         string
	probe       string
	taskManager bool
}

func parseLaunchOptions(args []string) (launchOptions, error) {
	// IFEO prefixes our mode before Windows' original taskmgr command line.
	// Treat the entire suffix as Task Manager arguments, even if it happens
	// to contain one of gotm's diagnostic or maintenance option names.
	if len(args) > 0 && (args[0] == "--task-manager" || args[0] == "-task-manager") {
		return launchOptions{taskManager: true, tab: "processes"}, nil
	}
	var opts launchOptions
	flags := flag.NewFlagSet("gotm", flag.ContinueOnError)
	flags.BoolVar(&opts.recovery, "recovery", false, "open a separate recovery window")
	flags.BoolVar(&opts.showVersion, "version", false, "print version and exit")
	flags.BoolVar(&opts.taskManager, "task-manager", false, "open Processes when launched as the Windows Task Manager replacement")
	flags.StringVar(&opts.tab, "tab", "", "page to open: performance, processes, startup, services, power, recorder, connections, apps, drivers, disk, users, history, diagnostics, settings (default: the page open when gotm last closed)")
	flags.StringVar(&opts.probe, "ryzen-probe", "", "diagnostic: start the AMD Ryzen Monitoring SDK inside this process and write the result to FILE (run as administrator)")
	err := flags.Parse(args)
	if err == nil && opts.taskManager {
		opts = launchOptions{taskManager: true, tab: "processes"}
	}
	return opts, err
}

// ryzenProbe runs the SDK diagnostic in the app's own process: after the GUI
// toolkit's package initialisation (its COM runtime) and the System32-only
// DLL search, both before and after the toolkit's own InitApp.
func ryzenProbe(path string) {
	f, err := os.Create(path)
	if err != nil {
		os.Exit(1)
	}
	defer f.Close()
	fmt.Fprintf(f, "gotm %s\n", version)
	metrics.RyzenProbe(f, "gotm.exe before InitApp")
	if _, err := walk.InitApp(); err != nil {
		fmt.Fprintf(f, "InitApp: %v\n", err)
		return
	}
	metrics.RyzenProbe(f, "gotm.exe after InitApp")
}
