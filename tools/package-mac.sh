#!/usr/bin/env bash
# Собирает bin/vpn2port.app (во внутреннем репозитории bin/vpn2port-dev.app) из уже собранных программ (tools/build.sh). Консольная версия и тексты
# лицензий лежат внутри: Contents/MacOS/vpn2port и Contents/Resources.
set -euo pipefail
cd "$(dirname "$0")/.."
name="$(tools/name.sh)"
[ -x bin/vpn2port-app ] && [ -x bin/vpn2port ] || { echo "сначала выполните tools/build.sh" >&2; exit 1; }
[ ! -e bin/$name.app ] || { pgrep -f "bin/$name.app/" >/dev/null && { echo "$name.app запущен: выйдите из него" >&2; exit 1; }; rm -rf bin/$name.app; }

tmp="$(mktemp -d "${TMPDIR:-/tmp}/vpn2port-icon.XXXXXX")"
trap 'rm -rf "${tmp:?}"' EXIT
# значок: то же кольцо с точкой, что в трее
python3 - "$tmp/icon.png" <<'PY'
import math, struct, sys, zlib
n = 1024
rows = bytearray()
for y in range(n):
    rows.append(0)
    for x in range(n):
        d = math.hypot(x + .5 - n / 2, y + .5 - n / 2) * 64 / n
        a = max(min(29 - d, d - 19, 1 / 16) * 16, min(11 - d, 1 / 16) * 16, 0)
        rows += bytes((46, 160, 67, round(min(a, 1) * 255)))
def chunk(t, b): return struct.pack('>I', len(b)) + t + b + struct.pack('>I', zlib.crc32(t + b))
open(sys.argv[1], 'wb').write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', n, n, 8, 6, 0, 0, 0))
    + chunk(b'IDAT', zlib.compress(bytes(rows), 6)) + chunk(b'IEND', b''))
PY
mkdir "$tmp/icon.iconset"
for s in 16 32 128 256 512; do
  sips -z $s $s "$tmp/icon.png" --out "$tmp/icon.iconset/icon_${s}x${s}.png" >/dev/null
  sips -z $((s * 2)) $((s * 2)) "$tmp/icon.png" --out "$tmp/icon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done

mkdir -p bin/$name.app/Contents/MacOS bin/$name.app/Contents/Resources
iconutil -c icns "$tmp/icon.iconset" -o bin/$name.app/Contents/Resources/icon.icns
cp bin/vpn2port-app bin/vpn2port bin/$name.app/Contents/MacOS/
cp LICENSE NOTICE bin/$name.app/Contents/Resources/
cp third_party/veepin-LICENSE bin/$name.app/Contents/Resources/
cat > bin/$name.app/Contents/Info.plist <<'PL'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleName</key><string>NAME_HERE</string>
  <key>CFBundleIdentifier</key><string>ID_HERE</string>
  <key>CFBundleExecutable</key><string>vpn2port-app</string>
  <key>CFBundleIconFile</key><string>icon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>VERSION_HERE</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>LSUIElement</key><true/>
</dict></plist>
PL
id=app.vpn2port; [ "$name" = vpn2port ] || id=app.vpn2port.dev
sed -i '' -e "s/VERSION_HERE/$(tools/version.sh)/" -e "s/NAME_HERE/$name/" -e "s/ID_HERE/$id/" bin/$name.app/Contents/Info.plist
codesign --force --sign - bin/$name.app/Contents/MacOS/vpn2port
codesign --force --sign - bin/$name.app
echo "готово: bin/$name.app"
