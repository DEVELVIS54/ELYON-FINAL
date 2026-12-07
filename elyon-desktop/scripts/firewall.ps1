# Regles du pare-feu Windows pour Elyon (cahier des charges, section 11 :
# « ouverture du port a l'installation »). A lancer en administrateur.
#
#   scripts\firewall.ps1                 installe les regles (reseaux Prives)
#   scripts\firewall.ps1 -AllowPublic    les applique aussi aux reseaux Publics
#   scripts\firewall.ps1 -Uninstall      retire les regles Elyon
#   scripts\firewall.ps1 -Status         affiche les regles qui concernent Elyon
#
# Ouverture minimale : elyon.exe seulement, TCP 41234 (ou -Port) et UDP 5353
# (mDNS), en entree, depuis le sous-reseau local uniquement. Les regles
# « Bloquer » creees automatiquement par Windows pour elyon.exe (quand la
# demande du pare-feu a ete refusee ou fermee) sont retirees, car elles
# l'emportent sur toute autorisation.
#
# Par defaut, les reseaux Publics (cafe, gare...) restent fermes : classez
# plutot le Wi-Fi de la maison en reseau Prive (Parametres > Reseau et
# Internet > Wi-Fi > proprietes > Type de profil reseau).
param(
    [string]$Program,
    [int]$Port = 41234,
    [switch]$AllowPublic,
    [switch]$Uninstall,
    [switch]$Status
)
$ErrorActionPreference = 'Stop'
$group = 'Elyon'

if (-not $Program) {
    $Program = Join-Path (Split-Path -Parent $PSScriptRoot) 'elyon.exe'
}
$Program = [IO.Path]::GetFullPath($Program)

function Get-ElyonRules {
    $byGroup = @(Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue)
    $byProgram = @(Get-NetFirewallApplicationFilter -ErrorAction SilentlyContinue |
        Where-Object { $_.Program -and ([IO.Path]::GetFileName($_.Program) -ieq 'elyon.exe') } |
        Get-NetFirewallRule)
    @($byGroup + $byProgram) | Sort-Object Name -Unique
}

function Show-Rules {
    $rules = Get-ElyonRules
    if (-not $rules) { 'Aucune regle de pare-feu ne concerne Elyon.'; return }
    foreach ($r in $rules) {
        $pf = $r | Get-NetFirewallPortFilter
        $af = $r | Get-NetFirewallAddressFilter
        $app = ($r | Get-NetFirewallApplicationFilter).Program
        '{0,-24} {1,-8} {2,-6} profil={3,-16} {4} {5,-6} distant={6} {7}' -f $r.DisplayName, $r.Direction, $r.Action, $r.Profile, $pf.Protocol, $pf.LocalPort, $af.RemoteAddress, $app
    }
}

if ($Status) { Show-Rules; return }

$admin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $admin) { throw 'Lancez ce script dans une fenetre PowerShell en administrateur.' }

if ($Uninstall) {
    Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    'Regles Elyon retirees.'
    return
}

if (-not (Test-Path $Program)) { throw "elyon.exe introuvable : $Program" }
if ($Port -lt 1024 -or $Port -gt 65535) { throw 'Port hors limites (1024 a 65535).' }

# Regles automatiques de Windows pour ce programme (sans groupe) : les
# « Bloquer » empechent toute connexion, les « Autoriser » sont trop larges
# (tous les ports, toutes les adresses).
Get-NetFirewallApplicationFilter -ErrorAction SilentlyContinue |
    Where-Object { $_.Program -and ([IO.Path]::GetFullPath($_.Program) -ieq $Program) } |
    Get-NetFirewallRule | Where-Object { -not $_.Group } | ForEach-Object {
        "Retrait de la regle automatique : $($_.DisplayName) ($($_.Action), profil $($_.Profile))"
        $_ | Remove-NetFirewallRule
    }

# Regles orphelines : elyon.exe qui n'existe plus (anciens dossiers) ou
# executable temporaire de « go run » (dossier go-build), que Windows a pu
# autoriser largement lors d'un essai.
Get-NetFirewallApplicationFilter -ErrorAction SilentlyContinue |
    Where-Object { $_.Program -and ([IO.Path]::GetFileName($_.Program) -ieq 'elyon.exe') -and
        ((-not (Test-Path $_.Program)) -or ($_.Program -match '\\go-build\d+\\')) } |
    Get-NetFirewallRule | Where-Object { -not $_.Group } | ForEach-Object {
        "Retrait d'une regle orpheline : $($_.DisplayName) ($(($_ | Get-NetFirewallApplicationFilter).Program))"
        $_ | Remove-NetFirewallRule
    }

Get-NetFirewallRule -Group $group -ErrorAction SilentlyContinue | Remove-NetFirewallRule

$profiles = if ($AllowPublic) { 'Domain,Private,Public' } else { 'Domain,Private' }
$common = @{
    Group         = $group
    Direction     = 'Inbound'
    Action        = 'Allow'
    Program       = $Program
    RemoteAddress = 'LocalSubnet'
    Profile       = $profiles
}
New-NetFirewallRule @common -Name 'Elyon-TCP' -DisplayName 'Elyon (TCP)' -Protocol TCP -LocalPort $Port `
    -Description 'Elyon : connexion chiffree du telephone sur le reseau local.' | Out-Null
New-NetFirewallRule @common -Name 'Elyon-mDNS' -DisplayName 'Elyon (mDNS)' -Protocol UDP -LocalPort 5353 `
    -Description 'Elyon : decouverte du PC par le telephone (_elyon._tcp.local).' | Out-Null

"Regles installees pour $Program (profils : $profiles) :"
Show-Rules

$public = Get-NetConnectionProfile | Where-Object NetworkCategory -eq 'Public'
if ($public -and -not $AllowPublic) {
    ''
    "Attention : ce reseau est classe Public ($($public.InterfaceAlias -join ', ')) : Elyon y reste ferme."
    'Classez le Wi-Fi de la maison en reseau Prive, ou relancez avec -AllowPublic.'
}
