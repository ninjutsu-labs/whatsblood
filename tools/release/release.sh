#!/usr/bin/env bash
# Makes a release on GitHub out of the files that one run has built. Called by .github/workflows/build.yml.
# Usage: release.sh TAG FILES    RUNTIME: under a minute
set -euo pipefail
fail() { echo "NOT OK: $1, fix: $2" >&2; exit 1; }

tag="$1"
files="$(cd "$2" && pwd)"
name="whatsblood-${tag#v}"
text="docs/releases/$tag.md"

git merge-base --is-ancestor HEAD origin/main || fail "$tag is not on main" "put the tag on a commit of main"
[ -s "$text" ] || fail "$text is missing" "write it on main: first line '# title', then the text; then make the tag again"
head -n 1 "$text" | grep -q '^# ' || fail "the first line of $text is no title" "start it with '# '"
[ -f "$files/whatsblood-windows/$name/whatsblood.exe" ] || fail "the Windows program does not say version ${tag#v}" "make the version in pkg/wb_app and the tag the same"
tar -tzf "$files/whatsblood-linux/whatsblood-linux-x64.tar.gz" "$name/whatsblood" >/dev/null || fail "the Linux program does not say version ${tag#v}" "make the version in pkg/wb_app and the tag the same"

out="$(mktemp -d)"
echo "packing"
(cd "$files/whatsblood-windows" && zip -qr "$out/whatsblood-windows-x64.zip" "$name")
cp "$files/whatsblood-linux/whatsblood-linux-x64.tar.gz" "$out/"
# What not every run has.
for extra in whatsblood-windows/whatsblood-windows-x64-setup.exe whatsblood-macos/whatsblood-macos-arm64.zip; do
  if [ -f "$files/$extra" ]; then cp "$files/$extra" "$out/"; else echo "without $(basename "$extra")"; fi
done
(cd "$out" && sha256sum whatsblood-* > SHA256SUMS && cat SHA256SUMS)
tail -n +2 "$text" > "$out/text.md"

echo "releasing $tag"
gh release create "$tag" --verify-tag --title "$(head -n 1 "$text" | cut -c 3-)" --notes-file "$out/text.md" \
  "$out"/whatsblood-* "$out/SHA256SUMS"
echo "OK: $tag is released, next: download it from the release page and start it"
