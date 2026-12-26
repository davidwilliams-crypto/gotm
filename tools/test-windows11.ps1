# Check an already installed preview. Never installs or alters Task Manager routing.
# -ExercisePages opens selected GOTM pages and invokes the existing Task Manager
# route. Use only with GOTM running in a standard interactive session.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Kit,
    [switch]$ExercisePages
)
$ErrorActionPreference = 'Stop'
$os = Get-CimInstance Win32_OperatingSystem
if ($os.Caption -notmatch 'Windows 11' -or -not [Environment]::Is64BitProcess) { throw 'Run on Windows 11 with 64-bit PowerShell.' }
Write-Host "$($os.Caption) build $($os.BuildNumber)"
$root = (Resolve-Path -LiteralPath $Kit).Path
& "$PSScriptRoot\test-release.ps1" -Kit $root -UnsignedPreview
$version = (Split-Path $root -Leaf) -replace '^gotm-',''
$registration = Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\gotm'
$dir = $registration.InstallLocation
$exe = Join-Path $dir 'gotm.exe'
$helper = Join-Path $dir 'uninstall.exe'
if ($registration.DisplayVersion -ne "$version-preview" -or $registration.UninstallString -ne ('"' + $helper + '" /uninstall')) { throw 'Incorrect uninstall registration.' }
$zip = [IO.Compression.ZipFile]::OpenRead((Join-Path $root "gotm-$version-portable.zip"))
try {
    foreach ($name in @('gotm.exe','README.txt','THIRD-PARTY-NOTICES.txt')) {
        $inputStream = $zip.GetEntry($name).Open()
        try { $hash = (Get-FileHash -InputStream $inputStream -Algorithm SHA256).Hash } finally { $inputStream.Dispose() }
        if ((Get-FileHash -LiteralPath (Join-Path $dir $name) -Algorithm SHA256).Hash -ne $hash) { throw "Installed $name does not match ZIP" }
    }
} finally { $zip.Dispose() }
if ((Get-FileHash -LiteralPath $helper).Hash -ne (Get-FileHash -LiteralPath (Join-Path $root "gotm-$version-setup.exe")).Hash) { throw 'Helper mismatch.' }
$lnk = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'gotm.lnk'
if (-not (Test-Path -LiteralPath $lnk)) { throw 'Start menu shortcut missing.' }
$shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($lnk)
if ($shortcut.TargetPath -ne $exe -or $shortcut.Arguments -or $shortcut.WorkingDirectory -ne $dir) { throw 'Start menu shortcut mismatch.' }
Write-Host "PASS installed payload and uninstaller hashes, Apps registration and Start menu for $version-preview"
if (-not $ExercisePages) { return }

