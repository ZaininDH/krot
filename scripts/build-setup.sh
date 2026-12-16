#!/usr/bin/env bash
# Сборка инсталлятора агента для Windows. windowsgui обязателен: у инсталлятора
# своё GUI-окно, консольное чёрное окно рядом с ним не нужно (по образцу
# build-agent.sh — там же причина).
#
# Запуск: scripts/build-setup.sh [версия] /tmp/opencode/setup/krot-setup.exe
set -euo pipefail
cd "$(dirname "$0")/.."

v=${1:-dev}
out=${2:-/tmp/opencode/setup/krot-setup.exe}
mkdir -p "$(dirname "$out")"
GOOS=windows CGO_ENABLED=0 go build -ldflags "-s -w -H=windowsgui -X main.Version=$v" -o "$out" ./cmd/krot-setup
python3 - "$out" <<'PY'
import sys, hashlib, os
p = sys.argv[1]
sha = hashlib.sha256(open(p, 'rb').read()).hexdigest()
print(sha, os.path.basename(p))
open(p + '.sha256', 'w').write(sha + "  " + os.path.basename(p) + "\n")
PY