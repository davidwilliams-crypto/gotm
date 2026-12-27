## Objective
gotm is your own Windows task manager in Go: a native Win32 application (no browser, no local server) over a metrics core that reads the system directly. Built clean-room, using TMOG only as a feature-category and design inspiration.

## Status (2026-12-26) — v0.9.14 released on GitHub
- https://github.com/davidwilliams-crypto/gotm/releases/tag/v0.9.14, marked latest. Tag v0.9.14 = fad6307. Kit: dist\release\gotm-0.9.14 (setup 8,147,968 B, portable 5,469,164 B, README.txt, SHA256SUMS.txt); GitHub's checksums match it.
- Unsigned, like every release before it: built with plain `build.ps1 -Version 0.9.14`, since `-Release` needs a signing identity that does not exist yet.
- This PC runs 0.9.14-preview: the same program code, with the older user guide and version label.

## Status (2026-12-26) — Material 3 redesign merged to main, pushed and installed on this PC (awaiting your OK)
- The whole UI now follows Material 3 and replaces Meridian: tonal colour scheme, pill navigation and buttons, rounded page pane and cards, search bars, switches, connected button groups, filter chips, progress bars with a stop dot, flat table headers and taller rows.
- New Settings > Appearance: System / Light / Dark theme and six colours, applied live. Dark and gotm blue stay the default (`theme` and `accent` in config.json).
- Colours are computed from one seed by internal/material (Google's HCT colour space, Vibrant variant). internal/ui/theme.go maps the roles to the palette.
- Processes toolbar: search, All users, Tree, Group and New task on the first row; the task commands on the second. Set affinity, Open file location, Always on top, Restart Explorer and Expand/Collapse all are in the "..." menu.
- Table columns shrink by up to a third before a sideways scroll bar appears. Focus rings show only while the keyboard is in use (always in high contrast).
- Table pages have search and commands on one row; when the window is too narrow the commands move to a second row (`toolbar` in internal/ui/grid.go).
- Settings > Replace Task Manager is a switch with one fixed name (it used to read "Restore Windows Task Manager" while on).
- Second pass (2026-12-26): painted scroll bars instead of the system's, themed dialogs and message boxes, notes on empty tables, one drawn check mark everywhere, share bars in Disk space, two-column facts for disks, separate GPU clock and fan facts, recorder chart no longer hides the memory and GPU lines, window can be narrowed again after being wide. Page names are in sentence case.
- Memory safety: a Go variable's address in a window message goes through `sendPtr` (internal/ui/sendptr.go), never win.SendMessage. Walk itself still has unprotected calls (see next.md).
- Installed 2026-12-26: 0.9.14-preview built from merge 1a00b05 (unsigned) in C:\Program Files\gotm; Task Manager replacement still on, settings kept. The kit it replaced is in dist\preview\gotm-0.9.14-before-material3 (its setup puts the old version back).
- Verified 2026-12-26: gofmt, go vet, build and the full test suite. All 14 pages in dark, 8 in light, green, high contrast, 640x420 up to 1280x800, 100% scaling by Windows' emulation, live switch dark to light and light to System, dialogs, menus, focus rings, thumb dragging, a 14-minute recording made from sample data, a real folder scan.
- Not checked: Narrator, a real screen at 100%, moving between screens with different scaling, a recording left running for hours.
- Known, also in the old version: when another program captures the window with PrintWindow, the sidebar can come out empty until it next repaints. Once the Stop button on Disk space did too; watching that button on screen (360 looks during 30 scans) showed nothing wrong.
- Unchanged: the recovery window (system look on purpose), Geist, the app icon.

## Status (2026-12-26) — 0.9.14 work committed and merged to main and pushed
- 0.9.13 was never published; it exists only as an unsigned local preview in dist\preview\.
- New: Users, App history and Diagnostics pages; per-process network rates (elevated Windows trace); wait-chain inspection and filtered minidumps; Startup impact; Run new task, Restart Explorer, Always on top and freeze; disk and GPU alerts.
- New: separate recovery window (`gotm.exe --recovery`), opened when the running copy does not answer a Task Manager launch within 1.5 s or when startup fails.
- Build: `build.ps1 -Preview` makes unsigned kits; `-Release` requires tests, signing and a clean matching tag.
- Verified 2026-12-26: gofmt, go vet, go build and go test ./... all pass. Windows 11 deployment checks from 2026-12-13 are in docs/WINDOWS-11-VERIFICATION.md, with what they did not cover.
- docs/interface-mockups.html/.png are design studies, not screenshots of the app.

## Status (2026-11-14) — v0.9.12 released on GitHub
- dist\release\gotm-0.9.12\ (setup 7,751,680 B, portable 5,076,786 B, README.txt, SHA256SUMS.txt): new bars icon, placeholder, check boxes. Unsigned. Built from the working tree that was then committed unchanged as 49dd215; tagged v0.9.12 on that commit and published as a GitHub Release. The installer and packaged exe have not been run.

## Status (2026-11-14) — new artwork (committed 49dd215, awaiting your OK)
- New application icon drawn by internal/art and rendered natively at 16/20/24/32/40/48/64/256 (was a crude 256 + 16 only, so the sidebar logo was a stretched 16-pixel image). Meridian accent tile with three rising bars (the tallest white, the others in the quiet accent), bars and gaps on whole pixels at every size. The user chose this over the usage-line design on 2026-11-14.
- In the app: sidebar logo loads the icon at its own size; programs without an icon (and those the shell gave its stock 1990s program picture) show a clean placeholder drawn at the exact row-icon size; table check boxes (Startup apps) are Meridian ones instead of white squares. All follow the palette, including high contrast.
- Verified: icon sizes extracted from a built exe are each native; captures of Processes, Startup apps (dark and high contrast); go vet clean; internal/art and internal/ui tests pass. Not done: Installed Apps and Drivers captures taken but not opened.
- Known flake (pre-existing, about 1 run in 3 today, same rate without these changes): internal/ui tests can panic inside walk's layout goroutine ("send on closed channel") during TestGraphCachesFollowPageAndWindowNotRedrawSuspend.
- The first design (a usage line over a tinted area) was replaced by the bars at the user's choice.

## Status (2026-11-13) — v0.9.11 released on GitHub
- dist\release\gotm-0.9.11\ built from a6873c3 (pushed to main): unsigned setup + portable zip, checksums verified. Tagged v0.9.11 and published as a GitHub Release (see links.md). The installer and the packaged exe have not been run.

## Status (2026-11-13) — Meridian design applied (committed a6873c3, pushed; awaiting your OK)
- The UI now paints with the dark theme of the Meridian Design System (claude.ai artifact, see links.md): palette, radii, button variants, selection and status tints. All in internal/ui; theme.go holds the token mapping.
- Verified: go vet clean, internal/ui tests pass (new meridian_test.go checks token contrast and radius capping). Captures viewed: Performance (CPU and GPU), Processes, Settings, Flight Recorder, Disk Space, Power & Freq, and high-contrast Performance/Processes/Settings.
- Geist is bundled (2026-11-13): Geist Regular and SemiBold 1.9.2 from the official vercel/geist-font release are embedded (internal/ui/fonts, SIL OFL 1.1) and registered for the gotm process only; Segoe UI remains the fallback. The embedded copies are modified so digits are tabular by default (tools/fonts/tabular.py), because GDI cannot enable the font's tnum feature. build.ps1 adds the OFL text to THIRD-PARTY-NOTICES.txt. The exe grows by about 250 KB. Checked with Geist: Performance, Processes, Settings, Disk Space, Services captures; fonts_test.go (faces load, digits equal width).
- Not done: Meridian light theme; native table headers, search boxes, column rules and menus (still the Windows dark style); card padding and grid spacing (layout untouched); page names are still title case ("Flight Recorder", "Installed Apps", "Disk Space") against Meridian's sentence-case rule; Performance rail cards keep their left channel bar; surface-ink (the one dark panel) is unused.
- Unrelated: internal/metrics TestADLLive fails on this PC with and without this change (DXGI adapter on bus 17 has no ADL match). The first internal/ui test run of the session panicked inside walk (send on closed channel) before any edit; later runs pass.

## Status (2026-10-24) — v0.9.2 (SDK confirmed in-app; placeholder thermal zone)
- Signing: build.ps1 -TrustedSigning implemented and tested up to the Azure call (signtool loads the verified Microsoft dlib and reaches the service; fails only for lack of an account). Waiting on the user's Azure-side setup (docs/SIGNING.md); then `.uild.ps1 -Version x.y.z -TrustedSigning` produces signed kits.
- Elevated capture of 0.9.1: SDK rows present in the app (Tctl/Tdie 56.5 °C, Core #0–#15, cHTC 89 °C). Elevated tests all pass; gotm.exe --ryzen-probe Init OK (59 °C).
- User spotted the ACPI zone \_TZ.TZ10 at a constant 16.9 °C: a 290 K firmware placeholder. sensors.go now shows zones < 20 °C as a "placeholder, not a sensor" note (thermalPlaceholder + test).
- Release kit 0.9.2 built from this state; 0.9.0 (SDK broken in-app) and 0.9.1 (placeholder shown as a temperature) superseded.
- The machine-wide SDK switch is left OFF (as found); the user turns it on in Settings while elevated for everyday use.

## Status (2026-10-24) — v0.9.1 (elevated checks done; SDK-in-app fix)
- tools\elevated-check.ps1 ran from the user's elevated window: all elevated tests pass (service start/restart/stop via ServiceControl on a temporary SYSTEM service, KillProcess on its SYSTEM child + stale-start refusal, priority/affinity/suspend/resume/end, Ryzen SDK 47–52 °C, 16 cores). AMD's own sample app also reads fine.
- Found: the app's SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32) (0.8.0 hardening) makes AMD's Device.dll LoadLibraryEx(LOAD_WITH_ALTERED_SEARCH_PATH) fail (error 87) → "AMD SDK Init failed" in the elevated app only. Proven with GOTM_SDK_EMULATE (dlldirs FAIL / comsec PASS / both FAIL) and `gotm.exe --ryzen-probe`. Fix: main.go uses SetDllDirectory("") (drops CWD only); audit: every DLL load in gotm/walk/win/wingoes is NewLazySystemDLL.
- Release kit 0.9.1 built (tests pass): dist\release\gotm-0.9.1\ (setup 7,209,984 B, portable 4,633,235 B). 0.9.0 superseded.
- Open: user confirms the elevated 0.9.1 capture shows SDK rows; binaries unsigned; installer's own elevated run is the user's.

## Status (2026-10-24) — v0.9.0 (the last open limits)
- High contrast: `theme.go` builds the palette from system colours when a HC theme is on (SPI_GETHIGHCONTRAST), live re-theme on WM_SYSCOLORCHANGE/WM_THEMECHANGED (app.go retheme: composites, labels, line edits, tables). `GOTM_HIGH_CONTRAST=1` forces it for testing; captures of Performance/Processes/Power/Settings look right.
- Screen readers: `internal/ui/uia.go` = UI Automation provider (raw COM vtables, no cgo, UseComThreading) for every canvasView with `acc`: items registered via addItem/addText during paint become elements (Name, ControlType, rect, Invoke/SelectionItem/Toggle, focus events). Sidebar, header, footer, Performance (+GPU body), Settings, Recorder, drive strip covered; native tables named (nameTable). Verified with a PowerShell UIAutomationClient: 69 elements on Performance, Invoke on "Processes" navigated. Sidebar/footer/drive strip now keyboard-operable (canvasKey).
- AMD GPU sensors: `internal/metrics/adl.go` binds atiadlxx.dll (ADL2_New_QueryPMLogData_Get, OD5 fallback), adapters matched by PCI bus (ADL vendor id is decimal 1002; iEnumConnectedAdapters must be 0 or an iGPU without a monitor is missing). Live: iGPU 39 °C gfx / 45 °C SoC, 600 MHz, mem 3000, 1.14 V, APU package power. Shown on the GPU card and as per-GPU groups in Power & Freq; APU CPU temp/power as a CPU fallback when the driver reports it (not on this 7950X3D).
- Tree view: list-view indent via LVN_GETDISPINFO hook above Walk (tables.go indentRows) — icons move with names.
- Elevated checks: `internal/metrics/elevated_test.go` (temporary SYSTEM service from the test binary, ServiceControl start/restart/stop, KillProcess on a SYSTEM child, stale-start refusal, all process actions, Ryzen SDK reading) + `tools/elevated-check.ps1` (one UAC prompt, log + elevated Power & Freq capture; restores the HKLM SDK switch).
- Release kit built and verified: dist\release\gotm-0.9.0\ (setup 7,205,888 B, portable 4,629,498 B, README.txt, SHA256SUMS.txt); test-build.ps1 PASS; UIA check on the shipped exe. Elevated self-tests NOT executed: the UAC prompt was cancelled/timed out twice; user runs tools\elevated-check.ps1 once. Review fixes applied (see changelog). Installer test flake root-caused (COM thread affinity in createShortcut).
- Version 0.9.0 (main.go, build.ps1). Docs: README (Accessibility section, data sources, limits), docs/README-user.txt, docs/REVIEW-0.8.md (0.9.0 table).

## Status (2026-10-24) — v0.8.0 (360 review + distribution)
- Release kit: `dist\release\gotm-0.8.0\` = gotm-0.8.0-setup.exe (own Go installer, tools/setup: Program Files, Start menu, Apps & features, /S /desktop /D=), portable zip, README.txt (end users), SHA256SUMS.txt; THIRD-PARTY-NOTICES.txt generated by tools/notices and shipped in both. Inno Setup dropped.
- 360 review (3 independent reviewers) → docs/REVIEW-0.8.md. Fixed: callback-exhaustion crash (~30 min), elevated Uninstall via cmd/HKCU/%windir% (admin escalation), End tree on reused PIDs, PID-reuse-safe actions, critical-process guard, elevated writes in %APPDATA% (SDK switch + marker → HKLM, internal/safepath), scheduled tasks missing (XML), Priority menu dead, >64 CPUs, drive temps, NVML waking dGPU, disk freeze, disk active time, small-screen layouts, tables turning white, plus ~25 minor.
- Tests: full suite passes incl. new installer, safepath, actions, uninstall, signer, startup XML, drive temp, D3DKMT address tests. Visual checks at default and 1000×560.
- NOT done live: elevated install/uninstall run of setup.exe, elevated process/service actions, AMD SDK while elevated. Unsigned binaries (SmartScreen will warn).
- Incident: a config test wrote the real %APPDATA%\gotm\config.json while Dir() moved to KnownFolderPath; file reset to defaults (user's window size/columns/sort/alerts lost). Tests now use OpenAt(tempdir).

## Status (2026-10-14) — v0.7.0 (360 polish)
- Shared readability, toolbar layout, accessible names/disabled states, keyboard focus and activation; sidebar advanced tools now labelled Insights.
- Stable sorting/selection, cached connection filtering, loading/no-match feedback, collapsed sensor search and continuous min/max tracking.
- Atomic settings persistence, validation, failure rollback, slice isolation, and saved process-sort preservation.
- Recorder replay/cancellation/clear/keyboard fixes; path-based disk selection, root errors and partial results.
- Build stops on native errors, restores environment/location, stamps app and Windows metadata consistently; installer removes only its installed files.
- Verified: complete staged build (vet, full tests, executable and portable zip), build-failure test, version metadata, independent review. See docs/POLISH.md.
- Live UI checks stopped on physical Escape: final native keyboard and all-page/DPI checks remain uncompleted. No destructive actions or optional SDK activation tested. Inno Setup unavailable.
- dist/gotm.exe and gotm-0.7.0.exe are the release; open old windows were preserved. Restart to load the updated code.

## Status (2026-10-12) — v0.6.0 (polish pass)
- Every table: readable header captions, dark context menus, spare width goes to the main text column, search placeholders that stay visible with focus (Ctrl+F, Esc, ↓).
- Keyboard: Ctrl+1…0 pages, Ctrl+, Settings, Ctrl+F search, F5 reload (keyRouter pre-translate handler; Walk's ShortcutActions never fire for native list views). List shown in Settings and README.
- Processes: program icons, Priority menu button (+ right-click ▸ Set priority) replacing the blank combo box, tooltips on toolbar buttons; focus goes to the table on every page switch.
- Performance: compact CPU card caption (GHz · W · °C), scrollable GPU process list, GPU facts no longer repeat on-screen numbers.
- Power & Freq: Temperatures → Clocks → Powers → Voltages → Utilization (folded by default); clocks no longer red.
- Flight Recorder: chart fits what has been recorded until the range fills; seconds on short spans. Disk Space: "% used" on drive cards. gotm reopens the last page.
- Verified by window captures (PrintWindow) and a guarded keystroke test (Down, Shift+F10, Ctrl+F + typing, Esc, Ctrl+4).

## Status (2026-10-12) — v0.5.0
- GPU overhaul: one card per adapter (DXGI + PDH, LUID-keyed), per-engine utilization graphs (Overall/Engines toggle), dedicated and shared memory history, facts (NVIDIA clocks/power/temp/fan via NVML; driver, date, PCI location), per-process video-memory list. Verified live: RTX 5080 (GPU 0) and Radeon iGPU (GPU 1).
- CPU clocks include boost (Processor Frequency x % Processor Performance).
- Note: an older elevated gotm instance may still be running — relaunch dist\gotm.exe to see these changes.

## Status (2026-10-12) — v0.4.0
- New: optional AMD Ryzen Master Monitoring SDK reader (`internal/metrics/ryzensdk.go`): Tctl/Tdie, per-core temperature, effective clocks, PPT/TDC/EDC, VDD/SoC power, voltages. Opt-in toggle in Settings; sensor tree + Performance "CPU temperature" prefer it over LibreHardwareMonitor.
- Settings page now scrolls (the Flight recorder and action buttons were clipped below the fold at 800 px).
- SDK extracted without installing it: `third_party/RyzenMasterSDK-msi` (headers, docs, sample, Platform.dll/Device.dll 3.1.1.5478, AMD-signed). Binding follows the documented vtable order and is tested against an in-memory fake (struct layout, calls, decode, signature check, crash marker).
- NOT verified live: the SDK needs an elevated process and its Device.dll creates a kernel-driver service `AMDRyzenMasterDriverV32` (this PC has V27/V28/V31 from Ryzen Master/Performance Profile Client; V32 is absent) — awaiting the user's go-ahead.

## Status (2026-10-11)
- v0.3.0: dark owner-drawn UI with sidebar navigation, resource cards, anti-aliased graphs, native dark tables.
- Pages: Performance, Processes (flat/tree/group), Startup apps, Services; **PRO**: Power & Freq (sensor tree, live/min/max), Flight Recorder, Connections, Installed Apps, Drivers, Disk Space; Settings.
- Flicker fixed and measured: ~75 fps screen sampling per page, content never collapsed in any frame.
- Tests pass: config (incl. BOM), metrics on the live machine (connections, apps, drivers, drive health, topology, disk scan, recorder, sensors, tree).
- Verified by real-window capture: every page renders with live data on this machine.
- Packaging: build.ps1 builds exe + portable zip. Inno installer script written, NOT compiled (Inno Setup 6 not installed).

## Not verified (need an interactive/elevated session)
UAC relaunch, service start/stop, startup enable/disable, end task / priority / affinity, uninstall, tray notification.

## Layout
`main.go`, `internal/{metrics,ui,config}`, `winres/` + `tools/genicon`, `docs/FEATURES.md`, `installer/gotm.iss`, `build.ps1`.
