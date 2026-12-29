#!/usr/bin/env bash
# Собирает обе программы в bin/ с номером версии.
set -euo pipefail
cd "$(dirname "$0")/.."
version="$(tools/version.sh)"
[ "$(tools/name.sh)" = vpn2port ] || version="$version-dev"
flags="-s -w -X github.com/Sanickson/vpn2port/internal/version.Version=$version"
ext=""; appflags="$flags"
case "$(go env GOOS)" in
  windows) ext=".exe"; appflags="$flags -H=windowsgui" ;;   # без окна консоли
  darwin)
    # если выбран старый Xcode, а SDK новее, линковщик не читает SDK: берём инструменты командной строки
    if [ -z "${CI:-}" ] && [ -d /Library/Developer/CommandLineTools ]; then
      unset SDKROOT; export DEVELOPER_DIR=/Library/Developer/CommandLineTools
    fi ;;
esac
go build -trimpath -ldflags "$flags" -o "bin/vpn2port$ext" ./cmd/vpn2port
go build -trimpath -ldflags "$appflags" -o "bin/vpn2port-app$ext" ./cmd/vpn2port-app
echo "собрано: версия $version"
