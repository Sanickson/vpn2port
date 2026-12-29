#!/usr/bin/env bash
# Имя сборки. Во внутреннем репозитории (есть tools/publish.sh, в публичный он не выгружается) это
# vpn2port-dev, чтобы свою сборку не путать с выпущенной.
cd "$(dirname "$0")/.."
if [ -f tools/publish.sh ]; then echo vpn2port-dev; else echo vpn2port; fi
