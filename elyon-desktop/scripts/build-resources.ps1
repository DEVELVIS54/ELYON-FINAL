# Regenere l'icone d'Elyon et les ressources Windows d'elyon.exe, puis copie
# l'icone dans la fenetre Flutter. Aucun outil externe : uniquement Go.
#   assets\elyon.ico, assets\elyon.png
#   cmd\elyon\rsrc_windows_amd64.syso, cmd\elyon\rsrc_windows_386.syso
#   ui\windows\runner\resources\app_icon.ico
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot          # elyon-desktop
Push-Location $root
try {
    go run ./cmd/mkicon
    if ($LASTEXITCODE -ne 0) { throw 'mkicon a echoue' }
    Copy-Item 'assets\elyon.ico' 'ui\windows\runner\resources\app_icon.ico' -Force
    Write-Host 'Recompilez elyon.exe (go build) et la fenetre (flutter build windows).'
} finally { Pop-Location }
