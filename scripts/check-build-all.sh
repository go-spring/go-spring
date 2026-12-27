#!/usr/bin/env bash
#
# Build every module the workspace lists. The read-only gate's answer to the
# failure mode that let thirteen examples, an observability showcase and a
# contract suite rot unnoticed until 2026-12-17: nothing compiled them. Each
# `use` path in go.work is built with `go build ./...` into a scratch directory
# (never the tree: a main package built in place drops a binary next to its
# source), and every failing module is reported with its compiler output.
#
# Usage: bash scripts/check-build-all.sh          # every module
#        bash scripts/check-build-all.sh <glob>   # only matching modules, e.g. 'starter/starter-kitex/*'
#
# CHECK_BUILD_ALL_JOBS sets how many modules build at once (2 by default). One
# `go build` already spreads its own packages over every core, so two modules
# at a time is about as much as a laptop takes.
#
# A gate only asks whether the code compiles, so binaries are built with
# -buildvcs=false: stamping a main package runs `git status`, which takes the
# index lock and does not survive concurrent builds.
#
# Costs a few minutes cold; the Go build cache makes warm runs much cheaper.
#
# One run at a time per repository: a second run started while one is going
# waits for it, then builds on a warm cache.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

# Two sessions starting the gate together would compile the same modules twice
# and only load the machine twice, so a later run waits for the earlier one.
# The lock file holds the pid of the run that owns it. noclobber makes creating
# it atomic: the create fails if the file is already there.
lock="${TMPDIR:-/tmp}/check-build-all$(pwd -P | tr '/' '_').lock"
waited=0
until ( set -o noclobber; echo "$$" > "$lock" ) 2>/dev/null; do
  holder="$(cat "$lock" 2>/dev/null)"
  # The pid is gone, or another program has it now: the lock was left behind,
  # and waiting for it would never end.
  if ! ps -p "${holder:-0}" -o command= 2>/dev/null | grep -q check-build-all; then
    printf 'ERROR: %s was left behind by pid %s, which is no longer running this script. Remove the file and run again.\n' \
      "$lock" "${holder:-?}" >&2
    exit 2
  fi
  if [ "$waited" -eq 0 ]; then
    printf '   waiting for the run started by pid %s to finish\n' "$holder"
    waited=1
  fi
  sleep 5
done

bin="$(mktemp -d)"
trap 'rm -f "$lock"; rm -rf "$bin"' EXIT

# bash 3.2 (the macOS default) has no mapfile, and under `set -u` an empty array
# must not be expanded as "${arr[@]}" — hence the `+` guards.
all=()
while IFS= read -r m; do all+=("$m"); done < <(
  python3 - <<'PY'
import os
inuse = False
for line in open('go.work'):
    s = line.strip()
    if s == 'use (':
        inuse = True
        continue
    if inuse and s == ')':
        inuse = False
        continue
    if inuse and s.startswith('./') and os.path.isdir(s[2:]):
        print(s[2:])
PY
)

# Modules that cannot build as checked in, by design: layout/ is a project
# template whose GS_PROJECT_* placeholders are substituted by `gs init`.
SKIP=" layout "
# An optional argument narrows the run to matching modules (a glob).
GLOB="${1:-}"
mods=()
for m in ${all[@]+"${all[@]}"}; do
  case "$SKIP" in *" $m "*) printf '   - %s (skipped)\n' "$m"; continue;; esac
  if [ -n "$GLOB" ]; then
    case "$m" in $GLOB) ;; *) continue;; esac
  fi
  mods+=("$m")
done

# Concurrency is a pool of slots, one directory per module that may build at
# once. take_slot removes a free slot (rmdir is atomic, so two takers never get
# the same one) and prints its path; the build puts it back with mkdir.
JOBS="${CHECK_BUILD_ALL_JOBS:-2}"
slots="$bin/slots"
results="$bin/results"
mkdir -p "$slots" "$results"
j=0
while [ "$j" -lt "$JOBS" ]; do mkdir "$slots/$j"; j=$((j+1)); done

take_slot() {
  while :; do
    for s in "$slots"/*; do
      if rmdir "$s" 2>/dev/null; then printf '%s\n' "$s"; return; fi
    done
    sleep 0.2
  done
}

# build_one builds module $1 and leaves its verdict next to $2: $2.log holds
# the compiler output, $2.failed exists only when the build failed, and $2.done
# marks the verdict as final. Its binaries go to a directory of its own: two
# examples both have a main package named `basic`, and one output directory
# would have them overwrite each other mid-link.
build_one() {
  local m="$1" res="$2"
  local args=(./...)
  if [ "$(cd "$m" && go list -f '{{if eq .Name "main"}}x{{end}}' ./... 2>/dev/null | grep -c x)" -gt 0 ]; then
    # -o <dir> keeps a main package's binary out of the tree, but it is an
    # error for a module with no main package at all; those build plain.
    args=(-o "$res.out/" ./...)
  fi
  if ! (cd "$m" && go build -buildvcs=false "${args[@]}") >"$res.log" 2>&1; then
    touch "$res.failed"
  fi
  touch "$res.done"
}

start=$(date +%s)
nmod=0
for m in ${mods[@]+"${mods[@]}"}; do nmod=$((nmod+1)); done
printf 'building %d workspace modules, %d at a time\n' "$nmod" "$JOBS"

i=0
for m in ${mods[@]+"${mods[@]}"}; do
  slot="$(take_slot)"
  ( build_one "$m" "$results/$i"; mkdir "$slot" ) &
  i=$((i+1))
done

# Report in module order, each line as soon as that module's verdict is in.
failed=()
nfail=0
i=0
for m in ${mods[@]+"${mods[@]}"}; do
  while [ ! -e "$results/$i.done" ]; do sleep 1; done
  if [ -e "$results/$i.failed" ]; then
    printf '   ✗ %s\n' "$m"
    sed 's/^/     | /' "$results/$i.log" | tail -20
    failed+=("$m")
    nfail=$((nfail+1))
  else
    printf '   ✓ %s\n' "$m"
  fi
  i=$((i+1))
done
wait

printf '%d modules in %ss' "$nmod" "$(( $(date +%s) - start ))"
if [ "$nfail" -eq 0 ]; then
  printf ', all built\n'
else
  printf ' — %d failed: %s\n' "$nfail" "${failed[*]}"
  exit 1
fi
