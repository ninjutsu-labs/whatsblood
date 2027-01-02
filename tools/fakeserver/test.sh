#!/usr/bin/env bash
# All Go tests of the fake server with -race, in six groups side by side. With JOBS=1 it is one group.
# It counts that every test ran. Runtime: 35 to 50 seconds, and about 100 seconds with one group.
# Usage: tools/fakeserver/test.sh
set -euo pipefail
cd "$(dirname "$0")"

fail() { echo "NOT OK: $1, fix: $2" >&2; exit 1; }
groups=6
[ "${JOBS:-}" != 1 ] || groups=1
dir="$(mktemp -d "${TMPDIR:-/tmp}/wb-go-tests-XXXXXX")"
trap 'rm -rf "$dir"' EXIT
# What the tests leave behind goes too.
mkdir "$dir/tmp"
export TMPDIR="$dir/tmp"

[ "$(go list ./... | wc -l)" -eq 1 ] || fail "there is more than one Go package now" "teach tools/fakeserver/test.sh about it"
echo "building the tests"
go test -race -c -o "$dir/tests" .
"$dir/tests" -test.list '.*' > "$dir/all"
want="$(wc -l < "$dir/all")"
[ "$want" -gt 0 ] || fail "there are no tests" "look at tools/fakeserver"

echo "running $((want)) tests, groups: $groups"
for ((i = 0; i < groups; i++)); do
  names="$(awk -v n="$groups" -v i="$i" 'NR % n == i' "$dir/all" | paste -sd '|' -)"
  (
    code=0
    "$dir/tests" -test.v -test.timeout 10m -test.run "^($names)\$" > "$dir/$i.log" 2>&1 || code=$?
    echo "$code" > "$dir/$i.code"
    echo "group $((i + 1)) of $groups is through"
  ) &
done
wait

# All that the failed tests have said. A group that broke off shows its end.
# shellcheck disable=SC2016
failed='/^=== / { name = $3; sub("/.*", "", name); next }
  /^--- / { name = $3 }
  { said[name] = said[name] $0 "\n" }
  /^--- FAIL/ { printf "%s", said[name]; n++ }
  /^panic: / { broken = 1 }
  broken || (!n && /^FAIL/) { print }'
bad=0
for ((i = 0; i < groups; i++)); do
  [ "$(cat "$dir/$i.code")" != 0 ] || continue
  bad=1
  echo "== group $((i + 1))"
  awk "$failed" "$dir/$i.log" | sed -n 1,400p
done
cat "$dir"/*.log > "$dir/log"
ran="$(grep -cE '^--- (PASS|SKIP|FAIL)' "$dir/log" || true)"
echo "ran $ran of $((want)), skipped $(grep -c '^--- SKIP' "$dir/log" || true), the slowest:"
# What is measured is shown in a green run too, so that one sees it creep.
grep -oE 'measured: .*' "$dir/log" || true
sed -nE 's/^--- [A-Z]+: (Test[^ ]+) \(([0-9.]+)s\)$/\2 s  \1/p' "$dir/log" | sort -rn | sed -n 1,5p
[ "$bad" = 0 ] || fail "Go tests failed" "read the groups above"
[ "$ran" -eq "$want" ] || fail "a test did not run" "compare go test -list with the output"
echo "OK: $ran Go tests, next: nothing"
