# krot agent installer for Windows machines. ASCII only: iex (iwr ...) decodes
# the downloaded text as UTF-8, and a leading BOM breaks the first line comment
# (PowerShell treats the BOM as a command token). Cyrillic text without BOM is
# read as ANSI by PowerShell 5, so all text here is ASCII.
#
# Run from elevated PowerShell:
#   iex (iwr https://raw.githubusercontent.com/ZaininDH/krot/main/scripts/install.ps1 -useb)
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1
#
# Downloads the stable channel binary, checks sha256 from the channel, puts it
# in the temp dir and runs install: service, tray autostart, service start.
# Machine code is assigned by the server at registration; the operator approves
# the machine in the panel. No GitHub credentials on the machine: the repo is
# public.

$ErrorActionPreference = 'Stop'
$repo = 'ZaininDH/krot'
$channel = 'stable'
$tmp = Join-Path $env:TEMP 'krot-agent.exe'

# install creates a service and writes to Program Files: without an
# administrative token this is "Access is denied". Checked before downloading
# so the operator sees the reason.
$admin = ([Security.Principal.WindowsPrincipal] [Security.Principal.WindowsIdentity]::Current).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $admin) {
    Write-Error "not admin: start PowerShell as Administrator and run it again"
}

$wc = New-Object Net.WebClient
$raw = $wc.DownloadData("https://raw.githubusercontent.com/$repo/main/releases/$channel.json")
$chan = ConvertFrom-Json -InputObject ([Text.Encoding]::UTF8.GetString($raw))
$asset = $chan.assets | Where-Object { $_.os -eq 'windows' -and $_.arch -eq 'amd64' } | Select-Object -First 1
if (-not $asset) { Write-Error "channel has no windows/amd64 asset" }

$wc2 = New-Object Net.WebClient
$body = $wc2.DownloadData($asset.url)
[IO.File]::WriteAllBytes($tmp, $body)
$sum = (Get-FileHash $tmp -Algorithm SHA256).Hash.ToLower()
if ($sum -ne $asset.sha256.ToLower()) {
    Write-Error "sha256 mismatch: downloaded $sum, channel says $($asset.sha256)"
}
Write-Output ("version " + $chan.version + ", sha256 matches")

# The binary is built without a console (the tray must not show a black window),
# so install writes its steps to C:\ProgramData\krot\install.log. -Wait blocks
# until install exits; the log is printed after.
Start-Process -FilePath $tmp -ArgumentList 'install' -WindowStyle Hidden -Wait
$log = 'C:\ProgramData\krot\install.log'
if (Test-Path $log) { Write-Output (Get-Content $log -Encoding UTF8) }
Write-Output ("service: " + (Get-Service krot-agent).Status)
if (Test-Path 'C:\ProgramData\krot\status.json') {
    Write-Output (Get-Content 'C:\ProgramData\krot\status.json' -Encoding UTF8)
} else {
    Write-Output "no status.json yet: run  & 'C:\Program Files\krot\krot-agent.exe' report-now"
}
