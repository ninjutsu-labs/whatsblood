#!/usr/bin/env bash
# Puts what Blood's window library needs on Linux into ONE folder of your own, without root:
#   include/  wgpu-native v29 headers, and the desktop development headers if the system has none
#   lib/      libwgpu_native.so, and the lib*.so link names those packages would add
#   bin/      wgpu-clang, the compiler wrapper that BLOOD_CC points at
# Runtime: about 20 seconds (a 16 MB download). Running it again is safe and quick.
# Usage: tools/linux-ui-setup.sh [PREFIX]      (default: $WB_UI_PREFIX or ~/.local/wb-ui)
set -euo pipefail

prefix="${1:-${WB_UI_PREFIX:-$HOME/.local/wb-ui}}"
wgpu_version="v29.0.1.1"
wgpu_sha256="95a4d90c071005a98d03eab348beaa6b07e16eb00d1dcdb9f8348f75eb97ec5a"
wgpu_url="https://github.com/gfx-rs/wgpu-native/releases/download/$wgpu_version/wgpu-linux-x86_64-release.zip"
# Debian and Ubuntu names. With these installed system-wide the copy below is skipped.
dev_packages=(libwayland-dev libxcb1-dev libxcb-randr0-dev libxcb-render0-dev libxkbcommon-dev libfreetype-dev
  libharfbuzz-dev libfontconfig-dev libdbus-1-dev libpng-dev zlib1g-dev)

fail() { echo "NOT OK: $1, fix: $2" >&2; exit 1; }
trap 'echo "NOT OK: line $LINENO failed, fix: read the message above and run this again" >&2' ERR
[ "$(uname -sm)" = "Linux x86_64" ] || fail "only Linux x86_64 is covered" "follow pkg/ui/README.md of Blood"
for tool in curl sha256sum python3; do
  command -v "$tool" >/dev/null || fail "$tool is missing" "install $tool"
done

# Blood's window library uses #embed, which Clang knows since version 19. Ubuntu 24.04's "clang" is 18.
clang=""
for name in clang clang-22 clang-21 clang-20 clang-19; do
  if command -v "$name" >/dev/null && [ "$(echo __clang_major__ | "$name" -E -P -x c - | tail -n 1)" -ge 19 ]; then clang="$name"; break; fi
done
[ -n "$clang" ] || fail "Clang 19 or newer is missing" "install it, on Ubuntu 24.04: sudo apt install clang-20 lld-20"

mkdir -p "$prefix/include" "$prefix/lib" "$prefix/bin"
work="$(mktemp -d "$prefix/.setup.XXXXXX")"
echo "prefix: $prefix"

if [ -e "$prefix/lib/libwgpu_native.so" ] && [ "$(cat "$prefix/wgpu-version" 2>/dev/null)" = "$wgpu_version" ]; then
  echo "wgpu-native $wgpu_version: already there"
else
  echo "wgpu-native $wgpu_version: downloading"
  curl -fsSL "$wgpu_url" -o "$work/wgpu.zip"
  echo "$wgpu_sha256  $work/wgpu.zip" | sha256sum -c --quiet || fail "the download has a wrong checksum" "try again"
  python3 -I -m zipfile -e "$work/wgpu.zip" "$work/wgpu"
  cp -r "$work/wgpu/include/." "$prefix/include/"
  cp "$work/wgpu/lib/libwgpu_native.so" "$prefix/lib/"
  echo "$wgpu_version" > "$prefix/wgpu-version"
fi

if [ -e /usr/include/wayland-client.h ] && [ -e /usr/include/xcb/xcb.h ] && [ -e /usr/include/harfbuzz/hb.h ]; then
  echo "development headers: the system has them"
elif [ -e "$prefix/headers-done" ]; then
  echo "development headers: already there"
else
  command -v apt-get >/dev/null || fail "development headers are missing" "install: ${dev_packages[*]}"
  echo "development headers: fetching packages and unpacking them here (nothing is installed)"
  mkdir "$work/debs" "$work/root"
  (cd "$work/debs" && apt-get download "${dev_packages[@]}" >/dev/null)
  for deb in "$work"/debs/*.deb; do dpkg-deb -x "$deb" "$work/root"; done
  cp -r "$work/root/usr/include/." "$prefix/include/"
  [ ! -d "$work/root/usr/include/x86_64-linux-gnu" ] || cp -r "$work/root/usr/include/x86_64-linux-gnu/." "$prefix/include/"
  cp -r "$work/root/usr/lib/x86_64-linux-gnu/dbus-1.0/include/dbus/." "$prefix/include/dbus-1.0/dbus/"
  # The link names (libxcb.so) point at the runtime libraries the system already has.
  for name in wayland-client xcb xcb-randr xkbcommon freetype harfbuzz fontconfig dbus-1; do
    runtime="$(ldconfig -p | awk -v n="lib$name.so." 'index($1, n) == 1 && /x86-64/ && !seen { print $NF; seen = 1 }')"
    [ -n "$runtime" ] || fail "the system has no lib$name" "install the runtime package of lib$name"
    ln -sfn "$runtime" "$prefix/lib/lib$name.so"
  done
  touch "$prefix/headers-done"
fi

printf '#!/bin/sh\nclang=%s\n' "$clang" > "$prefix/bin/wgpu-clang"
cat >> "$prefix/bin/wgpu-clang" <<'WRAPPER'
prefix="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
exec "$clang" -DUI_LINUX_HAS_WGPU=1 -I"$prefix/include" -I"$prefix/include/freetype2" \
  -I"$prefix/include/harfbuzz" -I"$prefix/include/dbus-1.0" \
  -L"$prefix/lib" -Wl,-rpath,"$prefix/lib" "$@"
WRAPPER
chmod +x "$prefix/bin/wgpu-clang"
python3 -I -c 'import shutil, sys; shutil.rmtree(sys.argv[1])' "$work"
echo "OK: the window library can be built, next: BLOOD_CC=$prefix/bin/wgpu-clang (the Makefile sets it)"
