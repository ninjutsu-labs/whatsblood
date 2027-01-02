#!/usr/bin/env bash
# What .github/workflows/build.yml does on Linux. Usage: linux.sh setup|check|build|try
# RUNTIME: setup 1 minute, check 2, build and try a few seconds. The files to upload land in $RUNNER_TEMP/out.
set -euo pipefail
cd "$(dirname "$0")/../.."
toolchain="$HOME/.blood/toolchains/v0.0.30"
out="$RUNNER_TEMP/out"

setup() {
  echo "libraries, a virtual screen, a software graphics driver and fonts"
  sudo apt-get update -q
  # Blood's window library needs Clang 19 or newer.
  sudo apt-get install -yq --no-install-recommends clang-20 lld-20 patchelf xvfb mesa-vulkan-drivers \
    fonts-dejavu-core fonts-noto-color-emoji libwayland-dev libxcb1-dev libxcb-randr0-dev libxcb-render0-dev \
    libxkbcommon-dev libfreetype-dev libharfbuzz-dev libfontconfig-dev libdbus-1-dev libpng-dev zlib1g-dev \
    dbus-daemon dbus python3-dbus python3-gi
  echo "Blood"
  local sums file
  sums="$PWD/tools/ci/blood-0.0.30.sha256"
  file="blood-0.0.30-linux-x86_64.tar.gz"
  curl -fsSL --retry 3 -o "$RUNNER_TEMP/$file" "https://github.com/anomalyco/blood/releases/download/v0.0.30/$file"
  (cd "$RUNNER_TEMP" && grep "  $file\$" "$sums" | sha256sum -c -)
  mkdir -p "$toolchain" "$HOME/.blood/bin"
  tar -xzf "$RUNNER_TEMP/$file" -C "$toolchain"
  ln -s "$toolchain/blood" "$HOME/.blood/bin/blood"
  "$HOME/.blood/bin/blood" --version
  echo "the graphics library, with its checksum in the script"
  make setup
}

build() {
  make build
  make try-desktop
  local version top
  version="$(build/whatsblood --version | cut -d " " -f 2)"
  top="$RUNNER_TEMP/whatsblood-$version"
  # The licences are in the program. They have to be those of the Blood it was built with.
  cmp "$toolchain/LICENSE" assets/licenses/blood.txt
  cmp "$toolchain/THIRD-PARTY-NOTICES.md" assets/licenses/blood-parts.md
  cmp "$toolchain/UNICODE-LICENSE.txt" assets/licenses/unicode.txt
  mkdir -p "$top" "$out/pictures"
  cp build/whatsblood "$HOME/.local/wb-ui/lib/libwgpu_native.so" "$top/"
  # shellcheck disable=SC2016
  patchelf --set-rpath '$ORIGIN' "$top/whatsblood"
  # An archive, because files of a run lose the right to be started.
  tar -C "$RUNNER_TEMP" -czf "$out/whatsblood-linux-x64.tar.gz" "whatsblood-$version"
}

# Starts what was packed, without the files of the build, and draws a picture.
try() {
  mkdir "$RUNNER_TEMP/try"
  tar -C "$RUNNER_TEMP/try" -xzf "$out/whatsblood-linux-x64.tar.gz"
  mv "$HOME/.local/wb-ui" "$HOME/.local/wb-ui-away"
  cd "$RUNNER_TEMP"/try/whatsblood-*
  test "$(find . -type f | sort | tr '\n' ' ')" = "./libwgpu_native.so ./whatsblood "
  ./whatsblood --version
  ./whatsblood --licenses | grep -q "GNU AFFERO GENERAL PUBLIC LICENSE"
  timeout 60 xvfb-run -a ./whatsblood --demo --quiet --shot "$out/pictures/whatsblood-linux.png"
  test "$(stat -c %s "$out/pictures/whatsblood-linux.png")" -gt 100000
}

case "${1:-}" in
  setup) setup ;;
  # One part after the other: this computer has few cores, and the tests of the fake server wait only some
  # seconds for an answer.
  check) make check JOBS=1 ;;
  build) build ;;
  try) try ;;
  *) echo "NOT OK: no part '${1:-}', fix: linux.sh setup|check|build|try" >&2; exit 2 ;;
esac
echo "OK: linux $1, next: the next part"
