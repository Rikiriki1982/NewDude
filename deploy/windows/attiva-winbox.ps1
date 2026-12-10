# Attiva i link "Entra con Winbox" di NewDude su questo PC Windows.
#
# Registra il protocollo winbox:// per l'utente corrente (nessun permesso di
# amministratore): quando nel browser clicchi "Entra con Winbox", Windows apre
# Winbox con l'indirizzo del dispositivo già inserito. Non tocca la rete né i
# router: cambia solo il registro dell'utente su questo PC.
#
# Uso (PowerShell):
#   powershell -ExecutionPolicy Bypass -File attiva-winbox.ps1
#   powershell -ExecutionPolicy Bypass -File attiva-winbox.ps1 -Winbox "C:\Programmi\winbox64.exe"
#   powershell -ExecutionPolicy Bypass -File attiva-winbox.ps1 -Rimuovi
param(
    [string]$Winbox = "",
    [switch]$Rimuovi
)
$ErrorActionPreference = "Stop"
$key = "HKCU:\Software\Classes\winbox"
$dir = Join-Path $env:LOCALAPPDATA "NewDude"
$helper = Join-Path $dir "apri-winbox.ps1"

if ($Rimuovi) {
    Remove-Item -Path $key -Recurse -ErrorAction SilentlyContinue
    Remove-Item -Path $helper -ErrorAction SilentlyContinue
    Write-Host "Link winbox:// rimossi."
    exit 0
}

if (-not $Winbox) {
    $candidati = @(
        "$env:ProgramFiles\MikroTik\WinBox\WinBox.exe",
        "$env:ProgramFiles\WinBox\WinBox.exe",
        "$env:LOCALAPPDATA\Programs\WinBox\WinBox.exe",
        "$env:USERPROFILE\Desktop\winbox64.exe",
        "$env:USERPROFILE\Desktop\winbox.exe",
        "$env:USERPROFILE\Downloads\winbox64.exe",
        "$env:USERPROFILE\Downloads\winbox.exe",
        "C:\winbox\winbox64.exe",
        "C:\winbox\winbox.exe"
    )
    $Winbox = $candidati | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $Winbox) {
        $Winbox = Read-Host "Non trovo Winbox. Incolla il percorso completo di winbox64.exe (o WinBox.exe)"
    }
}
$Winbox = $Winbox.Trim('"')
if (-not (Test-Path $Winbox)) { throw "File non trovato: $Winbox" }

New-Item -ItemType Directory -Force -Path $dir | Out-Null
# Lo script che riceve il link: accetta solo indirizzi IP o nomi host
# (lettere, numeri, punto, trattino, due punti, parentesi quadre), così un link
# malformato non può far eseguire altro.
@"
param([string]`$Url)
`$addr = `$Url -replace '^winbox:(//)?', '' -replace '/+$', ''
`$addr = [uri]::UnescapeDataString(`$addr)
if (`$addr -notmatch '^[A-Za-z0-9.:\[\]-]{1,253}$') { exit 1 }
Start-Process -FilePath '$Winbox' -ArgumentList `$addr
"@ | Set-Content -Path $helper -Encoding UTF8

New-Item -Path $key -Force | Out-Null
Set-ItemProperty -Path $key -Name "(Default)" -Value "URL:Winbox"
Set-ItemProperty -Path $key -Name "URL Protocol" -Value ""
New-Item -Path "$key\shell\open\command" -Force | Out-Null
$cmd = "powershell.exe -NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$helper`" `"%1`""
Set-ItemProperty -Path "$key\shell\open\command" -Name "(Default)" -Value $cmd

Write-Host "Fatto. I link 'Entra con Winbox' di NewDude ora aprono: $Winbox"
Write-Host "La prima volta il browser chiede se aprire Winbox: spunta 'Consenti sempre' e conferma."
