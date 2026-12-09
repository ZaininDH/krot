# krot: группы устройств и типографика — план реализации

Спека: `docs/specs/2026-12-08-krot-groups-design.md` (принята 2026-12-08).

Порядок задач = два коммита: задачи 1–4 + проверка (коммит 1 «группы, backend+панель»),
задачи 5–8 + проверка (коммит 2 «типографика и текстовые фиксы»). Коммиты — только
по явной просьбе владельца; в плане они помечены как естественные границы.

Перед каждой задачей: `go build ./... && go vet ./...` зелёные, тесты задачи красные
(TDD: сначала падающий тест, затем код).

## Задача 1. Store: таблица device_group + group_id

**Файлы:** `internal/store/migrations.go`, `internal/store/sqlite.go`,
`internal/store/store.go` (интерфейс + struct Device), новый `internal/store/store_groups.go`,
`internal/store/store_list.go` (deviceCols, scanDevices).

1. Тест `internal/store/store_groups_test.go` (падает):
   - `TestGroupCRUD`: AddGroup (имя, описание) → ListGroups по position →
     UpdateGroup (переименовать, position) → DeleteGroup;
   - дубликат имени → `ErrDuplicate`; пустое имя → ошибка;
   - `TestSetDeviceGroup`: назначить машине группу, ListDevices отдаёт group_id,
     SetDeviceGroup(0) снимает;
   - `TestDeleteGroupUnlinks`: удаление группы → у машин group_id = 0, машины целы;
   - round-trip Dump/Restore с группой и group_id (в тесте export, если есть файл).
2. Миграция 3 в `migrations.go`, оба диалекта, текстом как у миграций 1–2:

```sql
CREATE TABLE device_group (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT UNIQUE NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE device ADD COLUMN group_id INTEGER NOT NULL DEFAULT 0;
```

(в postgres: `id SERIAL PRIMARY KEY`, `ALTER TABLE device ADD COLUMN group_id INTEGER NOT NULL DEFAULT 0` —
см. как миграция 1 оформлена для pg, образцов не выдумывать). В `syncSequences` —
последовательность `device_group` по образцу `field_def_seq`.
3. `store.go`: struct `Device` получает поле `GroupID int64 \`json:"group_id"\`` (после
   LinkedID); интерфейс Store получает:

```go
ListGroups() ([]DeviceGroup, error)
AddGroup(g DeviceGroup) (DeviceGroup, error)
UpdateGroup(g DeviceGroup) error
DeleteGroup(id int64) error
SetDeviceGroup(deviceID, groupID int64) error
```

и тип `type DeviceGroup struct { ID int64; Name string; Description string; Position int }`
(по образцу `Person`).
4. `sqlite.go`: в `deviceCols` добавить `d.group_id` (в конце списка колонок, чтобы
   `strings.Split(deviceCols, ", ")` и скан `scanDevices` не разъезжались — колонку
   добавить и в SQL, и в скан одним куском).
5. `store_groups.go` по образцу `store_extra.go` (AddPerson/UpdatePerson): AddGroup
   ставит `position = max(position)+1`, если не задан; дубликат → ErrDuplicate через
   тот же `strings.Contains(err, "UNIQUE")`-приём; DeleteGroup делает две транзакции
   как DeletePerson (сначала `UPDATE device SET group_id = 0 WHERE group_id = ?`).

**Проверка:** `go test ./internal/store/ -run TestGroup -v` зелёные; `go build ./...`.

## Задача 2. Export/import/CSV с группами

**Файлы:** `internal/store/store_export.go`, `internal/store/csv.go` (или где
`buildCSV` — grep `buildCSV`).

1. Тест: Dump→Restore в новую базу сохраняет группу, device.group_id и позиции
   (расширить существующий round-trip-тест, не плодить файл).
2. `Dump` получает поле `Groups []DeviceGroup \`json:"groups"\``; Dump наполняет,
   Restore пишет строки до devices (порядок INSERT не важен, FK нет).
3. CSV: колонка «Группа» после «Город» — имя группы по group_id, «» если 0.
   Заголовок растёт — проверить, что тесты CSV (grep `csv` в store-тестах) обновлены.

**Проверка:** `go test ./internal/store/` целиком зелёный.

## Задача 3. API: группы и назначение

**Файлы:** `internal/api/panel.go` (registerPanel + обработчики), `internal/api/errors.go`
(только код invalid_credentials — задача 7; здесь не трогаем).

