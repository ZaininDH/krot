#!/usr/bin/env bash
# Сборка агента для Windows. windowsgui обязателен: консольный бинарник,
# поднятый из HKLM Run, висит чёрным окном рядом со значком лотка, и вывод
# лотка уходит в консоль, которой никто не видит. Журнал лотка пишется в
# C:\ProgramData\krot\tray.log, консоль не нужна.
#
# Запуск: scripts/build-agent.sh 1.0.27 /tmp/opencode/agent/krot-agent.exe
set -euo pipefail
cd "$(dirname "$0")/.."

v=${1:?версия}
out=${2:-/tmp/opencode/agent/krot-agent.exe}
mkdir -p "$(dirname "$out")"
GOOS=windows CGO_ENABLED=0 go build -ldflags "-s -w -H=windowsgui -X main.Version=$v" -o "$out" ./cmd/krot-agent
python3 - "$out" <<'PY'
import sys, hashlib, os
p = sys.argv[1]
sha = hashlib.sha256(open(p, 'rb').read()).hexdigest()
print(sha, os.path.basename(p))
open(p + '.sha256', 'w').write(sha + "  krot-agent.exe\n")
PY
