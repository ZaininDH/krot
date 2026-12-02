# План: агент krot для Windows

Спецификация: `docs/specs/2026-12-02-krot-design.md` (§5–8, §18).
Модуль: `github.com/ZaininDH/krot`. Сборка: `GOOS=windows CGO_ENABLED=0` (без cgo,
проверено: Walk и `x/sys` собираются так).

## Правила, которые агент не имеет права нарушать

1. Агент **не пишет** аккаунтные поля (владелец, местоположение, описание) — они
   принадлежат оператору (§18).
2. `agent.json` не трогается при установке, обновлении и миграции: uuid, credential,
   код машины — это идентичность (§18).
3. Credential выдаётся один раз. Повторный enroll возвращает `credential:""`; агент
   продолжит использовать сохранённый (§9).
4. Конфигурация читается из подписанного тела: `root.json` + `config.json` +
   `config.sig`. Подпись проверяется локально, версия `config_version` не падает (§8).
5. «Модуль не собран» ≠ «пустой модуль»: собранный пустой список пишется `[]`,
   несобранная секция отсутствует, и в `errors[]` есть код (§18).
6. Очередь: до 500 событий, срок 168 ч. Отправка батчем, порядок по
   `collected_at`, дедупликация по `(device, sha256, collected_at)` (§7).

## Файлы агента

```
C:\ProgramData\krot\agent.json       uuid, credential, code, server
C:\ProgramData\krot\queue.json       очередь непринятых снимков
C:\ProgramData\krot\config.json      последняя принятая конфигурация
C:\ProgramData\krot\krot-agent.exe   бинарник
```

`agent.json` — 0600 (ACL на Machine), перезаписывается только при enroll.

## Задача 1: fingerprint (Windows)

`internal/agent/fingerprint.go`:

- SMBIOS UUID (`Get-CimInstance -ClassName CSProduct` / `WMI`), MAC всех
  физических интерфейсов (без виртуальных), серийные номера дисков.
- Нормализация — `internal/model.Fingerprint` (сортировка MAC в нижнем регистре,
  канонический JSON, sha256) — функция одна, сервер и агент считают одинаково.
- Тест: `TestFingerprintFromWMI` на фиксированном дампе WMI (JSON из PowerShell),
  `TestFingerprintMatchesServerHash` — хеш агента равен хешу сервера.

## Задача 2: конфигурация из репозитория

`internal/agent/config.go`:

- GET `https://raw.githubusercontent.com/ZaininDH/krot/main/root.json`,
  `config.json`, `config.sig`.
- `keys.Load(root.json)` → `VerifyChain("config", config.json, sig)`;
  `ConfigDoc.Validate()`; `config_version` не ниже локальной.
- Не прошло → прежняя конфигурация остаётся, событие в журнал, повтор по
  `updates.check_interval_sec`.
- Тесты: подпись не проходит → старый конфиг; версия ниже → откат; endpoint без
  https → откат.

## Задача 3: сборка модулей

`internal/agent/collect_windows.go` (+ `collect_other.go` — только ошибки),
одна функция на модуль, возвращает `(json.RawMessage, error)`:

- `base`: hostname, OS name/build (ReleasesId), arch, uptime, logged/console user.
- `cpu`: `Win32_Processor` (name, cores, logical, speed).
- `memory`: `Win32_PhysicalMemory` (slots), общий/используемый объём.
- `board`, `bios`: `Win32_BaseBoard`, `Win32_BIOS`.
- `gpu`: `Win32_VideoController` (name, vram, driver version).
- `disks`: `Win32_DiskDrive` + `Get-PSDrive` для свободного места.
- `monitors`: `Win32_DesktopMonitor` + `WmiMonitorID` (EDID hash).
- `network`: `Get-NetAdapter` + `Get-NetIPConfiguration` (MAC, IPv4, gateway, primary).
- `rustdesk`: ID и версия из `%APPDATA%\RustDesk\config\Rust2.toml` (файл агента
  RustDesk; путь — относительный, путь записывается как есть).
- `users`: `Get-LocalUser` + последний вход.

