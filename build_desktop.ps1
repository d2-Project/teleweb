# TeleWEB desktop build script (local developer helper).
# Windows: amd64/386/arm64 — standalone tgws.exe (Fluent/Gio native GUI + embedded WinDivert driver).
# Linux: amd64/arm64 — standalone tgws + installers.
# Delegates to build_all.ps1 so packaging logic has a single source of truth.
param(
    [ValidateSet("all", "windows", "linux")]
    [string]$Platform = "all"
)

$ErrorActionPreference = "Stop"
$RootDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$BuildAll = Join-Path $RootDir "build_all.ps1"

$argsMap = @{ SkipAndroid = $true }
if ($Platform -eq "windows") { $argsMap["SkipLinux"] = $true }
if ($Platform -eq "linux") { $argsMap["SkipWindows"] = $true }

& $BuildAll @argsMap
