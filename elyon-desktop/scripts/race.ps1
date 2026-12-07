# Lance les tests sous le detecteur de courses de Go (cahier des charges,
# section 9). Il faut un gcc 64 bits de type MinGW-w64 ; le Clang de Visual
# Studio (format Microsoft) et les MinGW 32 bits ne conviennent pas.
# Installation : winget install --id BrechtSanders.WinLibs.POSIX.UCRT --scope user
#
#   scripts\race.ps1                 tous les paquets
#   scripts\race.ps1 -Clipboard      avec les tests du vrai presse-papiers
#   scripts\race.ps1 -Count 3        repete chaque test
param([switch]$Clipboard, [int]$Count = 1)
$ErrorActionPreference = 'Stop'

function Test-Gcc64($path) {
    try { (& $path -dumpmachine 2>$null) -match '^x86_64-.*mingw' } catch { $false }
}

$gcc = $env:CC
if (-not ($gcc -and (Test-Gcc64 $gcc))) {
    $gcc = $null
    $candidates = @(Get-Command gcc -All -ErrorAction SilentlyContinue | ForEach-Object Source)
    $candidates += @(Get-ChildItem "$env:LOCALAPPDATA\Microsoft\WinGet\Packages\*\mingw64\bin\gcc.exe" -ErrorAction SilentlyContinue | ForEach-Object FullName)
    foreach ($c in $candidates) { if (Test-Gcc64 $c) { $gcc = $c; break } }
}
if (-not $gcc) { throw 'Aucun gcc MinGW-w64 64 bits trouve (voir l''en-tete du script).' }

$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $env:CC = $gcc
    $env:CGO_ENABLED = '1'
    if ($Clipboard) { $env:ELYON_CLIPBOARD_TEST = '1' }
    Write-Host "Compilateur C : $gcc"
    go test -race ./... "-count=$Count"
    if ($LASTEXITCODE -ne 0) { throw 'Le detecteur de courses a trouve un probleme ou un test echoue.' }
} finally {
    Remove-Item Env:ELYON_CLIPBOARD_TEST -ErrorAction SilentlyContinue
    Pop-Location
}
