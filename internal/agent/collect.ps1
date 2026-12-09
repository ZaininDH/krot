$ErrorActionPreference = 'SilentlyContinue'
$ProgressPreference = 'SilentlyContinue'
$out = @{}
$errs = @()

function add($key, $value) {
  $out[$key] = $value
}

# base
try {
  $os = Get-CimInstance Win32_OperatingSystem
  $cs = Get-CimInstance Win32_ComputerSystem
  $v = [Environment]::OSVersion.Version
  $lu = ''
  if ($cs.UserName) { $lu = (($cs.UserName -split '\\')[-1]) }
  add 'base' ([pscustomobject]@{
    hostname = [string]$cs.Name
    os_name = [string]$os.Caption
    os_build = "$($v.Major).$($v.Minor).$($v.Build)"
    arch = $(if ([Environment]::Is64BitOperatingSystem) { 'amd64' } else { '386' })
    uptime_sec = [int64](([DateTime]::Now - $os.LastBootUpTime).TotalSeconds)
    logged_user = [string]$lu
    console_user = [string]$env:USERNAME
  })
} catch { $errs += [pscustomobject]@{ module = 'base'; code = 'wmi_failed'; message = $_.Exception.Message } }

# cpu
try {
  $rows = @($cpus = Get-CimInstance Win32_Processor)
  if ($cpus) {
    add 'cpu' ([pscustomobject]@{
      name = [string]$cpus.Name
      cores = [int]$cpus.NumberOfCores
      logical = [int]$cpus.NumberOfLogicalProcessors
      speed_mhz = [int]$cpus.MaxClockSpeed
    })
  }
} catch { $errs += [pscustomobject]@{ module = 'cpu'; code = 'wmi_failed'; message = $_.Exception.Message } }

# memory
try {
  $slots = @()
  foreach ($m in @(Get-CimInstance Win32_PhysicalMemory)) {
    $slots += [pscustomobject]@{
      size_mb = [int64]($m.Capacity / 1MB)
      mem_type = [int]$m.SMBIOSMemoryType
      speed = [int]$m.ConfiguredClockSpeed
      serial = [string]$m.SerialNumber
    }
  }
  $os = Get-CimInstance Win32_OperatingSystem
  add 'memory' ([pscustomobject]@{
    total_mb = [int64]($os.TotalVisibleMemorySize / 1024)
    used_mb = [int64](($os.TotalVisibleMemorySize - $os.FreePhysicalMemory) / 1024)
    slots = $slots
  })
} catch { $errs += [pscustomobject]@{ module = 'memory'; code = 'wmi_failed'; message = $_.Exception.Message } }

# board (uuid — из ComputerSystemProduct: CSProduct тот же класс)
try {
  $bb = Get-CimInstance Win32_BaseBoard
  $sp = Get-CimInstance Win32_ComputerSystemProduct
  add 'board' ([pscustomobject]@{
    manufacturer = [string]$bb.Manufacturer
    product = [string]$bb.Product
    serial = [string]$bb.SerialNumber
    uuid = [string]$sp.UUID
  })
} catch { $errs += [pscustomobject]@{ module = 'board'; code = 'wmi_failed'; message = $_.Exception.Message } }

# bios
try {
  $b = Get-CimInstance Win32_BIOS
  $rd = ''
  if ($b.ReleaseDate) { $rd = $b.ReleaseDate.ToString('yyyy-MM-dd') }
  add 'bios' ([pscustomobject]@{
    manufacturer = [string]$b.Manufacturer
    version = [string]$b.Version
    release_date = $rd
  })
} catch { $errs += [pscustomobject]@{ module = 'bios'; code = 'wmi_failed'; message = $_.Exception.Message } }

# gpu
try {
  $rows = @()
  foreach ($g in @(Get-CimInstance Win32_VideoController)) {
    $rows += [pscustomobject]@{
      name = [string]$g.Name
      vram_mb = [int64]($g.AdapterRAM / 1MB)
      driver_version = [string]$g.DriverVersion
    }
  }
  add 'gpu' $rows
} catch { $errs += [pscustomobject]@{ module = 'gpu'; code = 'wmi_failed'; message = $_.Exception.Message } }

