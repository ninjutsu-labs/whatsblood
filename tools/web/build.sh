#!/usr/bin/env bash
# The web page with the demo in it, into build/site. About 20 s, a minute the first time. Needs wasm-ld (package lld), or its path in
# BLOOD_WASM_LD.
set -euo pipefail
cd "$(dirname "$0")/../.."
site=build/site
mkdir -p "$site/demo" "$site/screenshots"
blood build wb_web -o "$site/demo/demo.wasm" --emit cdylib --target wasm32-unknown-unknown --opt z
cp pkg/wb_web/window.js "$site/demo/window.js"
# Without the time in it, so that the same program gives the same file.
gzip -9 -n -c "$site/demo/demo.wasm" > "$site/demo/demo.wasm.gz"
cp docs/index.html docs/.nojekyll "$site/"
cp docs/screenshots/*.png "$site/screenshots/"
echo "OK: the demo has $(stat -c %s "$site/demo/demo.wasm") bytes, packed $(stat -c %s "$site/demo/demo.wasm.gz"), next: node tools/web/try.mjs"
