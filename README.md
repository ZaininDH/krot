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

Первый аккаунт панели:

```
docker run --rm -v /opt/krot/data:/data --env-file /root/.secrets/krot/container.env \
  --entrypoint /krot krot admin add <login> <пароль≥10> operator
```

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
krot admin add <login> <пароль> [role]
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

`scripts/e2e.sh` поднимает сервер на временном каталоге и проходит: keygen →
admin → гео → enroll → report до одобрения → login → approve → report →
duplicate → поля → карточка → сводка → CSV → viewer (403) → блок с причиной →
отзыв credential → ключи → export/import.

## Плита

Панель собирается в `web/dist` (`npm run build`) и попадает в образ; без сборки
каталог пустой, панель не отдаётся, API работает.

## Что пока не сделано

- Прокси-хост `krot.zaininlab.ru → http 127.0.0.1:8010` в Nginx Proxy Manager и
  сертификат Let's Encrypt: без него `https://krot.zaininlab.ru/` отвечает
  `tlsv1 unrecognized name`. A-запись DNS уже есть.
- Панель (UI): API готов, сборка `web/dist` не собрана.
- Агент Windows (`cmd/krot-agent`) и страница релизов.
- Лицензионный ключ MaxMind.
