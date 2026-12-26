# GOTM 0.9.14-preview on Windows 11

**Passed on Windows 11 Pro x64 build 26300 · 13 December 2026**

The unsigned installer upgraded an existing 0.9.13-preview installation in Program Files. GOTM closed normally before setup and reopened afterward. The existing Windows Task Manager replacement setting was preserved. Launching Taskmgr.exe returned to the Processes table in the original GOTM window, with a row accessible to Windows UI Automation.

## Deployment checks

| Check | Result |
| --- | --- |
| Installed program, notices and user guide | All three matched the portable ZIP by SHA-256 |
| Uninstaller | Matched the tested setup executable by SHA-256 |
| Windows registration | Apps entry, display version, uninstall command and Start menu shortcut matched |
| Repeat launches | Users, App history, Diagnostics and Processes opened in the original window |
| Accessibility | Windows UI Automation exposed 14 keyboard-focusable sidebar pages, four named tables and individual process rows |
| Package lifecycle | Upgrade, restore with a missing executable, repair and removal passed using the exact payload in temporary folders with test registry keys |

## Recovery and diagnostics

The recovery drill blocked the message thread of a disposable application while two workers exercised 64 MiB of memory. An initial run reached a selectable process row after 4.15 seconds. After shortening the Task Manager acknowledgement timeout to 1.5 seconds, two runs reached a selectable row in 1.75 and 1.65 seconds. Ordinary repeat launches retain a four-second timeout.

The wait-chain check inspected all 17 threads of the test application. A stale process identity was rejected. The filtered diagnostic minidump passed its format and filter checks and was removed. Capture is limited to a visible, non-elevated application owned by the current desktop user. The user guide explains the local storage location and privacy implications.

The elevated TCP loopback test transferred 2 MiB in each direction. It checked attribution to the test process, a positive rate, rejection of a simulated reused PID and trace shutdown. The standard session correctly displayed unavailable data when Windows denied tracing. The test did not validate live UDP or IPv6 attribution.

## Installed application measurements

The probe measured the installed window's message loop on a 32-logical-processor PC. The measurements are short observations on this machine. The 95th percentile reports how long 95% of probes took to complete.

| Extra CPU workers | Probe duration | Samples | 95th percentile | Maximum | Peak working set | Timeouts |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 0 | 10 s | 195 | 2.47 ms | 22.00 ms | 68.1 MiB | 0 |
| 16 | 10 s | 182 | 6.53 ms | 99.54 ms | 68.3 MiB | 0 |
| 24 | 6 s | 106 | 10.07 ms | 85.01 ms | 69.1 MiB | 0 |

GOTM averaged 0.16% of total host CPU during the baseline. With 24 workers running, a direct launch of the installed recovery window populated 490 rows in 973 ms. This direct launch bypasses the repeated-launch timeout. The probe closed only the recovery window and verified that the original window remained responsive.

The App history benchmark took about 121 microseconds per 1,500-process update with zero measured allocations per update after warm-up. The fixture used one shared executable path. Tests covered date ranges, read and write totals, simultaneous peak working set, unavailable samples, persistence and clearing.

## Test coverage and limits

The counted Windows run passed 379 top-level tests and skipped six. The packaged lifecycle and elevated loopback tests passed separately, for **381 passed, four skipped and zero failed**. The four unverified checks cover protected Windows processes, elevated service control, elevated process actions and the elevated Ryzen SDK. Go vet, lint on the changes, build failure checks and targeted race tests passed. The race run kept the existing Walk compatibility exception for pointer checks in Tailscale dependencies.

The live deployment was an in-place upgrade on one PC. Clean-machine installation, live uninstall, Explorer restart, a full Narrator walkthrough, mixed-DPI operation and system-wide memory exhaustion were not exercised. The routing check launched Taskmgr.exe directly. It did not synthesize the physical keyboard shortcut.

## Repeating the deployment checks

Use a fresh 64-bit PowerShell session from the repository root. The first command verifies the installed package. The second also navigates the running copy and exercises the existing Task Manager route. Neither command changes the routing setting. The third runs a temporary network test and may show a UAC prompt.

```powershell
.\tools\test-windows11.ps1 -Kit .\dist\preview\gotm-0.9.14
.\tools\test-windows11.ps1 -Kit .\dist\preview\gotm-0.9.14 -ExercisePages
.\tools\test-network.ps1
```

For the disposable recovery drill, run the following in a standard session.

```powershell
$env:GOTM_RECOVERY_STRESS = '1'
try {
    go test -count=1 -v -run '^TestStalledPrimaryRecovery$' ./internal/ui
} finally {
    Remove-Item Env:\GOTM_RECOVERY_STRESS -ErrorAction SilentlyContinue
}
```

## SHA-256 identifiers

| Artifact | SHA-256 |
| --- | --- |
| Installed gotm.exe | `4af67a769011329e40022bc7d5cd25dd2666fb7ef4dd21ee7ac171489d765267` |
| Setup | `e395cf1aa9766553c95e302b5b71e93c907f568453ea0344d67f3733e8be0c8f` |
| Portable ZIP | `63db482d87825c4b3349f8a714b511021dcd91961d83965636c6964d63b79e32` |
