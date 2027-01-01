#!/usr/bin/env bash
# The whole spike with one command: builds the fake server and the Blood programs, then runs every
# case against it: a good server, three bad ones, a lost connection, and the window on a virtual
# screen with a phone that scans the code from the picture.
# Needs: blood 0.0.30, go 1.25+, clang, python3, Xvfb, ffmpeg and a Vulkan driver (Mesa's software one will do).
# Runtime: about 30 seconds the first time, 10 after that.
# Usage: spike/run.sh [OUTDIR]     pictures and logs go to OUTDIR (default: build/spike)
set -euo pipefail
cd "$(dirname "$0")/.."
out="$(mkdir -p "${1:-build/spike}" && cd "${1:-build/spike}" && pwd)"
prefix="${WB_UI_PREFIX:-$HOME/.local/wb-spike-ui}"
fail() { echo "NOT OK: $1, fix: $2" >&2; exit 1; }
for tool in blood go clang python3 Xvfb ffmpeg; do command -v "$tool" >/dev/null || fail "$tool is missing" "install $tool"; done
[ -x "$prefix/bin/wgpu-clang" ] || fail "the window library is missing in $prefix" "run tools/linux-ui-setup.sh $prefix (it comes with the window work)"
export BLOOD_CC="$prefix/bin/wgpu-clang"

echo "building"
(cd tools/fakeserver && go build -o "$out/fakeserver" .) &
go_build=$!
blood build login.main --release -o "$out/login"
blood build window.main --release -o "$out/window"
wait "$go_build"
echo "running"
python3 -I spike/check.py "$out"
