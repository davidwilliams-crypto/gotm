# Next

## Material 3 design (2026-12-26, merged to main)
- [?] Colour engine and schemes (internal/material), dark, light and high contrast (internal/ui/theme.go)
- [?] Navigation, buttons, cards, tables, headers and search bars
- [?] Performance, Settings, Disk space and Flight recorder pages
- [?] Appearance settings: theme and colour, applied live
- [?] Commit the redesign and the second pass on design/material3
- [?] Merge to main, push, install on this PC (0.9.14-preview from 1a00b05)
- [ ] Look it over in the installed app
- [?] Toolbars that wrap in narrow windows (internal/ui/grid.go), clearer selected row in light theme
- [?] Second pass: scroll bars, dialogs, empty states, check marks, disk and GPU facts, share bars, small windows (internal/ui)
- [?] Connections columns, graph labels, high-contrast dialog buttons (internal/ui)
- [?] Live switch to light and to System, recording with a chart, 100% scaling (emulated)
- [?] Protected window messages in gotm's own code (internal/ui/sendptr.go)
- [?] Rare crash of the UI tests (their message pumps)
- [ ] Decide: remove the same weakness from the Walk library (also on main, never seen to fail in the app). Two parts: its SendMessage calls with stack variables, and the PeekMessage check in the loop that runs dialogs (arePostedMessagesPending). Needs a fork of github.com/tailscale/walk and win, or a fix sent upstream
- [ ] Check with Narrator, on a real 100% screen and across screens with different scaling
- [ ] Sidebar sometimes left empty after another program captures the window with PrintWindow (old version too)

## 0.9.14 (2026-12-26)
- [?] Users, App history and Diagnostics pages, network rates, startup impact (internal/ui/insights.go, internal/metrics)
- [?] Recovery window and launch routing (internal/ui/recovery.go, instance.go, internal/metrics/recovery.go)
- [?] Wait chains and filtered minidumps (internal/metrics/wait_chain.go, app_minidump.go)
- [?] Preview/release build modes and kit checks (build.ps1, tools/test-*.ps1, tools/setup/kit_test.go)
- [?] Committed and merged to main
- [?] Push main to GitHub
- [?] Publish 0.9.14 on GitHub (unsigned; tag v0.9.14 on fad6307)
- [ ] Sign the next release (needs the Azure item below; then `build.ps1 -Release -TrustedSigning`)
- [ ] Not covered yet: clean-machine install, live uninstall, Explorer restart, full Narrator pass, mixed DPI, live UDP/IPv6 attribution
- [ ] Decide on the three layouts in docs/interface-mockups.html

