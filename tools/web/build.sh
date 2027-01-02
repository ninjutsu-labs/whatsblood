#!/usr/bin/env bash
# The web page with its two programs, the small one of the page and the demo, into build/site. About 20 s, a minute the first time. Needs wasm-ld (package lld, 20 and 21
# are tried), or its path in BLOOD_WASM_LD.
set -euo pipefail
cd "$(dirname "$0")/../.."
site=build/site
export BLOOD_WASM_LD="${BLOOD_WASM_LD:-$(command -v wasm-ld || command -v wasm-ld-21 || command -v wasm-ld-20 || true)}"
[ -n "$BLOOD_WASM_LD" ] || { echo "NOT OK: no wasm-ld, fix: install lld, or say in BLOOD_WASM_LD where it is"; exit 1; }
mkdir -p "$site/demo" "$site/screenshots"
blood build wb_web -o "$site/demo/demo.wasm" --emit cdylib --target wasm32-unknown-unknown --opt z
# What moves in the page itself.
blood build wb_page -o "$site/page.wasm" --emit cdylib --target wasm32-unknown-unknown --opt z
cp pkg/wb_web/window.js "$site/demo/window.js"
# Without the time in it, so that the same program gives the same file.
gzip -9 -n -c "$site/demo/demo.wasm" > "$site/demo/demo.wasm.gz"
cp docs/index.html docs/.nojekyll "$site/"
cp docs/screenshots/*.png "$site/screenshots/"
echo "OK: the demo has $(stat -c %s "$site/demo/demo.wasm") bytes, packed $(stat -c %s "$site/demo/demo.wasm.gz"), next: node tools/web/try.mjs"
