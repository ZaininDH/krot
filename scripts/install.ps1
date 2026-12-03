# krot agent installer for Windows machines. ASCII only, no BOM: iex (iwr ...)
# runs the downloaded text as one expression, and a BOM before the first line
# comment is not part of the comment (PowerShell reads the comment text as
# commands). Cyrillic without BOM is read as ANSI by PowerShell 5, so all text
# here is ASCII.
#
# Run from elevated PowerShell (right click -> Run as Administrator):
#   iex (iwr https://raw.githubusercontent.com/ZaininDH/krot/main/scripts/install.ps1 -useb)
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1
#
# Downloads the stable channel binary, checks sha256 from the channel, puts it
# in the temp dir and runs install: service, tray autostart, service start.
# Rights are checked by the agent itself (shell32 IsUserAnAdmin): without an
# administrative token install writes the reason into the install log.
# Machine code is assigned by the server at registration; the operator approves
# the machine in the panel. No GitHub credentials on the machine: the repo is
# public.

$repo = 'ZaininDH/krot'
$channel = 'stable'
$data = 'C:\ProgramData\krot'
$tmp = Join-Path $env:TEMP 'krot-agent.exe'

# Channel. ConvertFrom-Json output is checked before any method call, so a
# broken response reports a message and not "null-valued expression".
try {
    $raw = (New-Object Net.WebClient).DownloadData("https://raw.githubusercontent.com/$repo/main/releases/$channel.json")
} catch {
    Write-Output ("channel download failed: " + $_.Exception.Message)
    exit 1
}
$chan = ConvertFrom-Json -InputObject ([Text.Encoding]::UTF8.GetString($raw))
if (-not $chan) { Write-Output "channel is empty"; exit 1 }
$asset = $null
if ($chan.assets) {
    foreach ($a in $chan.assets) {
        if ($a.os -eq 'windows' -and $a.arch -eq 'amd64') { $asset = $a; break }
    }
}
if (-not $asset) { Write-Output "channel has no windows/amd64 asset"; exit 1 }
if (-not $asset.url) { Write-Output "asset has no url"; exit 1 }

try {
    $body = (New-Object Net.WebClient).DownloadData($asset.url)
} catch {
    Write-Output ("binary download failed: " + $_.Exception.Message)
    exit 1
}
[IO.File]::WriteAllBytes($tmp, $body)
if (-not $asset.sha256) { Write-Output "asset has no sha256"; exit 1 }
$sum = (Get-FileHash $tmp -Algorithm SHA256).Hash.ToLower()
$want = $asset.sha256.ToLower()
if ($sum -ne $want) {
    Write-Output ("sha256 mismatch: downloaded " + $sum + ", channel says " + $want)
    exit 1
}
Write-Output ("version " + $chan.version + ", sha256 matches")

# The binary is built without a console (the tray must not show a black window),
# so install writes its steps to C:\ProgramData\krot\install.log. -Wait blocks
# until install exits; the log is printed afterwards.
Start-Process -FilePath $tmp -ArgumentList 'install' -WindowStyle Hidden -Wait
$log = Join-Path $data 'install.log'
if (Test-Path $log) { Write-Output (Get-Content $log -Encoding UTF8) }

$svc = Get-Service krot-agent -ErrorAction SilentlyContinue
if ($svc) { Write-Output ("service: " + $svc.Status) } else { Write-Output "service krot-agent is not installed" }

$st = Join-Path $data 'status.json'
if (Test-Path $st) {
    Write-Output (Get-Content $st -Encoding UTF8)
} else {
    Write-Output "no status.json yet: run  & 'C:\Program Files\krot\krot-agent.exe' report-now"
}