1. Тесты в `internal/api/panel_test.go` (падают):
   - viewer: `GET /api/v1/groups` → 200, `POST` → 403 `role_required`;
   - operator: POST создаёт (position следующий), дубликат имени → 422;
   - PUT меняет имя/описание/позицию; DELETE расцепляет машину;
   - `POST /api/v1/devices/{code}/group` назначает; `{"group_id":0}` снимает;
     чужой code → 404 `unknown_device`;
   - `GET /api/v1/devices` отдаёт `group_id` у устройств;
   - неверный пароль → код `invalid_credentials` (задача 7, но тест пишем здесь же).
2. Обработчики по образцу people/locations (panel.go:518–560):

```go
mux.Handle("GET /api/v1/groups", s.session(s.listGroups))
mux.Handle("POST /api/v1/groups", s.requireRole(s.addGroup))
mux.Handle("PUT /api/v1/groups/{id}", s.requireRole(s.updateGroup))
mux.Handle("DELETE /api/v1/groups/{id}", s.requireRole(s.deleteGroup))
mux.Handle("POST /api/v1/devices/{code}/group", s.requireRole(s.setDeviceGroup))
```

(точные имена обёрток — как в registerPanel для people; не выдумывать). Журнал:
`group_added`/`group_removed` через `s.event` по образцу `person_added`; смена группы
машины — `device_group_set` (payload: device code, group name). Событийные типы
свободны (журнал не ограничен enum-ом, проверить grep по event-тестам).
3. `deviceDetail` уже отдаёт device целиком — group_id поедет автоматически после
   задачи 1; проверить тестом.

**Проверка:** `go test ./internal/api/` зелёный.

## Задача 4. Панель: справочник «Группы» + секции списка + ряд в карточке

**Файлы:** `web/src/types.ts`, `web/src/views/registry.tsx`,
`web/src/views/devices.tsx`, `web/src/views/detail.tsx`.

1. `types.ts`: `export type DeviceGroup = { id: number; name: string; description: string; position: number };`
   и `group_id: number` в `Device`.
2. **Registry:** блок «Группы» между «Людьми» и «Пользователями» (порядок секций в
   файле — по текущему). Ряд по образцу строк «Людей»: имя (fs-s), описание
   (fs-xs muted, обрезка), контролы: переименовать+описание (Prompt-форма две строки:
   Input имя, Textarea описание), ↑/↓ (два PUT, позиция меняется у двух групп —
   обновить локальный массив и сохранить позиции), удалить (AlertDialog: «N машин
   останутся без группы»). Кнопка «+ группа» → форма с пустыми полями. Ошибки —
   ErrNote в карточке как у людей. Viewer — список без контролов (роль из
   `props.session.role`).
3. **Devices list:** заменить статусные секции «Онлайн/Офлайн» на:
   - «Ожидают одобрения» — без изменений (текущая карточка);
   - секции групп: `groups.sort(position)`, для каждой — `<PanelCard>` с заголовком
     «Имя · N» и подсказкой-описанием, внутри `DeviceTable`; сворачивание —
     `useState` + localStorage `krot.groups` (Record<string, boolean> по id),
     образец `krot.sections` в detail.tsx:50;
   - «Без группы» — одобренные `group_id = 0`;
   - «Заблокировано» — без изменений;
   - загрузка групп: `api("/groups")` в том же `load()`; при ошибке — ErrNote и
     плоский список одобренных без секций (данные важнее разметки);
   - строка `DeviceTable` получает чип статуса: `Chip` (ui.tsx) «онлайн»/«офлайн»
     по `isOnline(dev)`, цвет как в старых секциях (зелёный/серый — взять классы
     существующего Chip);
   - пустые секции при активном фильтре (q/state/city) не рендерить.
4. **Detail:** в секции «Учёт» (detail.tsx:701) ряд «Группа»: operator —
   `EnumSelect` (options: {value:"0",label:"без группы"} + группы), onSave →
   `api("POST", "/devices/"+code+"/group", {group_id})`, оптимистично как
   FieldControl.commit; viewer — текст. Группы тянутся в `load()` карточки.

**Проверка:** `cd web && npm run build` без ошибок; `go build ./...`; визуальный
прогон на копии панели (рецепт: cp krot.db, admin add, serve --port 8061
--insecure-cookie): секции со скриншота, справочник, карточка.

## Задача 5. Шрифты локально

**Файлы:** `web/package.json`, `web/src/main.tsx`, `web/src/index.css`, `web/index.html`.

1. `npm i @fontsource-variable/inter @fontsource-variable/jetbrains-mono`;
   `npm un @fontsource-variable/geist` (проверить grep по src, что нигде не
   импортируется).
2. `main.tsx`: вверху `import "@fontsource-variable/inter";` и
   `import "@fontsource-variable/jetbrains-mono";`.
