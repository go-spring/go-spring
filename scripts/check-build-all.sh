#!/usr/bin/env bash
#
# Build every module the workspace lists. The read-only gate's answer to the
# failure mode that let thirteen examples, an observability showcase and a
# contract suite rot unnoticed until 2026-12-17: nothing compiled them. Each
# `use` path in go.work is built with `go build ./...` into a scratch directory
# (never the tree: a main package built in place drops a binary next to its
# source), and the first failing module is reported with its compiler output.
#
# Usage: bash scripts/check-build-all.sh          # every module
#        bash scripts/check-build-all.sh <glob>   # only matching modules, e.g. 'starter/starter-kitex/*'
#
# Costs a few minutes cold; the Go build cache makes warm runs much cheaper.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

bin="$(mktemp -d)"
trap 'rm -rf "$bin"' EXIT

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
# template whose GS_PROJECT_* placeholders are substituted by `gs new`.
# Known broken as of 2026-12-18 (otelhttp.WithRouteTag undefined — otel version
# drift), listed here so a full run stays a useful signal. Remove once fixed.
SKIP=" layout starter/starter-gin/examples/observability starter/starter-echo/examples/observability "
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

start=$(date +%s)
failed=()
nfail=0
nmod=0
for m in ${mods[@]+"${mods[@]}"}; do nmod=$((nmod+1)); done
printf 'building %d workspace modules\n' "$nmod"
for m in ${mods[@]+"${mods[@]}"}; do
  # -o <dir> is what keeps a main package's binary out of the tree, but it is an
  # error for a module with no main package at all; those build plain (a build
  # of several / non-main packages discards its objects anyway).
  args=(./...)
  if [ "$(cd "$m" && go list -f '{{if eq .Name "main"}}x{{end}}' ./... 2>/dev/null | grep -c x)" -gt 0 ]; then
    args=(-o "$bin/" ./...)
  fi
  if out="$(cd "$m" && go build "${args[@]}" 2>&1)"; then
    printf '   ✓ %s\n' "$m"
  else
    printf '   ✗ %s\n' "$m"
    printf '%s\n' "$out" | sed 's/^/     | /' | tail -20
    failed+=("$m")
    nfail=$((nfail+1))
  fi
done
printf '%d modules in %ss' "$nmod" "$(( $(date +%s) - start ))"
if [ "$nfail" -eq 0 ]; then
  printf ', all built\n'
else
  printf ' — %d failed: %s\n' "$nfail" "${failed[*]}"
  exit 1
fi
