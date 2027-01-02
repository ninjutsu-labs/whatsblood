#!/usr/bin/env bash
# The demo for the web page, into build/web. About 20 s, a minute the first time. Needs wasm-ld (package lld), or its path in BLOOD_WASM_LD.
set -euo pipefail
cd "$(dirname "$0")/../.."
out=build/web
mkdir -p "$out"
blood build wb_web -o "$out/demo.wasm" --emit cdylib --target wasm32-unknown-unknown --opt z
cp pkg/wb_web/window.js "$out/window.js"
# Without the time in it, so that the same program gives the same file.
gzip -9 -n -c "$out/demo.wasm" > "$out/demo.wasm.gz"
echo "OK: $out/demo.wasm has $(stat -c %s "$out/demo.wasm") bytes, packed $(stat -c %s "$out/demo.wasm.gz"), next: node tools/web/try.mjs"
