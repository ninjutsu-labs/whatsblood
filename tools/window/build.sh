#!/usr/bin/env bash
# Builds the window with the real client for the server of a test, see main.blood here. About half a minute.
#   tools/window/build.sh OUT
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(realpath -m "${1:?where to put the program}")
copy=$(mktemp -d "${TMPDIR:-/tmp}/wb-window-XXXXXX")
trap 'find "$copy" -delete' EXIT
cp -r workspace.blood package.lock pkg libs "$copy"
cp tools/window/main.blood "$copy/pkg/wb_app/main.blood"
echo "building the window for a test server"
(cd "$copy" && blood build wb_app.main --release -o "$out")
echo "OK: $out, next: $out --url ws://127.0.0.1:PORT/... --root HEX --store FILE"
