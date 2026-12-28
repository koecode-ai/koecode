# Checks a signed Windows installer as its user gets it: the installer itself, the plugins it carries and, once
# installed on this machine without a window, every executable it leaves (the app, its engine and the uninstaller).
# Each one must pass `scripts/windows-signing.ps1 verify`. Tauri only warns, or says nothing, when the signature of
# the uninstaller or of a plugin fails.
#
#   check-windows-installer.ps1 <installer>
#
# It leaves the app installed in a temporary folder: run it on a machine to throw away.
param([Parameter(Mandatory)][string]$Installer)
$ErrorActionPreference = 'Stop'

$signing = Join-Path $PSScriptRoot '../../scripts/windows-signing.ps1'
$Installer = (Resolve-Path -LiteralPath $Installer).Path
$work = Join-Path ([IO.Path]::GetTempPath()) "koecode-installer-$([guid]::NewGuid())"

function Get-Executable([string]$Folder) {
    @(Get-ChildItem -LiteralPath $Folder -Recurse -File | Where-Object Extension -In '.exe', '.dll')
}

& $signing verify $Installer

$unpacked = Join-Path $work 'unpacked'
7z x -y "-o$unpacked" $Installer | Out-Null
if ($LASTEXITCODE -ne 0) { throw "7z ended with $LASTEXITCODE" }
# 7z puts the uninstaller together by itself. The one that counts is the one installed, checked below.
$carried = @(Get-Executable $unpacked | Where-Object Name -NE 'uninstall.exe')
if (-not ($carried | Where-Object Extension -EQ '.dll')) { throw 'no NSIS plugin found in the installer' }

# NSIS takes /D last and without quotes, whatever the folder's name.
$installed = Join-Path $work 'installed'
$setup = Start-Process -FilePath $Installer -ArgumentList "/S /D=$installed" -Wait -PassThru
if ($setup.ExitCode -ne 0) { throw "the installer ended with $($setup.ExitCode)" }
$left = Get-Executable $installed
foreach ($name in 'koecode-desktop.exe', 'koecode.exe', 'uninstall.exe', 'conpty.dll', 'OpenConsole.exe') {
    if ($name -notin $left.Name) { throw "the installer left no $name" }
}

$all = @($carried.FullName) + @($left.FullName)
& $signing verify @all
