<#
.SYNOPSIS
    Builds ocak from this repository and installs it so "ocak" works from any terminal.

.DESCRIPTION
    - Builds .\cmd\ocak with the version set from git (e.g. a145cb8, or a145cb8-dirty).
    - Copies ocak.exe to the install folder (default: %LOCALAPPDATA%\Programs\ocak).
      No administrator rights are needed.
    - Adds the install folder to your user PATH once. New terminals find "ocak" after that.
    - Run it again to update: it rebuilds and replaces the installed exe, even while ocak
      is running (the old file is renamed and removed on the next run).

.PARAMETER InstallDir
    Where to install ocak.exe.

.PARAMETER NoPath
    Do not change PATH (only build and copy).

.PARAMETER Uninstall
    Remove the installed exe and the PATH entry. Your config and saved key in
    %APPDATA%\ocak are kept.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1

.EXAMPLE
    .\scripts\install.ps1 -Uninstall
#>
[CmdletBinding()]
param(
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'Programs\ocak'),
    [switch]$NoPath,
    [switch]$Uninstall
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $InstallDir 'ocak.exe'

function Get-UserPath {
    $p = [Environment]::GetEnvironmentVariable('Path', 'User')
    if ($null -eq $p) { return '' }
    return $p
}

function Test-PathEntry([string]$pathValue, [string]$dir) {
    $want = $dir.TrimEnd('\')
    foreach ($e in ($pathValue -split ';')) {
        if ($e.Trim().TrimEnd('\') -ieq $want) { return $true }
    }
    return $false
}

# --- uninstall ---------------------------------------------------------------
if ($Uninstall) {
    if (Test-Path $InstallDir) {
        Remove-Item -Recurse -Force $InstallDir
        Write-Host "Removed $InstallDir"
    } else {
        Write-Host "Nothing installed at $InstallDir"
    }
    $userPath = Get-UserPath
    if (Test-PathEntry $userPath $InstallDir) {
        $kept = ($userPath -split ';') | Where-Object { $_ -and ($_.Trim().TrimEnd('\') -ine $InstallDir.TrimEnd('\')) }
        [Environment]::SetEnvironmentVariable('Path', ($kept -join ';'), 'User')
        Write-Host "Removed $InstallDir from your user PATH (open a new terminal)."
    }
    Write-Host "Config and saved key in $env:APPDATA\ocak were kept."
    return
}

# --- build -------------------------------------------------------------------
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw 'Go is not on PATH. Install Go from https://go.dev/dl/ and run this script again.'
}
if (-not (Test-Path (Join-Path $repo 'cmd\ocak'))) {
    throw "This script must stay in the scripts folder of the ocak repository ($repo has no cmd\ocak)."
}

$version = 'dev'
if (Get-Command git -ErrorAction SilentlyContinue) {
    $described = & git -C $repo describe --tags --always --dirty 2>$null
    if ($LASTEXITCODE -eq 0 -and $described) { $version = "$described".Trim() }
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("ocak-build-" + [Guid]::NewGuid().ToString('N') + '.exe')
Write-Host "Building ocak $version ..."
Push-Location $repo
try {
    & go build -trimpath -ldflags "-s -w -X main.version=$version" -o $tmp .\cmd\ocak
    if ($LASTEXITCODE -ne 0) { throw "go build failed (exit $LASTEXITCODE); nothing was installed." }
} finally {
    Pop-Location
}

# --- install or update -------------------------------------------------------
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

# Leftovers from an update while ocak was running.
Get-ChildItem -Path $InstallDir -Filter 'ocak.exe.old*' -ErrorAction SilentlyContinue | ForEach-Object {
    try { Remove-Item -Force $_.FullName -ErrorAction Stop } catch { }
}

$updated = Test-Path $exe
if ($updated) {
    $before = ''
    try { $before = (& $exe -version 2>$null | Out-String).Trim() } catch { }
    try {
        Remove-Item -Force $exe -ErrorAction Stop
    } catch {
        # Windows does not let a running exe be deleted, but it can be renamed.
        $old = "$exe.old-" + (Get-Date -Format 'yyyyMMddHHmmss')
        Rename-Item -Path $exe -NewName (Split-Path -Leaf $old)
        Write-Host 'ocak is running; the old exe was moved aside and will be removed on the next update.'
    }
}
Move-Item -Force -Path $tmp -Destination $exe

$now = (& $exe -version 2>$null | Out-String).Trim()
if ($updated) {
    if ($before) { Write-Host "Updated: $before -> $now ($exe)" } else { Write-Host "Updated: $now ($exe)" }
} else {
    Write-Host "Installed: $now ($exe)"
}

# --- PATH ----------------------------------------------------------------------
if ($NoPath) {
    Write-Host 'PATH was not changed (-NoPath).'
    return
}
$userPath = Get-UserPath
if (Test-PathEntry $userPath $InstallDir) {
    Write-Host "$InstallDir is already on your user PATH."
} else {
    $newPath = if ($userPath) { $userPath.TrimEnd(';') + ';' + $InstallDir } else { $InstallDir }
    [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
    Write-Host "Added $InstallDir to your user PATH."
}
if (-not (Test-PathEntry $env:Path $InstallDir)) {
    $env:Path = $env:Path.TrimEnd(';') + ';' + $InstallDir
}
Write-Host ''
Write-Host 'Done. Type "ocak" in any terminal (already open terminals need a restart).'
if (-not (Test-Path (Join-Path $env:APPDATA 'ocak\config.toml'))) {
    Write-Host 'First run: "ocak -init-config" writes the default config to %APPDATA%\ocak\config.toml.'
}