3. `index.css`: удалить ручные `@font-face` (строки 11–27) и импорт geist.
   `--font-sans`/`--font-mono` остаются как есть (семейства те же, теперь с
   кириллицей и пинингом версии).
4. `index.html`: `theme-color` → `#16171a`.

**Проверка:** `npm run build`; grep в `web/dist/assets/*.css` на `cyrillic`
(субсеты должны появиться); скриншот — русская графика шрифта та же по начертанию.

## Задача 6. payloadText и журнал

**Файлы:** `web/src/format.ts` (payloadText, строки 154–171).

1. Тест: если в web нет тест-раннера (проверить package.json), логику оформить
   как чистую функцию `changeText(c: Change): string` и экспортировать из format.ts;
   проверка — через сборку и журнал копии панели (событие hardware_changed с 5+
   изменениями: «ещё N» на месте, `[object Object]` исчез).
2. Элемент `changes`: `модуль: путь «было» → «стало»`; from=="" → `добавлен: путь
   «стало»`; to=="" → `удалён: путь «было»`; модуль по MODULE_WORDS (есть в
   format.ts), падать на слово модуля, если не знаю — «модуль». Показывать первые
   3, затем «ещё N»; разделитель « · ».
3. Остальные ветки payloadText не трогать.

## Задача 7. invalid_credentials

**Файлы:** `internal/api/errors.go`, `internal/api/panel_auth.go` (строки 151, 159),
guard-тест списка кодов (grep `Codes` в internal/api), `docs/spec.md` (§9),
`internal/agent` — НЕ трогать.

1. В errors.go: `ErrInvalidCredentials = APIError{"invalid_credentials", 401,
   "неизвестное имя или пароль"}` в панельную группу; комментарий «одиннадцать»
   → «двенадцать»; guard-тест (список кодов) обновить.
2. panel_auth.go:151,159 — заменить `ErrCredentialExpired` на
   `ErrInvalidCredentials` (обе точки: нет юзера и не сошёлся пароль).
3. spec.md §9: строка про коды панели — дополнить `invalid_credentials`.

**Проверка:** `go test ./...` целиком; e2e-шаг из задачи 8.

## Задача 8. Мелкие вёрстка-фиксы

**Файлы:** `web/src/views/devices.tsx` (строка 172), `web/src/views/detail.tsx`
(сетка плиток, строка 426), `web/src/ui.tsx` (Tile, строки 125–134).

1. Поиск: `w-[320px]` → `w-[420px] max-w-full` (замер: placeholder «поиск по
   hostname, IP, RustDesk ID, серийнику, MAC, пользователю» ~380 px при fs-s).
2. Плитки карточки машины: `grid-cols-[repeat(auto-fit,minmax(180px,1fr))]` →
   `sm:grid-cols-2 lg:grid-cols-3`; Tile получает `text-balance` на значение
   (ui.tsx:125). Плитки списка машин не трогать (у них своя сетка и sub-строки).
3. Проверка скриншотами копии панели: карточка (три в ряд, «15,7 ГБ» без разрыва),
   список (placeholder целиком).

## Задача 9. E2E

**Файлы:** `scripts/e2e.sh` (после шага про людей, ~строка 120).

```bash
step "группы"
curl -s -b "$JAR" -c "$JAR" -X POST "$BASE/api/v1/groups" -H "X-CSRF-Token: $CSRF" \
  -H "Content-Type: application/json" -d '{"name":"Офис МСК","description":"столица"}' | grep -q 'Офис МСК'
# назначить первой машине: id/code взять из списка
# GET /api/v1/devices отдаёт group_id; DELETE группы → group_id = 0
# неверный пароль:
curl -s -X POST "$BASE/api/v1/auth/login" -H "Content-Type: application/json" \
  -d '{"login":"boss","password":"неверный"}' | grep -q 'invalid_credentials'
```

(точные имена cookie/CSRF-переменных — как в e2e.sh для людей-шагов; не выдумывать).

**Проверка:** `scripts/e2e.sh` целиком зелёный.

## Финальная проверка (одна проходка, без циклов)

1. `go build ./... && go vet ./... && go test ./...` — зелено.
2. `scripts/e2e.sh` — зелёный.
3. `cd web && npm run build`; копия панели на :8061; скриншоты: список с секциями
   групп, справочник «Группы», карточка (сетка плиток), мобильная ширина списка.
4. `docs/specs/2026-12-08-krot-groups-design.md` — статус «реализовано».
5. Докер-образ не пересобирать: контейнер прода поднимается владельцем отдельно.