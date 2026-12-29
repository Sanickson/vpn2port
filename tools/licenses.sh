#!/usr/bin/env bash
# Собирает в licenses/ тексты лицензий всего, что входит в программы: модули, из которых реально
# берутся пакеты (объединение по трём системам), стандартная библиотека Go и veepin.
# Запускать после добавления или обновления библиотек; результат коммитится.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp="$(mktemp -d "${TMPDIR:-/tmp}/vpn2port-lic.XXXXXX")"
trap 'rm -rf "${tmp:?}"' EXIT

for os in darwin linux windows; do
  # cgo включён, чтобы в список попали и системные части библиотеки окон; собирать ничего не нужно
  CGO_ENABLED=1 GOOS=$os GOARCH=amd64 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/vpn2port ./cmd/vpn2port-app
done | sort -u > "$tmp/modules"

rm -rf licenses
mkdir -p licenses
# у Homebrew файл лежит уровнем выше GOROOT
golicense="$(go env GOROOT)/LICENSE"; [ -f "$golicense" ] || golicense="$(go env GOROOT)/../LICENSE"
cp "$golicense" licenses/go.txt
cp third_party/veepin-LICENSE licenses/veepin.txt
while read -r path version dir; do
  name="${path//\//_}"
  files="$(cd "$dir" && find . -type f \( -iname 'LICEN[SC]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' -o -iname 'OFL*' \) ! -name '*.go' | LC_ALL=C sort)"
  [ -n "$files" ] || { echo "нет текста лицензии: $path" >&2; exit 1; }
  {
    echo "$path $version"
    while read -r f; do
      printf '\n==== %s ====\n\n' "${f#./}"
      cat "$dir/${f#./}"
    done <<< "$files"
  } > "licenses/$name.txt"
done < "$tmp/modules"
echo "собрано: $(ls licenses | wc -l | tr -d ' ') файлов"
