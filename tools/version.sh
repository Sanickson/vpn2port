#!/usr/bin/env bash
# Версия как у AvianFire: база из файла VERSION плюс число коммитов после тега v<база>
# (на самом теге 0.1, дальше 0.1.1). Без git или тега — сама база; в публичной копии истории нет,
# tools/publish.sh кладёт в VERSION уже готовое значение.
set -euo pipefail
cd "$(dirname "$0")/.."
base="$(tr -d '[:space:]' < VERSION)"
count="$(git rev-list --count "v$base..HEAD" 2>/dev/null || echo 0)"
if [ "$count" -gt 0 ]; then echo "$base.$count"; else echo "$base"; fi
