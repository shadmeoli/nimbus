#!/usr/bin/env bash
# Build a .deb from an already-built binary.
# Usage: packaging/build-deb.sh BINARY VERSION [OUTDIR]
set -euo pipefail

bin=$1
ver=${2#v}
out=${3:-dist}
here=$(cd "$(dirname "$0")" && pwd)
pkg=nimbus

# Debian versions must start with a digit; turn git-describe output like
# 0.1.0-3-gabc123 into 0.1.0+3+gabc123.
[[ $ver =~ ^[0-9] ]] || ver="0.0.0+$ver"
ver=${ver//-/+}
arch=$(dpkg --print-architecture 2>/dev/null || echo amd64)

root=$(mktemp -d)
chmod 755 "$root"
trap 'rm -rf "$root"' EXIT

install -Dm755 "$bin" "$root/usr/bin/$pkg"
install -Dm644 "$here/$pkg.desktop" "$root/usr/share/applications/$pkg.desktop"
install -Dm644 "$here/$pkg.svg" "$root/usr/share/icons/hicolor/scalable/apps/$pkg.svg"
install -Dm644 "$here/../README.md" "$root/usr/share/doc/$pkg/README.md"

mkdir -p "$root/DEBIAN"
size=$(du -sk "$root" | cut -f1)
cat > "$root/DEBIAN/control" <<CONTROL
Package: $pkg
Version: $ver
Architecture: $arch
Maintainer: shadmeoli <shadcodes@gmail.com>
Installed-Size: $size
Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0
Recommends: fuse3, libfuse2t64 | libfuse2
Conflicts: appimage-installer
Replaces: appimage-installer
Provides: appimage-installer
Section: utils
Priority: optional
Homepage: https://github.com/shadmeoli/nimbus
Description: Nimbus, a Mac-style drag-to-install window for Linux apps
 Open an AppImage or an app archive (.tar.gz, .tar.xz, .tar.bz2, .tar.zst,
 .zip), drag its icon into Applications, and it is put in ~/Applications
 and added to the app menu with its icon. Run
 "nimbus --register" to make it the default app for
 .AppImage files.
CONTROL

for script in postinst postrm; do
  cat > "$root/DEBIAN/$script" <<'SCRIPT'
#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t /usr/share/icons/hicolor || true
fi
SCRIPT
  chmod 755 "$root/DEBIAN/$script"
done

mkdir -p "$out"
deb="$out/${pkg}_${ver}_${arch}.deb"
dpkg-deb --root-owner-group -Zxz --build "$root" "$deb" >/dev/null
echo "$deb"
