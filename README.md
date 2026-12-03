# krot

Учёт офисной техники: Windows-машины с агентом + устройства, записанные руками
(принтеры, роутеры, Apple, Linux). Один бинарник отдаёт панель и API по одному
порту; TLS и домен — на Nginx Proxy Manager.

## Запуск (Enigma, 192.168.1.35)

```
docker build -t krot .
docker run -d --name krot --restart unless-stopped -p 8010:8010 \
  -v /opt/krot/data:/data --env-file /root/.secrets/krot/container.env krot
```

`container.env`:

```
KROT_DATA=/data
KROT_REPO=ZaininDH/krot
KROT_CONFIG_KEY=/data/config.key
KROT_FLEET=krot-office
KROT_GITHUB_TOKEN=<токен GitHub>
```

Каталог `/opt/krot/data` принадлежит пользователю контейнера (`65532:65532` —
`nonroot` в distroless). Каталог, созданный root'ом, контейнер не использует.

Аккаунты панели (пароль не короче 10 знаков):

```
docker run --rm -v /opt/krot/data:/data --env-file /root/.secrets/krot/container.env \
  --entrypoint /krot krot admin add <login> <пароль≥10> operator
docker run --rm -v /opt/krot/data:/data --env-file /root/.secrets/krot/container.env \
  --entrypoint /krot krot admin passwd <login> <пароль≥10>
```

Пароль первого аккаунта записан в `/root/.secrets/krot/panel_admin` (600).
Пароль меняется командой `admin passwd`, аккаунт не пересоздаётся.

## Ключи

- `root` — офлайн, на Enigma в `/root/.secrets/krot` (600), вне контейнера. Он
  авторизует ключи ролей.
- `config`, `release` — на сервере, в `/opt/krot/data` (600). Ими сервер
  подписывает конфигурацию и релизы.

```
KROT_DATA=/root/.secrets/krot krot keygen root
KROT_DATA=/root/.secrets/krot krot keygen config
KROT_DATA=/root/.secrets/krot krot keygen release
KROT_DATA=/root/.secrets/krot krot authorize config
KROT_DATA=/root/.secrets/krot krot authorize release
KROT_GITHUB_TOKEN=… KROT_REPO=ZaininDH/krot krot publish /root/.secrets/krot/root.json
```

Проверка цепочки — единственный источник чтения (spec §18):

```
krot check config config.json @config.sig
```

Публичный репозиторий `ZaininDH/krot` содержит `root.json`, `config.json`,
`config.sig`, релизы. Секретов в нём нет: приватные ключи и токены в репозиторий
не попадают. Агент читает репозиторий анонимно и проверяет подпись локально.

## Гео

Город по публичному IP берётся из офлайн-файла GeoLite2; интернет для репортов
не нужен. Файл ставится командой:

```
krot geo-update -from GeoLite2-City.mmdb
```

`GeoLite2-City.mmdb` требует лицензионного ключа MaxMind. Ключ отложен, поэтому
в репозитории есть генератор тестовой базы (`go run ./scripts/genmmdb`): формат
настоящий (MaxMind DB 2.0), данные — две сети. Без файла гео молчит: репорты и
панель работают, событий `machine_left_office` просто нет.

## Команды

```
krot serve                        панель и API на одном порту (--port, --panel)
krot serve --insecure-cookie      cookie без Secure: локальный http без TLS
krot admin add <login> <пароль> [role]
krot admin passwd <login> <пароль>
krot keygen <root|config|release>
krot authorize <config|release>
krot sign <key> <file>
krot verify <pub> <file> <sig>
krot check <role> <file> <sig|@файл>
krot publish <file>
krot export <file|->            выгрузка всей базы (0600)
krot import <file>              загрузка выгрузки
krot migrate-db <из> <в>        SQLite -> PostgreSQL
krot geo-update -from <файл.mmdb>
```

## Проверки

```
go test ./...
bash scripts/e2e.sh
```

`scripts/e2e.sh` поднимает сервер на временном каталоге и свободном порту
(`PORT`, по умолчанию 8060 — 8010 занят продактив-контейнером) и проходит:
keygen → admin → гео → статика панели → enroll → report до одобрения → login →
approve → report → duplicate → поля → карточка → сводка → CSV → viewer (403) →
блок с причиной → отзыв credential → ключи → export/import.

## Панель

Панель собирается в `web/dist` (`npm run build`) и лежит в репозитории, чтобы
`docker build` не требовал npm. Тот же бинарник отдаёт статику и API
(`serve --panel /panel`); маршруты — hash (`#/devices`, `#/device/KR-7F3K`),
поэтому серверу не нужен SPA-fallback. Экраны: список машин, карточка, события,
справочники (поля/люди/помещения), пользователи, конфигурация, выгрузка.

Роли: `viewer` читает, `operator` изменяет. Кнопок изменений у `viewer` нет —
панель их не рисует, сервер отвечает 403. Сессия — httpOnly cookie
(`SameSite=Strict`), изменения требуют `X-CSRF-Token` из second-cookie. За TLS
(Nginx Proxy Manager) cookie стоят `Secure`; локальный http без TLS требует
`--insecure-cookie`, иначе браузер cookie не принимает.

Список машин содержит подсказки по каждой машине (CPU, RAM, свободно,
пользователь, город/помещение, владелец, RustDesk) одним запросом: панель не
делает N запросов. Второстепенные колонки на узком экране скрываются, таблица
скроллится; код машины и hostname не рвём.

## Что пока не сделано

- Прокси-хост `krot.zaininlab.ru → http 192.168.1.35:8010` в Nginx Proxy
  Manager и сертификат Let's Encrypt: без него `https://krot.zaininlab.ru/`
  отвечает `tlsv1 unrecognized name`. A-запись DNS уже есть. Хост в NPM — общее
  инфраструктурное изменение, оно делается по явной команде владельца.
- Агент Windows (`cmd/krot-agent`) и страница релизов.
- Лицензионный ключ MaxMind: гео работает на тестовой базе.
