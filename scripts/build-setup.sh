#!/usr/bin/env bash
# Сборка инсталлятора агента krot для Windows: иконка, ресурсы (манифест UAC+DPI,
# версия файла), сборка, самоподпись сертификатом из /root/.secrets/krot.
#
# На хосте нужны: go, x86_64-w64-mingw32-windres (apt: binutils-mingw-w64),
# osslsigncode (apt: osslsigncode) — без сертификата сборка остаётся неподписанной.
#
# Запуск: scripts/build-setup.sh [версия] [путь]
set -euo pipefail
cd "$(dirname "$0")/.."

v=${1:-dev}
out=${2:-/tmp/opencode/setup/krot-setup.exe}
mkdir -p "$(dirname "$out")"

# иконка: глиф агента («кольцо с точкой») во всех размерах Windows-иконки
(cd cmd/krot-setup && go run ../../scripts/genicon > icon.ico)
# ресурсы: иконка, манифест (requireAdministrator + PerMonitorV2), версия файла
(cd cmd/krot-setup && x86_64-w64-mingw32-windres -O coff --preprocessor=cpp icon.rc resources.syso)

GOOS=windows CGO_ENABLED=0 go build -ldflags "-s -w -H=windowsgui -X main.Version=$v" -o "$out" ./cmd/krot-setup

# Самоподпись: PEM-сертификат и ключ; метка времени через TSA, без неё — если
# TSA недоступна. osslsigncode отказывается перезаписывать существующий файл —
# подпись пишется во временное имя и заменяет сборку.
cert=/root/.secrets/krot/codesign-cert.pem
key=/root/.secrets/krot/codesign-key.pem
if [[ -f "$cert" && -f "$key" ]]; then
  tmp="$out.signed"
  rm -f "$tmp"
  if osslsigncode sign -spc "$cert" -key "$key" -h sha256 \
      -ts http://timestamp.digicert.com -in "$out" -out "$tmp" 2>/dev/null; then
    echo "подписано с меткой времени"
  elif osslsigncode sign -spc "$cert" -key "$key" -h sha256 -in "$out" -out "$tmp" 2>/dev/null; then
    echo "подписано без метки времени (TSA недоступна)"
  else
    rm -f "$tmp"
    echo "ошибка подписи" >&2
    exit 1
  fi
  mv "$tmp" "$out"
else
  echo "сертификата нет — сборка без подписи"
fi

python3 - "$out" <<'PY'
import sys, hashlib, os
p = sys.argv[1]
sha = hashlib.sha256(open(p, 'rb').read()).hexdigest()
print(sha, os.path.basename(p))
open(p + '.sha256', 'w').write(sha + "  " + os.path.basename(p) + "\n")
PY