$ifeo = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\taskmgr.exe'
if ((Get-ItemPropertyValue -LiteralPath $ifeo -Name Debugger) -ne ('"' + $exe + '" --task-manager --')) { throw 'GOTM routing is not enabled for this installation. Routing left untouched.' }
$processes = @(Get-Process -Name gotm | Where-Object { $_.Path -eq $exe -and $_.SessionId -eq [Diagnostics.Process]::GetCurrentProcess().SessionId })
if ($processes.Count -ne 1 -or -not $processes[0].Responding -or $processes[0].MainWindowHandle -eq 0) { throw 'Expected one responsive, visible GOTM window.' }
$primary = $processes[0]
# The managed AutomationElement wrapper can expose a native list as a bare
# Pane when a PowerShell host lacks its managed client-side proxies. Ask
# the Windows UI Automation COM client for the native list and row roles.
if (-not ('GotmTableProbe' -as [type])) {
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class GotmTableProbe {
    // Slots follow UIAutomationClient.h. All calls use standard HRESULT
    // translation and the default COM reference lifetime.
    [ComImport, Guid("30cbe57d-d9d0-452a-ab13-7ac5ac4825ee"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IAutomation {
        void Skip1_0(); void Skip1_1(); void Skip1_2();
        IElement ElementFromHandle(IntPtr hwnd);
        void Skip2_0(); void Skip2_1(); void Skip2_2(); void Skip2_3(); void Skip2_4(); void Skip2_5(); void Skip2_6();
        IWalker ControlViewWalker();
    }
    [ComImport, Guid("d22108aa-8ac5-49a5-837b-37bbb3d7591e"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IElement {
        void Skip1_0(); void Skip1_1(); void Skip1_2(); void Skip1_3(); void Skip1_4(); void Skip1_5(); void Skip1_6(); void Skip1_7(); void Skip1_8(); void Skip1_9(); void Skip1_10(); void Skip1_11(); void Skip1_12(); void Skip1_13(); void Skip1_14(); void Skip1_15(); void Skip1_16(); void Skip1_17();
        int ControlType();
        void Skip2_0();
        [return:MarshalAs(UnmanagedType.BStr)] string Name();
        void Skip3_0(); void Skip3_1(); void Skip3_2();
        int KeyboardFocusable();
    }
    [ComImport, Guid("4042c624-389c-4afc-a630-9df854a541fc"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    interface IWalker {
        void Skip1_0();
        IElement FirstChild(IElement e);
        void Skip2_0();
        IElement NextSibling(IElement e);
    }
    delegate bool Child(IntPtr child, IntPtr state);
    [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr parent, Child callback, IntPtr state);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr child);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr child, System.Text.StringBuilder name, int size);
    public static bool Check(IntPtr parent, string name, bool needsRow) {
        var handles = new System.Collections.Generic.List<IntPtr>();
        EnumChildWindows(parent, delegate(IntPtr child, IntPtr state) {
            var cls = new System.Text.StringBuilder(80);
            if (IsWindowVisible(child) && GetClassName(child, cls, cls.Capacity)>0 && cls.ToString()=="SysListView32") handles.Add(child);
            return true;
        }, IntPtr.Zero);
        foreach (var h in handles) if (CheckList(h,name,needsRow)) return true;
        return false;
    }
    static bool CheckList(IntPtr hwnd, string name, bool needsRow) {
        var clsid = new Guid("ff48dba4-60ef-4201-aa87-54103eef594e");
        var client = (IAutomation)Activator.CreateInstance(Type.GetTypeFromCLSID(clsid,true));
        var element = client.ElementFromHandle(hwnd);
        if (element == null || element.ControlType()!=50008 || element.Name()!=name || element.KeyboardFocusable()==0) return false;
        if (!needsRow) return true;
        var walk=client.ControlViewWalker();
        var child=walk.FirstChild(element);
        // Headers and scrollbars precede the first list item. Never read row text.
        for (int i=0; i<16 && child!=null; i++) {
            if (child.ControlType()==50007 || child.ControlType()==50029) return true;
            child=walk.NextSibling(child);
        }
        return false;
    }
}
'@
}
foreach ($tab in @('users','history','diagnostics','processes')) {
    $watch = [Diagnostics.Stopwatch]::StartNew()
    if ($tab -eq 'processes') {
        $second = Start-Process -FilePath (Join-Path ([Environment]::SystemDirectory) 'Taskmgr.exe') -WindowStyle Hidden -PassThru
    } else {
        $second = Start-Process -FilePath $exe -ArgumentList "--tab=$tab" -WindowStyle Hidden -PassThru
    }
    if (-not $second.WaitForExit(8000) -or $second.ExitCode -ne 0) { throw "Repeat launch did not acknowledge $tab" }
    $title = @{users='Users';history='App history';diagnostics='Diagnostics';processes='Processes'}[$tab]
    do {
        $ready = [GotmTableProbe]::Check($primary.MainWindowHandle, "$title table", ($tab -eq 'processes'))
        if ($ready) { break }
        Start-Sleep -Milliseconds 100
    } while ($watch.Elapsed.TotalSeconds -lt 6)
    if (-not $ready) { throw "$title table or its rows not accessible in Windows UI Automation" }
    $primary.Refresh()
    if ($primary.HasExited -or -not $primary.Responding) { throw 'Primary window stopped responding.' }
    Write-Host "PASS $title table visible in the original process after $($watch.ElapsedMilliseconds) ms"
}
Write-Host 'PASS Windows Task Manager launch redirected to the installed Processes page with an accessible row.'

# Query the custom GOTM sidebar last. Loading the managed UIA proxy first
# can hide native ListView items on some PowerShell hosts.
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$window = [Windows.Automation.AutomationElement]::FromHandle($primary.MainWindowHandle)
$scope = [Windows.Automation.TreeScope]::Descendants

function Find-GotmElement([string]$Name) {
    $matchName = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty,$Name)
    $window.FindFirst($scope,$matchName)
}
$sidebar = Find-GotmElement 'Pages'
if ($null -eq $sidebar) { throw 'Missing UI Automation sidebar.' }
$nav = $sidebar.FindAll([Windows.Automation.TreeScope]::Children,[Windows.Automation.Condition]::TrueCondition)
$titles = @($nav | Where-Object { $_.Current.IsKeyboardFocusable } | ForEach-Object { $_.Current.Name })
foreach ($title in @('Performance','Processes','Startup apps','Services','Power & Freq','Flight Recorder','Connections','Installed Apps','Drivers','Disk Space','Users','App history','Diagnostics','Settings')) {
    if ($title -notin $titles) { throw "Missing keyboard-accessible page $title" }
}
Write-Host "PASS $($titles.Count) keyboard-focusable sidebar pages"
