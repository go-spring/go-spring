#!/usr/bin/env bash
#
# Run every example's own smoke script (check.sh or scripts/smoke-test.sh).
# Each script boots the example for real — containers included — and fails
# non-zero on a bad run; this file is only the shared entry point so a local
# run and CI execute the same list. The list is discovered, not maintained:
# an example with a smoke script is in, one without is not.
#
# Usage:
#   bash scripts/check-examples.sh                 # every example
#   bash scripts/check-examples.sh <dir>            # one example
#   bash scripts/check-examples.sh '<glob>'         # e.g. 'starter/starter-trpc/*'
#   bash scripts/check-examples.sh --list           # print example dirs, one per line
#
# Docker: scripts that need it call smoke_require_docker, which skips with
# exit 0 when docker is missing. A skip is not a pass, so this entry point
# sets SMOKE_REQUIRE_DOCKER=1 and the skip becomes a failure. Set
# SMOKE_REQUIRE_DOCKER=0 to allow skips on a machine without docker; the
# summary then still counts them separately from the passes.
#
# CI: .github/workflows/examples-smoke.yml feeds --list into a matrix and
# runs one example per job. An example that cannot run at all is fixed or
# removed; this entry point keeps no skip list.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

# bash 3.2 (the macOS default) has no mapfile, and under `set -u` an empty array
# must not be expanded as "${arr[@]}" — hence the `+` guards. Every smoke script
# under cloud/starter/contrib is discovered, including contrib/conformance/*;
# contrib/conformance/config/check.sh is the shared config conformance driver:
# it takes a backend argument and expects that backend running (each config
# starter's examples/basic/check.sh calls it), so it is excluded.
dirs=()
while IFS= read -r d; do
  case "$d" in
    */check.sh) dirs+=("${d%/check.sh}") ;;
    */scripts/smoke-test.sh) dirs+=("${d%/scripts/smoke-test.sh}") ;;
  esac
done < <(find cloud starter contrib -type f \( -name check.sh -o -name smoke-test.sh \) \
  ! -path 'contrib/conformance/config/*' | sort)

if [ "${1:-}" = "--list" ]; then
  for d in ${dirs[@]+"${dirs[@]}"}; do
    printf '%s\n' "$d"
  done
  exit 0
fi

sel="${1:-}"
todo=()
for d in ${dirs[@]+"${dirs[@]}"}; do
  if [ -n "$sel" ]; then
    case "$d" in "$sel" | $sel) ;; *) continue ;; esac
  fi
  todo+=("$d")
done
if [ -n "$sel" ] && [ "${#todo[@]}" -eq 0 ]; then
  echo "no example matches '$sel'" >&2
  exit 2
fi

export SMOKE_REQUIRE_DOCKER="${SMOKE_REQUIRE_DOCKER:-1}"

script_of() {
  if [ -f "$1/check.sh" ]; then printf '%s/check.sh' "$1"; else printf '%s/scripts/smoke-test.sh' "$1"; fi
}

start=$(date +%s)
npass=0; nskip=0
failed=()
printf 'smoking %d examples\n' "${#todo[@]}"
for d in ${todo[@]+"${todo[@]}"}; do
  out="$(mktemp)"
  rc=0
  bash "$(script_of "$d")" >"$out" 2>&1 || rc=$?
  if [ "$rc" -ne 0 ]; then
    printf '   ✗ %s\n' "$d"
    sed 's/^/     | /' "$out" | tail -40
    failed+=("$d")
  elif grep -q '^WARNING: .* — skipping' "$out"; then
    printf '   ~ %s (skipped)\n' "$d"
    nskip=$((nskip+1))
  else
    printf '   ✓ %s\n' "$d"
    npass=$((npass+1))
  fi
  rm -f "$out"
done
printf '%d passed, %d skipped, %d failed in %ss\n' "$npass" "$nskip" "${#failed[@]}" "$(( $(date +%s) - start ))"
if [ "${#failed[@]}" -gt 0 ]; then
  printf 'failed: %s\n' "${failed[*]}"
  exit 1
fi