# disks: свободное место — по partition-маппингу, тип — BusType
try {
  $map = @{}
  foreach ($p in @(Get-Partition -EA SilentlyContinue)) {
    if ($p.DriveLetter) { $map[[string]$p.DriveLetter] = $p.DiskNumber }
  }
  $free = @{}
  foreach ($d in @(Get-PSDrive -PSProvider FileSystem -EA SilentlyContinue)) {
    $n = $map[$d.Name]
    if ($n -ne $null) { $free[[string]$n] = [int64]$free[[string]$n] + [int64]$d.Free }
  }
  $sysdisk = $map['C']
  $rows = @()
  foreach ($d in @(Get-Disk -EA SilentlyContinue)) {
    $rows += [pscustomobject]@{
      name = [string]$d.FriendlyName
      serial = [string]$d.SerialNumber
      size_mb = [int64]($d.Size / 1MB)
      free_mb = [int64]($free[[string]$d.Number] / 1MB)
      bus = [string]$d.BusType
      system = ($d.Number -eq $sysdisk)
    }
  }
  add 'disks' $rows
} catch { $errs += [pscustomobject]@{ module = 'disks'; code = 'wmi_failed'; message = $_.Exception.Message } }

# monitors: EDID — байты, хеш считает агент; разрешение per-monitor недоступно
# (WmiMonitorBasicDisplayMode пуст), native остаётся 0
try {
  $strip = { param($a) (($a | ForEach-Object { [char]$_ } | Where-Object { [int]$_ -ne 0 }) -join '') }
  $rows = @()
  foreach ($m in @(Get-CimInstance -Namespace root/wmi -ClassName WmiMonitorID -EA SilentlyContinue)) {
    $edid = @()
    if ($m.EDID) { $edid = @($m.EDID) }
    $rows += [pscustomobject]@{
      manufacturer = & $strip $m.ManufacturerName
      model = & $strip $m.ProductName
      serial = & $strip $m.SerialNumber
      edid = $edid
    }
  }
  add 'monitors' $rows
} catch { $errs += [pscustomobject]@{ module = 'monitors'; code = 'wmi_failed'; message = $_.Exception.Message } }

# network: физика; IPv4 и шлюз — Get-NetIPAddress/Get-NetRoute
try {
  $def = @((Get-NetRoute -DestinationPrefix '0.0.0.0/0' -EA SilentlyContinue).InterfaceIndex)
  $rows = @()
  foreach ($a in @(Get-NetAdapter -Physical -EA SilentlyContinue)) {
    $ip = @(Get-NetIPAddress -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -EA SilentlyContinue)
    $rt = @(Get-NetRoute -DestinationPrefix '0.0.0.0/0' -InterfaceIndex $a.ifIndex -EA SilentlyContinue)
    $rows += [pscustomobject]@{
      name = [string]$a.Name
      mac = [string]$a.MacAddress
      ipv4 = [string]($ip | Select-Object -First 1).IPAddress
      gateway = [string]($rt | Select-Object -First 1).NextHop
      is_primary = ($def -contains $a.ifIndex)
      speed_mbps = [int64]($a.Speed / 1000000)
      dhcp = [bool]((Get-NetIPInterface -InterfaceIndex $a.ifIndex -AddressFamily IPv4 -EA SilentlyContinue).Dhcp)
      # PhysicalAdapter у Get-NetAdapter = null (значение из MSFT_NetAdapter),
      # по нему физический интерфейс не опознаётся. -Physical уже гарантирует
      # физичность, поэтому флаг пишется как факт запроса
      physical = $true
    }
  }
  add 'network' $rows
} catch { $errs += [pscustomobject]@{ module = 'network'; code = 'wmi_failed'; message = $_.Exception.Message } }

# rustdesk: id только через --get-id; конфигурационные файлы (RustDesk.toml,
# RustDesk2.toml) содержат enc_id, password, salt, key_pair, unlock_pin —
# агент их не читает и не отправляет (spec §18)
try {
  $exe = ''
  foreach ($c in @((Join-Path $env:ProgramFiles 'RustDesk\RustDesk.exe'),
                   'C:\Program Files\RustDesk\RustDesk.exe',
                   (Join-Path $env:LOCALAPPDATA 'RustDesk\rustdesk.exe'))) {
    if (Test-Path -LiteralPath $c) { $exe = $c; break }
  }
  if ($exe) {
    $id = ''
    $got = (& $exe --get-id 2>$null | Out-String)
    if ($got) { $id = ($got -replace '[^0-9]', '') }
    $dir = ''
    foreach ($c in @("$env:APPDATA\RustDesk\config",
                     'C:\ProgramData\RustDesk\config',
                     "$env:SystemRoot\System32\config\systemprofile\AppData\Roaming\RustDesk\config")) {
      if (Test-Path -LiteralPath $c) { $dir = $c; break }
    }
    add 'rustdesk' ([pscustomobject]@{
      id = [string]$id
      version = [string](Get-Item -LiteralPath $exe).VersionInfo.FileVersion
      config_path = [string]$dir
    })
  } else {
    $errs += [pscustomobject]@{ module = 'rustdesk'; code = 'not_installed'; message = 'RustDesk.exe не найден' }
  }
} catch { $errs += [pscustomobject]@{ module = 'rustdesk'; code = 'collect_failed'; message = $_.Exception.Message } }

