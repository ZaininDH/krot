#!/usr/bin/env bash
# E2E: enroll -> report -> approve -> panel -> export -> import -> keygen/sign/verify.
# Запуск: scripts/e2e.sh (нужны go, curl, python3).
set -euo pipefail
cd "$(dirname "$0")/.."

# порт: 8010 занят продактив-контейнером, e2e берёт свободный
PORT=${PORT:-8060}
BASE="http://127.0.0.1:$PORT"
DATA=$(mktemp -d)
SERVER=""
cleanup() {
  [[ -n "$SERVER" ]] && kill "$SERVER" 2>/dev/null
  rm -rf "$DATA"
}
trap cleanup EXIT

go build -o "$DATA/krot" ./cmd/krot
export KROT_DATA="$DATA"
export KROT_RELEASE_KEY="$DATA/release.key"
BIN="$DATA/krot"

py() { python3 -c "$1" ; }

step() { echo "== $*"; }

step "keygen"
$BIN keygen root | grep -q 'публичный'
$BIN keygen config | grep -q 'публичный'
$BIN keygen release | grep -q 'публичный'

step "admin add"
$BIN admin add boss secret-word-1 operator | grep -q 'аккаунт boss'

step "гео: установка офлайн-базы"
go run ./scripts/genmmdb > "$DATA/mmdb"
$BIN geo-update -from "$DATA/mmdb" 2>&1 | grep -q 'база установлена'

PANEL=$(dirname "$0")/../web/dist
step "serve"
# панель подключена: тот же бинарник отдаёт статику; cookie без Secure —
# локальный http без TLS (за NPM cookie остаются Secure)
$BIN serve --port "$PORT" ${PANEL:+--panel "$PANEL"} --insecure-cookie &
SERVER=$!
sleep 1
curl -fsS "$BASE/api/v1/healthz" | grep -q '"status":"ok"'

step "панель: статика"
# index.html собирается с htm, в нем wordmark krot
[[ -s "$PANEL/index.html" ]] && curl -fsS "$BASE/" | grep -q 'krot'

step "enroll"
ENROLL='{"agent_uuid":"11111111-1111-1111-1111-111111111111","fingerprint":{"smbios_uuid":"4E6F9C2A-1111","macs":["0A:E0:AF:44:11:22"],"disk_serials":["W5D8"]},"hostname":"MEOW-PC","source":"agent","requested_code":""}'
RESP=$(curl -fsS -X POST "$BASE/api/v1/enroll" -H 'Content-Type: application/json' -d "$ENROLL")
CRED=$(py "import sys,json;print(json.loads(sys.stdin.read())['credential'])" <<<"$RESP")
CODE=$(py "import sys,json;print(json.loads(sys.stdin.read())['device_code'])" <<<"$RESP")
[[ $CRED == krt1_* ]]
[[ $CODE == KR-* ]]

# REPORT с плейсхолдером __T__: время подставляется при отправке, снимки
# различаются collected_at (dup-проверка — device+sha256+collected_at)
send_report() {
  printf '%s' "${REPORT//__T__/$1}" | curl -fsS -X POST "$BASE/api/v1/report" \
    -H "Authorization: Bearer $CRED" -H 'Content-Type: application/json' \
    -H "X-Forwarded-For: $2" --data-binary @-
}
t() { date -u -d "-$1 minutes" +%Y-%m-%dT%H:%M:%SZ; }

step "report до одобрения: device_pending"
REPORT="{\"agent_uuid\":\"11111111-1111-1111-1111-111111111111\",\"report\":{\"agent_version\":\"1.0.0\",\"collected_at\":\"__T__\",\"modules\":[\"base\",\"cpu\"],\"errors\":[],\"base\":{\"hostname\":\"MEOW-PC\",\"os_name\":\"Windows 11 Pro\",\"os_build\":\"10.0.22631\",\"arch\":\"amd64\",\"uptime_sec\":4122,\"logged_user\":\"Meow\",\"console_user\":\"Meow\"},\"cpu\":{\"name\":\"Xeon E5-2666 v3\",\"cores\":10,\"logical\":10,\"speed_mhz\":2900}}}"
set +e
CODE_RESP=$(printf '%s' "${REPORT//__T__/$(t 30)}" | curl -s -o "$DATA/pending.json" -w '%{http_code}' \
  -X POST "$BASE/api/v1/report" -H "Authorization: Bearer $CRED" -H 'Content-Type: application/json' \
  -H "X-Forwarded-For: 127.0.0.1" --data-binary @-)