Модуль, который не собрался, пишется в `errors[]` с `{module, code, message}`;
в тело снимка он **не** попадает. Тесты на фиксированных дампах PowerShell
(`TestCollectBase`, `TestCollectDisks`, `TestCollectRustDesk`,
`TestMissingModuleGoesToErrors`).

## Задача 4: enroll и credential

`internal/agent/enroll.go`:

1. Нет `agent.json` → создать uuid (v4), POST `/api/v1/enroll`
   (`agent_uuid`, `fingerprint`, `hostname`, `source:"agent"`, `requested_code:""`).
2. Ответ: `device_code`, `credential`, `state`. Credential сохранить; пустой
   credential означает «уже выдан» — использовать сохранённый.
3. `state:"pending"` → агент отправляет репорты, но сервер отвечает
   `device_pending`; агент не меняет поведение.
4. Тесты: enroll даёт credential и код; повтор enroll не меняет сохранённый
   credential; `unknown_device` не пересоздаёт устройство (uuid сохраняется).

## Задача 5: репорт и очередь

`internal/agent/report.go`:

- Собрать модули, собрать тело, канонические байты → sha256 → gzip → POST
  `{"agent_uuid":…,"report":{…}}` (батч: `{"agent_uuid":…,"reports":[…]}`).
- Ответ: `ok` / `duplicate` → снять из очереди; `device_blocked` → снять и
  записать причину; `credential_expired` → снять очередь (credential отозван),
  больше не отправлять, показать в лотке; `rate_limited` → повтор через `Retry-After`.
- Очередь `queue.json`: не более 500, срок 168 ч, по `collected_at`.
- Тесты: очередь переживает перезапуск; порядок по времени; батч 1 MiB; `413`;
  `duplicate` снимает запись; отзыв credential останавливает отправку.

## Задача 6: цикл, служба, лоток

`cmd/krot-agent/main.go`:

- `krot-agent run` — цикл: репорт при старте, далее каждые `interval_sec`.
- `krot-agent report-now` — один репорт (для проверки с машины).
- `krot-agent install` — скопировать в `Program Files`, зарегистрировать службу
  (`x/sys/windows/svc`), создать `ProgramData\krot`, enroll.
- `krot-agent uninstall` — снять службу, `agent.json` остаётся.
- Лоток: код машины `KR-XXXX`, статус последнего репорта, пункт «отправить сейчас».
  Иконка — `github.com/lxn/walk` (собирается без cgo).
- Тесты: цикл не меняет `agent.json`; `install` не трогает существующий
  `agent.json`; очередь между запусками службы сохраняется.

## Задача 7: самообновление

`internal/agent/update.go`:

- `releases/stable.json` (+ `.sig`) — `version`, `assets`, `sha256`.
- `keys.VerifyChain("release", …)`, `keys.AcceptRelease(текущая, incoming)`.
- Скачать ассет, проверить sha256, записать временный файл, переименовать,
  перезапустить службу. `agent.json` и очередь не трогаются.
- Тесты: версия ниже → отказ; подпись чужого ключа → отказ; sha256 не совпал →
  файл не установлен; канал `beta` для MeowPC.

## Задача 8: релиз и установка на MeowPC

1. `GOOS=windows CGO_ENABLED=0 go build -o krot-agent.exe ./cmd/krot-agent`.
2. Релиз в `ZaininDH/krot` (страница релизов), ассеты: `krot-agent.exe`,
   `krot-agent.exe.sha256`, `stable.json`, `stable.json.sig`.
3. Установка на MeowPC через WinRM: скачать, запустить `krot-agent install`,
   проверить enroll (код машины появляется в панели), репорт, карточка с настоящим
   железом Xeon E5-2666 v3, RustDesk ID.
4. Установка с релизной страницы браузером — ручной путь, который должен работать
   без GitHub-креденталов на машине.

## Чек-лист исполнителя

- Каждый шаг: тест → код → тест зелёный → коммит.
- `GOOS=windows go build ./cmd/krot-agent` проверять после каждого шага,
  `GOOS=linux go test ./internal/agent/` — тесты на дампах.
- Агент не отправляет поля панели; панель не пишет железо.
- Никаких GitHub-креденталов на машине агента.
