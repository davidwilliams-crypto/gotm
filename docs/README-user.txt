gotm — a native task manager for Windows
=======================================

Requirements
------------
Windows 10 or Windows 11, 64-bit (x64). Nothing else to install.

Installing
----------
Installer:  run gotm-<version>-setup.exe and approve the Windows prompt. gotm is
            installed for all users in "C:\Program Files\gotm", with a Start menu
            shortcut. Run it again later to upgrade in place.
            Silent install for IT deployment:   gotm-<version>-setup.exe /S
            Also add a desktop shortcut:        gotm-<version>-setup.exe /desktop
            Custom folder:                      gotm-<version>-setup.exe /D=C:\Protected\gotm
            Custom folders and their parents must have trusted ownership and
            protection against standard-user changes. Setup rejects unsafe or
            redirected paths, including during upgrades.

Portable:   unzip gotm-<version>-portable.zip anywhere and run gotm.exe.
            Settings are stored per user in %APPDATA%\gotm either way.

"Windows protected your PC"
---------------------------
gotm is not code-signed yet, so Microsoft Defender SmartScreen may warn the
first time it runs on a computer. Check that the file's SHA-256 matches
SHA256SUMS.txt on the GitHub release page, then choose "More info" > "Run
anyway". Stop if the checksum differs. (For a downloaded zip you can also
right-click it > Properties > Unblock before extracting.)

Using it
--------
- The sidebar lists the pages. Ctrl+1 … Ctrl+0 jump between them, Ctrl+F
  searches the current page, F5 reloads it. Press Ctrl+Shift+U for Users,
  Ctrl+Shift+H for App history and Ctrl+Shift+D for Diagnostics.
- Ctrl+N opens Run new task. Quote a program path containing spaces. A task
  launched from elevated GOTM inherits administrator rights. Ctrl+Shift+R
  offers to restart Windows Explorer, including when the shell is missing.
  Save file operations first. Explorer windows can close during a restart.
- Ctrl+T toggles Always on top for this session. On Processes, F6 freezes
  or resumes the list. F5 resumes it and requests a fresh reading. Recording
  and alerts continue during a freeze. Choose the individual targets before
  ending, suspending or resuming processes grouped by name.
- Users shows Windows sessions. Double-click a row to inspect its processes.
  Select All users on Processes to remove the session filter.
- Network shows observed TCP and UDP bytes per second when Windows grants
  trace access. The rate refreshes at most once per second. Short-lived
  processes and buffered events can make totals differ from adapter rates.
  An unavailable counter reads n/a. GPU shows the busiest engine per process.
- Diagnostics lists unresponsive visible windows and recent Windows
  Application errors and hangs. A suspended window can appear unresponsive.
  Double-click a current hang to analyze its wait chain. On Processes,
  right-click an individual app to inspect thread dependencies. Windows
  may deny access to some threads. A blocked thread can be normal.
- Save diagnostic minidump on the Processes context menu writes a filtered
  stack snapshot under %LOCALAPPDATA%\gotm\Diagnostics. Use a standard
  GOTM session and choose a visible, non-elevated desktop app you own.
  Windows components are excluded. The app may pause briefly. Diagnostics
  can include private data. They stay local until you delete them.
- Startup impact shows the most recent recorded Windows slowdown in 30 days
  for a matching executable. When available, a CPU estimate uses time seen
  during the first minute after sign-in. Low is below 300 ms, medium is
  300 to 1000 ms, and high exceeds 1000 ms. This estimate excludes disk I/O.
  Unmatched entries show Not measured. Use F5 to refresh.
- Flight Recorder starts stopped each time gotm launches. Select "Start
  recording" on its page, press Space on the chart, or click "REC off" in the
  status bar to begin. The disk-saving setting does not start recording.
- Ending tasks, controlling services and changing startup entries for other
  users needs administrator rights: click "Run as administrator" in the
  bottom-right corner and gotm restarts elevated.
- Power & Freq shows clocks, drive health, GPU temperatures/clocks/power
  (NVIDIA and AMD, read from the graphics driver you already have) and, where
  Windows exposes it, CPU package power.
  The optional AMD Ryzen Master Monitoring SDK can provide CPU readings
  on Ryzen systems. Use Settings > AMD Ryzen sensors as administrator.
  GOTM installs no sensor drivers. The LibreHardwareMonitor integration
  is inactive in this build.
- Accessibility: every page works with the keyboard alone (Tab, arrows,
  Enter), screen readers such as Narrator read the cards, charts captions and
  settings, and a Windows high-contrast theme is used as soon as it is on.

Use gotm as Windows Task Manager
-------------------------------
Install gotm first, open its installed copy and choose "Run as administrator".
In Settings > Windows Task Manager, select "Replace Task Manager". This applies
to every user on the PC. Task Manager launches, including Ctrl+Shift+Esc, open
gotm's Processes page. Replacement stays off until you enable it explicitly.

Select "Restore Windows Task Manager" there to turn it off. Uninstall restores
gotm's own routing before deleting its files. Other programs' replacements and
launch filters are preserved; restore those through their own program first.
Portable copies cannot enable replacement.

If the running copy does not respond to a Task Manager launch within
1.5 seconds, GOTM opens a separate recovery window. Other repeat launches
wait up to four seconds. You can also run gotm.exe --recovery directly.
It can refresh the task list, end an individual task, launch a program or
restart Explorer without opening GOTM settings or recordings.

If gotm cannot open, run this in an administrator PowerShell window (use your
actual folder if you installed to a protected custom location):
  & 'C:\Program Files\gotm\uninstall.exe' /taskmanager=off
This also works if gotm.exe is missing.

Privacy
-------
GOTM uses local Windows counters. The network meter collects byte counts by
process ID. App history totals CPU time, I/O and network use observed while
GOTM runs, including applications that have exited. Choose today, 7 days
or 30 days by UTC calendar day. Last seen uses local time. Peak memory
is the largest combined working set observed for one image path. Read
and write totals include non-disk I/O. Older data may lack this split.
GOTM can miss apps that start and exit between observations, and activity
while GOTM is closed. Saving is off by default.
Save 30 days stores daily totals, executable names and paths in
%APPDATA%\gotm\app-history.json. Disabling saving leaves earlier data on
disk. Clear history clears both live and saved totals.
The Flight Recorder captures only after you start it manually for the current
app session. It keeps its history in memory unless you turn on "Keep recording
on disk" (stored in %APPDATA%\gotm). Saved history can be viewed before starting
a new recording.

Removing
--------
Settings > Apps > gotm > Uninstall (or run "C:\Program Files\gotm\uninstall.exe").
Uninstall asks whether to delete your settings too; it never deletes files
it did not install. Portable copy: just delete the folder.

Third-party software
--------------------
THIRD-PARTY-NOTICES.txt lists the open-source components gotm is built from and
their licenses.