# users
try {
  # группа называется «Администраторы» на русской системе: по имени группы не
  # попасть, совпадение — по SID, он не зависит от локализации
  $adminSids = @((Get-LocalGroupMember -SID 'S-1-5-32-544' -EA SilentlyContinue).SID)
  $rows = @()
  foreach ($u in @(Get-LocalUser -EA SilentlyContinue)) {
    $ll = ''
    if ($u.LastLogon) { $ll = $u.LastLogon.ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ') }
    $rows += [pscustomobject]@{
      name = [string]$u.Name
      last_logon = $ll
      admin = ($adminSids -contains $u.SID)
    }
  }
  add 'users' $rows
} catch { $errs += [pscustomobject]@{ module = 'users'; code = 'wmi_failed'; message = $_.Exception.Message } }

# disk_health: SMART-счётчики через Get-StorageReliabilityCounter. Temperature
# приходит в кельвинах или нулём (датчика нет) — нуль оставляем нулём; Wear и
# AvailableSpare есть не у всех контроллеров, отсутствие = 0.
try {
  $rows = @()
  foreach ($d in @(Get-PhysicalDisk -EA SilentlyContinue)) {
    $t = 0; $wear = 0; $hrs = 0; $merr = 0; $spare = 0
    try {
      $rc = $d | Get-StorageReliabilityCounter -EA Stop
      if ($rc) {
        # Temperature в некоторых прошивках в кельвинах: >200 — переводим
        if ($rc.Temperature -gt 200) { $t = [int]($rc.Temperature - 273) } else { $t = [int]$rc.Temperature }
        $wear = [int]$rc.Wear
        $hrs = [int64]$rc.PowerOnHours
        $merr = [int64]$rc.ReadErrorsTotal + [int64]$rc.WriteErrorsTotal
        $spare = [int]$rc.AvailableSpare
      }
    } catch { }
    $rows += [pscustomobject]@{
      name = [string]$d.FriendlyName
      serial = [string]$d.SerialNumber
      health = [string]$d.HealthStatus
      temperature_c = $t
      wear_percent = $wear
      power_on_hours = $hrs
      media_errors = $merr
      available_spare = $spare
    }
  }
  add 'disk_health' $rows
} catch { $errs += [pscustomobject]@{ module = 'disk_health'; code = 'wmi_failed'; message = $_.Exception.Message } }

# security: BitLocker (нужен модуль Windows; на Home его нет — тогда пустой
# список) и Defender. Get-MpComputerStatus недоступен без Defender — ошибка
# модуля не пишется: пустые значения показывают «выключено», это правда.
try {
  $bl = @()
  $sysDrive = $env:SystemDrive
  foreach ($v in @(Get-BitLockerVolume -EA SilentlyContinue)) {
    $bl += [pscustomobject]@{
      name = [string]$v.MountPoint
      protection = [string]$v.ProtectionStatus
      encryption_percent = [int]$v.EncryptionPercentage
      os_drive = ([string]$v.MountPoint -eq $sysDrive)
    }
  }
  $rt = $false; $sigAge = 0
  try {
    $mp = Get-MpComputerStatus -EA Stop
    $rt = [bool]$mp.RealTimeProtectionEnabled
    if ($mp.AntivirusSignatureLastUpdated) {
      $sigAge = [int]((New-TimeSpan -Start ([DateTime]$mp.AntivirusSignatureLastUpdated) -End (Get-Date)).TotalDays)
    }
  } catch { }
  add 'security' ([pscustomobject]@{ bitlocker = $bl; defender = ([pscustomobject]@{ realtime = $rt; signature_age_days = $sigAge }) })
} catch { $errs += [pscustomobject]@{ module = 'security'; code = 'collect_failed'; message = $_.Exception.Message } }

$out['errors'] = $errs
($out | ConvertTo-Json -Depth 6 -Compress)
