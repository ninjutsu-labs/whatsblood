#!/usr/bin/env bash
# Measures the real window on a virtual screen: waiting times, memory and idle work.
# usage: tools/measure.sh PROGRAM STORE.db [more options for the program]
# --grow: only the waiting times, while messages are saved (10 s). --cold: only the waiting times, three times, each with
# nothing of STORE in the system's memory (30 s).
# RUNTIME: about 42 s. Needs Xvfb. Make a STORE with: build/bench fill STORE.db real
set -euo pipefail
prog=$1; store=$2; shift 2
screen=":$((80 + RANDOM % 100))"
Xvfb "$screen" -screen 0 1400x900x24 >/dev/null 2>&1 & x=$!
p=""
trap 'kill $p $x 2>/dev/null || true' EXIT
sleep 1
export DISPLAY=$screen

if [[ " $* " == *" --grow "* ]]; then
  echo "== waiting times while new messages are saved without a pause"
  timeout 30 "$prog" --store "$store" --pace "$(date +%s%N)" "$@"
  echo "OK: measured, next: the same without --grow for the memory"
  exit 0
fi

if [[ " $* " == *" --cold "* ]]; then
  for run in 1 2 3; do
    echo "== waiting times, cold, run $run of 3"
    python3 -I -c 'import os, sys
f = os.open(sys.argv[1], os.O_RDONLY)
os.fdatasync(f)
os.posix_fadvise(f, 0, 0, os.POSIX_FADV_DONTNEED)' "$store"
    timeout 30 "$prog" --store "$store" --pace "$(date +%s%N)"
  done
  echo "OK: measured, next: the same without --cold for the memory"
  exit 0
fi

# This one only waits, so it does not disturb the timings. They are over long before its memory is read.
"$prog" --store "$store" "$@" & p=$!
since=$SECONDS
sleep 4
echo "== waiting times"
timeout 20 "$prog" --store "$store" --pace "$(date +%s%N)" "$@"

echo "== memory and idle work after 30 s, 1280x800, a chat open"
sleep $((30 - SECONDS + since))
kill -0 "$p" || { echo "NOT OK: the program ended by itself, fix: start it by hand and read its message"; exit 1; }
a=$(awk '{print $14+$15}' "/proc/$p/stat"); sleep 10; b=$(awk '{print $14+$15}' "/proc/$p/stat")
echo "processor time in 10 s: $(((b - a) * 10)) ms"
awk '/^(Rss|Pss|Pss_Anon|Pss_File|Pss_Shmem):/ {printf "%s %.0f MB\n", $1, $2 / 1024}' "/proc/$p/smaps_rollup"
awk '/^[0-9a-f]+-[0-9a-f]+ / {name = $6} /^Pss:/ {if (name ~ /libLLVM|vulkan_lvp|gallium/) s += $2} END {printf "of this the software graphics driver, which a computer with a graphics card does not load: %.0f MB\n", s / 1024}' "/proc/$p/smaps"
echo "OK: measured, next: put the numbers into docs/measurements.md"
