# Установка агента krot на Windows-машину (spec §18). Запускать от администратора:
#   powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1
#
# Скачивается бинарник канала stable из публичного репозитория, сверяется
# sha256 из канала, кладётся во временный каталог и запускается install:
# служба, автозапуск лотка, старт службы. Код машины присваивает сервер при
# регистрации; одобрение делает оператор в панели.
#
# Креденталов GitHub на машине нет: репозиторий публичный, читается анонимно.
# Файл сохранён с BOM: PowerShell 5 читает .ps1 как ANSI, и кириллица без BOM
# превращается в вопросительные знаки.

$ErrorActionPreference = 'Stop'
$repo = 'ZaininDH/krot'
$channel = 'stable'
$tmp = Join-Path $env:TEMP 'krot-agent.exe'

# Установка создаёт службу и пишет в Program Files: без административного
# токента это Access denied. Проверка до скачивания — чтобы человек видел
# причину, а не код ошибки.
$admin = ([Security.Principal.WindowsPrincipal] [Security.Principal.WindowsIdentity]::Current).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $admin) {
    Write-Error "нужен запуск от администратора: правая кнопка на PowerShell -> Запуск от имени администратора"
}

$wc = New-Object Net.WebClient
$raw = $wc.DownloadData("https://raw.githubusercontent.com/$repo/main/releases/$channel.json")
$chan = ConvertFrom-Json -InputObject ([Text.Encoding]::UTF8.GetString($raw))
$asset = $chan.assets | Where-Object { $_.os -eq 'windows' -and $_.arch -eq 'amd64' } | Select-Object -First 1
if (-not $asset) { Write-Error "в канале нет ассета windows/amd64" }

$wc2 = New-Object Net.WebClient
$body = $wc2.DownloadData($asset.url)
[IO.File]::WriteAllBytes($tmp, $body)
$sum = (Get-FileHash $tmp -Algorithm SHA256).Hash.ToLower()
if ($sum -ne $asset.sha256.ToLower()) {
    Write-Error "sha256 скачанный $sum, канал обещал $($asset.sha256)"
}
Write-Output ("версия " + $chan.version + ", sha256 совпал")

# install печатает в консоль, а бинарник собран без консоли (окно лотка не
# должно показывать чёрное окно). Результат берётся из журнала установки и
# status.json; Start-Process -Wait ждёт завершения.
Start-Process -FilePath $tmp -ArgumentList 'install' -WindowStyle Hidden -Wait
$log = 'C:\ProgramData\krot\install.log'
if (Test-Path $log) {
    Write-Output (Get-Content $log -Encoding UTF8)
}
Write-Output ("служба: " + (Get-Service krot-agent).Status)
if (Test-Path 'C:\ProgramData\krot\status.json') {
    Write-Output (Get-Content 'C:\ProgramData\krot\status.json' -Encoding UTF8)
} else {
    Write-Output "status.json нет: служба ещё не сделала первый репорт. Запустите: & 'C:\Program Files\krot\krot-agent.exe' report-now"
}
