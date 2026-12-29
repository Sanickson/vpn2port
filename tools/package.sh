#!/usr/bin/env bash
# Упаковывает собранное (tools/build.sh) для текущей ОС в bin/out:
# macOS .dmg, Windows .zip, Linux .deb. Сборки не подписаны.
set -euo pipefail
cd "$(dirname "$0")/.."
version="$(tools/version.sh)"
os="$(go env GOOS)"; arch="$(go env GOARCH)"
name="$(tools/name.sh)"
rm -rf bin/out bin/stage
mkdir -p bin/out bin/stage
case "$os" in
  darwin)
    tools/package-mac.sh
    cp -R "bin/$name.app" bin/stage/
    ln -s /Applications bin/stage/Applications
    hdiutil create -quiet -volname "$name" -srcfolder bin/stage -format UDZO "bin/out/$name-$version-macos-$arch.dmg"
    rm bin/stage/Applications ;;
  windows)
    cp -R bin/vpn2port.exe bin/vpn2port-app.exe LICENSE NOTICE licenses bin/stage/
    powershell -NoProfile -Command "Compress-Archive -Path bin/stage/* -DestinationPath bin/out/$name-$version-windows-$arch.zip" ;;
  linux)
    d=bin/stage/deb
    install -Dm755 bin/vpn2port-app "$d/usr/bin/vpn2port-app"
    install -Dm755 bin/vpn2port "$d/usr/bin/vpn2port"
    install -Dm644 NOTICE "$d/usr/share/doc/vpn2port/NOTICE"
    install -Dm644 LICENSE "$d/usr/share/doc/vpn2port/copyright"
    cp -R licenses "$d/usr/share/doc/vpn2port/licenses"
    install -Dm644 /dev/stdin "$d/usr/share/applications/vpn2port.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=vpn2port
Exec=vpn2port-app
Categories=Network;
Terminal=false
DESKTOP
    install -Dm644 /dev/stdin "$d/DEBIAN/control" <<CONTROL
Package: vpn2port
Version: $version
Architecture: $arch
Maintainer: vpn2port contributors <noreply@github.com>
Depends: libc6, libgl1, libx11-6
Recommends: gnome-keyring | kwalletmanager
Section: net
Priority: optional
Description: L2TP/IPsec VPN as local SOCKS5 and forwarded ports
CONTROL
    dpkg-deb --root-owner-group --build "$d" "bin/out/$name-$version-linux-$arch.deb" >/dev/null ;;
esac
rm -rf bin/stage
ls bin/out
