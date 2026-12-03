#!/bin/sh
# Резервная выгрузка базы krot (spec §12): export пишется в /root/backups/krot,
# файл 600, имя с датой. Хранится 14 последних.
set -e
dir=/root/backups/krot
mkdir -p "$dir"
f="$dir/$(date -u +%Y-%m-%d).json"
docker run --rm -v /opt/krot/data:/data --env-file /root/.secrets/krot/container.env \
  --entrypoint /krot krot export - > "$f"
chmod 600 "$f"
# export пишет в stdout по пути «-»; пустой файл — значит база не открылась
if [ "$(wc -c < "$f")" -lt 100 ]; then
  echo "export пустой: $f" >&2
  exit 1
fi
ls -1t "$dir" | tail -n +15 | xargs -r -I{} rm -f "$dir/{}"
echo "backup: $f $(wc -c < "$f")"