set -e
[[ $CODE_RESP == 403 ]]
grep -q device_pending "$DATA/pending.json"

step "login"
LOGIN=$(curl -fsS -c "$DATA/cookies" -X POST "$BASE/api/v1/login" -H 'Content-Type: application/json' \
  -d '{"login":"boss","password":"secret-word-1"}')
echo "$LOGIN" | grep -q '"role":"operator"'
# cookie-файл curl: поля через таб; name — 6-е, value — 7-е
getcookie() { awk -F'\t' -v n="$2" '$6 == n {print $7}' "$1" | tail -1; }
CSRF=$(getcookie "$DATA/cookies" krot_csrf)
SESSION=$(getcookie "$DATA/cookies" krot_session)
[[ -n "$CSRF" && -n "$SESSION" ]]

step "approve из панели"
APPROVE=$(curl -fsS -X POST "$BASE/api/v1/devices/$CODE/approve" -b "$DATA/cookies" \
  -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' -d '{}')
echo "$APPROVE" | grep -q '"state":"active"'

step "report после одобрения"
RESP=$(send_report "$(t 20)" 127.0.0.1)
echo "$RESP" | grep -q '"status":"ok"'

step "тот же снимок — duplicate"
RESP=$(send_report "$(t 20)" 127.0.0.1)
echo "$RESP" | grep -q '"status":"duplicate"'

step "гео: базовая линия и machine_left_office"
# 127.0.0.1 (первый бит 0, второй 0) -> Санкт-Петербург; 203.0.113.9 -> Москва
send_report "$(t 15)" 3.3.3.3 | grep -q '"status":"ok"'
send_report "$(t 10)" 3.3.3.3 | grep -q '"status":"ok"'
RESP=$(send_report "$(t 5)" 203.0.113.9)
echo "$RESP" | grep -q '"status":"ok"'
EVENTS=$(curl -fsS -b "$DATA/cookies" "$BASE/api/v1/events?type=machine_left_office")
echo "$EVENTS" > "$DATA/events1.json"
echo "$EVENTS" | grep -q 'Санкт-Петербург'
# повтор в чужом городе событие не множит: Москва вошла в базовую линию
send_report "$(t 4)" 203.0.113.9 >/dev/null
curl -fsS -b "$DATA/cookies" "$BASE/api/v1/events?type=machine_left_office" \
  | grep -q 'Москва'
n=$(curl -fsS -b "$DATA/cookies" "$BASE/api/v1/events?type=machine_left_office" \
  | py "import sys,json;print(len(json.load(sys.stdin)['events']))")
[[ "$n" == 1 ]]

step "поле: значение и справочник"
curl -fsS -X POST "$BASE/api/v1/fields" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' \
  -d '{"name":"местоположение","type":"location","required":true,"position":1,"visible":true}' >/dev/null
curl -fsS -X POST "$BASE/api/v1/locations" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' -d '{"city":"Москва","room":"Офис 1","kind":"office"}' >/dev/null
curl -fsS -X POST "$BASE/api/v1/devices/$CODE/fields" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' -d '{"field_id":1,"value":"1"}' | grep -q '"value":"1"'

step "группы: создание, назначение, удаление расцепляет"
GID=$(curl -fsS -X POST "$BASE/api/v1/groups" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' -d '{"name":"Офис МСК","description":"столица"}' \
  | py "import sys,json;print(json.load(sys.stdin)['id'])")
curl -fsS -X POST "$BASE/api/v1/devices/$CODE/group" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' -d "{\"group_id\":$GID}" >/dev/null
curl -fsS -b "$DATA/cookies" "$BASE/api/v1/devices" | grep -q "\"group_id\":$GID"
curl -fsS -X DELETE "$BASE/api/v1/groups/$GID" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" -d '{}' >/dev/null
curl -fsS -b "$DATA/cookies" "$BASE/api/v1/devices" | grep -q '"group_id":0'

step "неверный пароль: invalid_credentials"
set +e
LCODE=$(curl -s -o "$DATA/badlogin.json" -w '%{http_code}' -X POST "$BASE/api/v1/login" \
  -H 'Content-Type: application/json' -d '{"login":"boss","password":"неверный"}')
set -e
[[ $LCODE == 401 ]]
grep -q invalid_credentials "$DATA/badlogin.json"

step "карточка: железо, пользователь, последний репорт"
DETAIL=$(curl -fsS -b "$DATA/cookies" "$BASE/api/v1/devices/$CODE")
echo "$DETAIL" | grep -q 'Xeon'
echo "$DETAIL" | grep -q 'Meow'
echo "$DETAIL" | grep -q '"online":true'

step "сводка и CSV"
curl -fsS -b "$DATA/cookies" "$BASE/api/v1/summary" | grep -q 'total'
curl -fsS -b "$DATA/cookies" "$BASE/api/v1/export.csv" | grep -q rustdesk_id

step "review"
# reviewer (viewer) не изменяет
$BIN admin add viewer secret-word-2 viewer >/dev/null
VC=$(mktemp)
curl -fsS -c "$VC" -X POST "$BASE/api/v1/login" -H 'Content-Type: application/json' \
  -d '{"login":"viewer","password":"secret-word-2"}' >/dev/null
VCSRF=$(getcookie "$VC" krot_csrf)
set +e
VCODE=$(curl -s -o "$VC.json" -w '%{http_code}' -X POST "$BASE/api/v1/devices/$CODE/approve" -b "$VC" \
  -H "X-CSRF-Token: $VCSRF" -H 'Content-Type: application/json' -d '{}')
set -e
[[ $VCODE == 403 ]]

step "блок с причиной, отзыв credential"
curl -fsS -X POST "$BASE/api/v1/devices/$CODE/block" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' -d '{"reason":"уволен"}' >/dev/null
set +e
BCODE=$(printf '%s' "${REPORT//__T__/$(t 3)}" | curl -s -o "$DATA/blocked.json" -w '%{http_code}' \
  -X POST "$BASE/api/v1/report" -H "Authorization: Bearer $CRED" -H 'Content-Type: application/json' \
  -H "X-Forwarded-For: 127.0.0.1" --data-binary @-)
set -e
[[ $BCODE == 403 ]]
grep -q уволен "$DATA/blocked.json"
curl -fsS -X POST "$BASE/api/v1/devices/$CODE/revoke" -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" -d '{}' >/dev/null
set +e
RCODE=$(printf '%s' "${REPORT//__T__/$(t 2)}" | curl -s -o "$DATA/revoked.json" -w '%{http_code}' \
  -X POST "$BASE/api/v1/report" -H "Authorization: Bearer $CRED" -H 'Content-Type: application/json' \
  -H "X-Forwarded-For: 127.0.0.1" --data-binary @-)
set -e
[[ $RCODE == 401 ]]
grep -q credential_expired "$DATA/revoked.json"

step "ключи: sign / check / authorize"
printf '{"config_version":1,"fleet_id":"krot-office"}' > "$DATA/config.json"
SIG=$($BIN sign "$DATA/config.key" "$DATA/config.json")
# ключ роли не проходит по цепочке, пока root его не авторизовал
if $BIN check config "$DATA/config.json" "$SIG"; then
  echo "check принял неавторизованный ключ роли"; exit 1
fi
$BIN authorize config 2>&1 | grep -q 'авторизована'
$BIN authorize release 2>&1 | grep -q 'авторизована'
$BIN check config "$DATA/config.json" "$SIG" | grep -q 'цепка проходит'
printf ' tampered' >> "$DATA/config.json"
if $BIN check config "$DATA/config.json" "$SIG"; then
  echo "check принял подделанное тело"; exit 1
fi
# корень доверия публикуется как root.json
[[ -s "$DATA/root.json" ]]

step "релизы: загрузка, канал, цепочка, скачивание"
# сервер подписывает канал release-ключом и раздаёт его анонимно
printf 'fake-agent-binary-e2e' > "$DATA/agent.exe"
RC=$(curl -s -o "$DATA/release.json" -w '%{http_code}' -X POST "$BASE/api/v1/releases" \
  -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -F version=1.0.0 -F channel=stable -F "file=@$DATA/agent.exe")
[[ $RC == 200 ]] || { cat "$DATA/release.json"; exit 1; }
SHA=$(py "import json;print(json.load(open('$DATA/release.json'))['sha256'])")
LSHA=$(sha256sum "$DATA/agent.exe" | cut -d' ' -f1)
[[ "$SHA" == "$LSHA" ]]
# канал и подпись скачиваются, цепочка проходит по файлам с сервера
curl -fsS "$BASE/releases/stable.json" -o "$DATA/chan.json"
curl -fsS "$BASE/releases/stable.sig" -o "$DATA/chan.sig"
$BIN check release "$DATA/chan.json" "@$DATA/chan.sig" | grep -q 'цепка проходит'
# бинарник скачивается байт в байт; неизвестная версия — 404
curl -fsS "$BASE/releases/download/stable/1.0.0/agent.exe" -o "$DATA/dl.exe"
cmp "$DATA/dl.exe" "$DATA/agent.exe"
set +e
D404=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/releases/download/stable/9.9.9/agent.exe")
set -e
[[ $D404 == 404 ]]
# версия канала только растёт
set +e
R422=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/api/v1/releases" \
  -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" \
  -F version=0.9.0 -F channel=stable -F "file=@$DATA/agent.exe")
set -e
[[ $R422 == 422 ]]
# список панели содержит релиз
curl -fsS "$BASE/api/v1/releases" -b "$DATA/cookies" | grep -q '1.0.0'

step "инсталлятор: загрузка и скачивание"
printf 'fake-installer-e2e' > "$DATA/setup.exe"
SC=$(curl -s -o "$DATA/setupup.json" -w '%{http_code}' -X POST "$BASE/api/v1/setup" \
  -b "$DATA/cookies" -H "X-CSRF-Token: $CSRF" -F version=test -F "file=@$DATA/setup.exe")
[[ $SC == 200 ]] || { cat "$DATA/setupup.json"; exit 1; }
curl -fsS "$BASE/install.exe" -o "$DATA/setupdl.exe"
cmp "$DATA/setupdl.exe" "$DATA/setup.exe"
curl -fsS "$BASE/api/v1/setup" -b "$DATA/cookies" | grep -q '"uploaded":true'

step "export / import"
$BIN export "$DATA/dump.json"
DATA2=$(mktemp -d)
KROT_DATA="$DATA2" $BIN import "$DATA/dump.json"
n=$(KROT_DATA="$DATA2" $BIN export - | py "import sys,json;print(len(json.load(sys.stdin)['devices']))")
[[ "$n" == 1 ]]
c=$(KROT_DATA="$DATA2" $BIN export - | py "import sys,json;print(len(json.load(sys.stdin)['credentials']))")
[[ "$c" == 1 ]]
k=$(KROT_DATA="$DATA2" $BIN export - | py "import sys,json;print(len(json.load(sys.stdin)['users']))")
[[ "$k" == 2 ]]

step "инсталлятор"
# iex (iwr ...) исполняет текст как единое выражение: BOM перед # ломает
# первую строку (PowerShell видит командой текст комментария), кириллица без
# BOM читается как ANSI. Скрипт должен быть ASCII и начинаться с #
ps="scripts/install.ps1"
if head -c 3 "$ps" | od -An -tx1 | tr -d ' \n' | grep -q '^efbbbf'; then
  echo "BOM в инсталляторе: iex (iwr ...) ломает первую строку"; exit 1
fi
[[ $(head -c 1 "$ps") == "#" ]]
nonascii=$(tr -cd '\200-\377' < "$ps" | wc -c)
[[ "$nonascii" == 0 ]] || { echo "не-ASCII в инсталляторе"; exit 1; }
grep -q 'IsUserAnAdmin' cmd/krot-agent/main_windows.go   # права проверяет агент
grep -q 'install.log' "$ps"          # журнал установки печатается
grep -q 'status.json' "$ps"
grep -q 'sha256' "$ps"
grep -q 'SilentlyContinue' "$ps"     # службы может ещё не быть

step "сборка агента"
# агент поднимается из HKLM Run: консольный бинарник висит чёрным окном
grep -q 'windowsgui' scripts/build-agent.sh

echo "E2E: пройдено"
