# Check exactly the files a recipient gets. Installation is opt-in and VM-only.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Kit,
    [string]$Revision,
    [switch]$UnsignedPreview,
    [switch]$DisposableVM
)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath $Kit).Path
if ((Split-Path $root -Leaf) -notmatch '^gotm-(\d+\.\d+\.\d+)$') { throw 'Expected a gotm-X.Y.Z kit directory.' }
$version = $Matches[1]
if (-not $UnsignedPreview -and $Revision -notmatch '^[a-f0-9]{40}$') { throw 'Supply the full release tag commit as -Revision.' }
$setup = "gotm-$version-setup.exe"
$portable = "gotm-$version-portable.zip"
$expected = @($setup, $portable, 'README.txt')
$manifest = @(Get-Content -LiteralPath (Join-Path $root 'SHA256SUMS.txt'))
if ($manifest.Count -ne $expected.Count) { throw 'Unexpected checksum manifest.' }
foreach ($name in $expected) {
    $hash = (Get-FileHash -LiteralPath (Join-Path $root $name) -Algorithm SHA256).Hash
    if ($manifest -notcontains "$hash  $name") { throw "Checksum mismatch for $name" }
}
if (@(Get-ChildItem -LiteralPath $root -Force).Count -ne 4) { throw 'The kit contains extra files.' }

function Test-GotmBinary([string]$Path) {
    $info = (Get-Item -LiteralPath $Path).VersionInfo
    $actual = "$($info.FileMajorPart).$($info.FileMinorPart).$($info.FileBuildPart)"
    if ($actual -ne $version) { throw "Bad version $actual on $Path" }
    $signature = Get-AuthenticodeSignature -LiteralPath $Path
    if ($UnsignedPreview) {
        if ($signature.Status -ne 'NotSigned') { throw "Unexpected preview signature status $($signature.Status)" }
    } else {
        if ($signature.Status -ne 'Valid' -or -not $signature.TimeStamperCertificate) { throw "Invalid or untimestamped signature on $Path" }
        $build = go version -m $Path
        if ($LASTEXITCODE -ne 0 -or -not ($build -match "vcs\.revision=$Revision$") -or -not ($build -match 'vcs\.modified=false$')) {
            throw "Wrong or dirty source revision on $Path"
        }
        return $signature.SignerCertificate.Subject
    }
}

function Invoke-GotmSetup([string]$Path, [string[]]$Options) {
    $process = Start-Process -FilePath $Path -ArgumentList $Options -WindowStyle Hidden -PassThru
    if (-not $process.WaitForExit(90000)) { throw "Setup timeout on $Path" }
    if ($process.ExitCode -ne 0) { throw "Setup failed with code $($process.ExitCode)" }
}

Add-Type -AssemblyName System.IO.Compression.FileSystem
$temp = Join-Path ([IO.Path]::GetTempPath()) ("gotm-kit-" + [guid]::NewGuid().ToString("N") + ".exe")
try {
    $archive = [IO.Compression.ZipFile]::OpenRead((Join-Path $root $portable))
    try {
        if ($archive.Entries.Count -ne 3) { throw 'Unexpected portable archive contents.' }
        $hashes = @{}
        foreach ($name in @('gotm.exe','README.txt','THIRD-PARTY-NOTICES.txt')) {
            $entry = $archive.GetEntry($name)
            if (-not $entry -or $entry.Length -gt 128MB) { throw "Invalid entry $name" }
            $stream = $entry.Open()
            try { $hashes[$name] = (Get-FileHash -InputStream $stream -Algorithm SHA256).Hash } finally { $stream.Dispose() }
        }
        [IO.Compression.ZipFileExtensions]::ExtractToFile($archive.GetEntry('gotm.exe'),$temp)
    } finally { $archive.Dispose() }
    if ($hashes['README.txt'] -ne (Get-FileHash -LiteralPath (Join-Path $root 'README.txt')).Hash) { throw 'Guide mismatch.' }
    $installer = Join-Path $root $setup
    $publisher = Test-GotmBinary $installer
    $appPublisher = Test-GotmBinary $temp
    if ($publisher -ne $appPublisher) { throw 'Installer and portable program have different publishers.' }
    Write-Host "PASS kit checks for $version (unsigned preview = $UnsignedPreview)"
    if ($DisposableVM) {
        $machine = Get-CimInstance Win32_ComputerSystem
        $admin = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
        if (-not $admin.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) -or $machine.Model -notmatch 'Virtual Machine|VirtualBox|VMware|KVM|QEMU') {
            throw 'Installation testing requires a disposable elevated Windows VM.'
        }
        $dir = Join-Path $env:ProgramFiles 'gotm'
        $key = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\gotm'
        $shortcut = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'gotm.lnk'
        $desktop = Join-Path ([Environment]::GetFolderPath('CommonDesktopDirectory')) 'gotm.lnk'
        $routing = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\taskmgr.exe'
        foreach ($item in @($dir,$key,$shortcut,$desktop,$routing)) {
            if (Test-Path -LiteralPath $item) { throw "The VM must start clean. Found $item" }
        }
        foreach ($stage in @('install','repair')) {
            Invoke-GotmSetup $installer @('/S')
            if (-not (Test-Path -LiteralPath $shortcut) -or (Get-ItemProperty -LiteralPath $key).DisplayVersion -notlike "$version*") { throw "$stage registration failed" }
            foreach ($name in $hashes.Keys) {
                if ((Get-FileHash -LiteralPath (Join-Path $dir $name)).Hash -ne $hashes[$name]) { throw "$stage differs from portable kit for $name" }
            }
            if ((Get-FileHash -LiteralPath (Join-Path $dir 'uninstall.exe')).Hash -ne (Get-FileHash -LiteralPath $installer).Hash) { throw 'Uninstaller mismatch.' }
            if (Test-Path -LiteralPath $routing) { throw 'Install unexpectedly enabled Task Manager routing.' }
        }
        Invoke-GotmSetup (Join-Path $dir 'uninstall.exe') @('/uninstall','/S')
        $deadline = (Get-Date).AddSeconds(20)
        while ((Test-Path -LiteralPath $dir) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 250 }
        foreach ($item in @($dir,$key,$shortcut,$desktop,$routing)) {
            if (Test-Path -LiteralPath $item) { throw "Uninstall left $item" }
        }
        Write-Host 'PASS install, repair and uninstall'
    }
} finally {
    if (Test-Path -LiteralPath $temp -PathType Leaf) { Remove-Item -LiteralPath $temp }
}
