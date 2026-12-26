# Exercise only GOTM's loopback accounting test. Windows may ask for consent.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath (Split-Path $PSScriptRoot -Parent)
try {
    $dir = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ("GOTM-" + [guid]::NewGuid().ToString("N")))
    $exe = Join-Path $dir.FullName 'GOTM-Network-Test.exe'
    go test -c -o $exe ./internal/metrics
    if ($LASTEXITCODE -ne 0) { throw 'Network test did not build' }
    $argsList = @('-test.run=^TestElevatedNetworkLoopback$', '-gotm-network-check', '-test.timeout=30s', '-test.v')
    $admin = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if ($admin.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        & $exe @argsList
        $code = $LASTEXITCODE
    } else {
        $test = Start-Process -FilePath $exe -Verb RunAs -ArgumentList $argsList -WindowStyle Hidden -PassThru -Wait
        $code = $test.ExitCode
    }
    if ($code -ne 0) { throw "Loopback accounting failed (exit $code). Run this script in an elevated console for details." }
    Write-Host 'PASS elevated TCP loopback, 2 MiB in each direction, process attribution, PID reuse and trace shutdown'
} finally {
    Pop-Location
    if ($exe -and (Test-Path -LiteralPath $exe)) { Remove-Item -LiteralPath $exe }
    if ($dir -and (Test-Path -LiteralPath $dir.FullName)) { Remove-Item -LiteralPath $dir.FullName }
}