## Artwork (2026-11-14)
- [?] New app icon at eight native sizes (internal/art, tools/genicon, winres)
- [?] Sharp sidebar logo, placeholder for icon-less programs, Meridian table check boxes
- [?] Icon design: three rising bars (your choice over the usage line)
- [ ] Tell Claude which other artwork still looks wrong (nav glyphs are Windows' Segoe Fluent Icons; table headers and search boxes are native)
- [?] Release kit 0.9.12 built (unsigned): dist\release\gotm-0.9.12
- [?] Artwork committed (49dd215), v0.9.12 tagged and published
- [ ] Run gotm-0.9.12-setup.exe once (install, open, uninstall)

## Meridian design (2026-11-13)
- [?] Meridian dark palette, radii, buttons, selection and status tints across every drawn page (internal/ui)
- [?] Contrast and radius tests (internal/ui/meridian_test.go); UI test suite passes
- [?] Geist Regular/SemiBold bundled with tabular digits, licence in the notices (internal/ui/fonts, fonts.go, tools/fonts)
- [?] Release kit 0.9.11 built (unsigned): dist\release\gotm-0.9.11
- [?] v0.9.11 tagged and published as a GitHub Release
- [ ] Run gotm-0.9.11-setup.exe once (install, open, uninstall)
- [?] Light theme following the Windows app mode (done in Material 3)
- [?] Native table headers, search boxes and column rules (done in Material 3)
- [ ] Decide: sentence-case page names ("Flight recorder", "Installed apps", "Disk space") per Meridian
- [ ] Rail-card channel bars, the surface-ink emphasis panel, and native menus
- [ ] Card padding and grid gaps to the Meridian spacing scale (touches the layout tests)

## v0.9.0 — the last open limits
- [?] High-contrast palette from system colours, live re-theme (theme.go, app.go retheme)
- [?] UI Automation provider for the drawn surfaces + keyboard on sidebar/status bar/drive strip (uia.go, widgets.go, keys.go)
- [?] AMD GPU/APU sensors via the driver's ADL (adl.go), per-GPU groups in Power & Freq, GPU card facts
- [?] Process tree: native indent so icons follow the names (tables.go indentRows)
- [?] Elevated live checks ran on this PC (2026-10-24): service control, SYSTEM process, process actions, Ryzen SDK all pass; found + fixed the SetDefaultDllDirectories/SDK conflict
- [?] Confirmed: elevated 0.9.1 capture shows Tctl/Tdie 56.5 °C + 16 core temperatures + cHTC (2026-10-24)
- [?] ACPI placeholder zone (constant 290 K / 16.9 °C) shown as a note, not a temperature (0.9.2)
- [?] Release kit 0.9.2 (build.ps1 -Version 0.9.2) delivered: dist\release\gotm-0.9.2\ (setup, portable, README, SHA256SUMS); 0.9.0/0.9.1 superseded

## v0.8.0 — 360 review and distribution
- [?] Independent 3-way review; all Critical/Important fixed, most Minor (docs/REVIEW-0.8.md)
- [?] Self-contained installer (tools/setup) + notices + end-user README + checksums (dist\release\gotm-0.8.0)
- [ ] Run gotm-0.8.0-setup.exe once on a real PC (needs an administrator prompt): install, open from Start, uninstall
- [?] Build-side signing ready: `build.ps1 -TrustedSigning` + signing.json + tools/get-signing-client.ps1 + docs/SIGNING.md (2026-10-24)
- [ ] Azure side (user): subscription, Trusted Signing account (East US), organisation identity validation, certificate profile, Certificate Profile Signer role, sign in, fill signing.json, then build signed
- [?] High-contrast support and screen-reader exposure for the owner-drawn pages — done in v0.9.0

## Follow-up after v0.7.0 polish
- [x] Shared readability/layout, loading and no-match states, stable sorting and selection
- [x] Atomic settings and recorder/disk reliability fixes
- [x] Keyboard controls and regression coverage for Performance, Settings and Recorder
- [x] Release vet/tests/build, portable package and version verification
- [ ] Resume live UI verification when requested: final Tab/focus/activation, all pages and compact/DPI layouts (Computer Use was stopped with Escape)
- [x] Compile installer when Inno Setup 6 is available — superseded: own Go installer in v0.8.0
- Details and limits: docs/POLISH.md

## Build plan (from the TMOG breakdown)
- [?] 1. Pick the stack — Go, native Win32 via Walk
- [?] 2. Feature spec — docs/FEATURES.md (edit the Keep/Change/Drop column)
- [?] 3. Metrics core
- [?] 4. 1-second sampler with history ring buffer
- [?] 5. Native UI
- [?] 6. Actions — end task/tree, priority, affinity, suspend/resume, open location, run-as-admin
- [~] 7. Your customizations — palette, columns, metrics and pages are single-place edits; your actual changes still to come
- [?] 8. Package — build.ps1 release kit: installer, portable zip, notices, checksums

## Ryzen temperature (AMD Monitoring SDK)
- [?] Extract the SDK (admin install `/a`, no system change) and read headers/sample
- [?] Go binding + sensor-tree integration + Settings toggle + tests (ryzensdk.go)
- [?] Settings page scrolling
- [~] Live check, elevated: TestElevatedRyzenSDK via tools/elevated-check.ps1 (v0.9.0); comparing Tctl with Ryzen Master side by side is still the user's call
- [ ] Decide how the SDK gets installed for real (AMD installer vs. extracted folder + registry key `HKLM\SOFTWARE\AMD\RyzenMasterMonitoringSDK\InstallationPath`)

## Polish pass (v0.6.0)
- [?] Readable headers, dark menus, flex column, search hints, shortcuts, focus
- [?] Processes icons, priority menu, tooltips; Performance CPU card + GPU list scroll; sensor order; recorder auto-fit; disk % used; reopen last page
- [?] Process tree: icons sit at the left edge while names are indented — fixed in v0.9.0 (LVN_GETDISPINFO indent hook)

## GPU page
- [?] Per-adapter cards, engine graphs, memory graphs, per-process memory, NVML sensors
- [?] AMD iGPU clock/power/temperature via AMD ADL — done in v0.9.0 (adl.go)
- [ ] GPU page: scroll the process list (shows ~4-7 rows today)

## Requested follow-ups
- [?] Process tree view
- [?] Native Windows application instead of a local web server
- [?] Redesign inspired by TMOG (dark theme, sidebar, cards, smooth graphs)
- [?] Fix refresh blink (measured: no collapsed frames)
- [?] All PRO pages: Power & Freq, Flight Recorder, Connections, Installed Apps, Drivers, Disk Space

## Verification still owed
- [ ] Run as administrator from the footer chip and confirm the elevated window
- [~] Try service Start/Stop, End task / priority / affinity — covered elevated by elevated_test.go (v0.9.0); startup enable/disable still manual
- [ ] Try Uninstall… on a throwaway app (it only launches the app's own uninstaller after a confirmation)
- [x] Compile installer\gotm.iss once Inno Setup 6 is installed — superseded by the Go installer
- [ ] Decide on the open items in docs/FEATURES.md

## Ideas from the TMOG analysis (not built)
- [ ] JSON skins (palette, typography, which cards show) — gotm's palette is already one struct
- [ ] Pop-out mini window (always-on-top) and deep links per page (--tab exists)
- [ ] App history from the SRUM database (per-app CPU/network over days)
- [ ] Users page (WTS sessions reader already exists)
- [ ] WinVerifyTrust signature check for processes / startup / drivers
