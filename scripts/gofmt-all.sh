#!/usr/bin/env bash
#
# gofmt-all.sh - format every Go source file in the monorepo with goimports.
#
# goimports is gofmt plus import grouping: exactly two groups (standard library
# | everything else), sorted within each. gofmt alone does not regroup, so a
# hand-placed import compiles yet violates CODING_GUIDELINES §3 — this gate is
# what catches it.
#
# goimports never MERGES existing groups, though: a stray blank line inside the
# import block (a hand-pasted line, the old three-group style) survives every
# `goimports -w`. import-groups.py collapses those blank lines first; the two
# steps together are what produce exactly two groups.
#
# Requires goimports (golang.org/x/tools/cmd/goimports), which does not ship
# with the Go toolchain:  go install golang.org/x/tools/cmd/goimports@latest
# Build it with a Go toolchain at least as new as go.work's `go` line — an
# older binary fails to parse newer syntax (e.g. generic methods) and the
# run aborts on those files.
#
# By default files are rewritten in place. Use --check to instead report files
# whose formatting differs from goimports' and exit non-zero (CI gate).
#
# Excludes vendored code, test fixtures and scratch directories so that upstream
# code and intentional testdata formatting are left untouched:
#   .git/  vendor/  node_modules/  testdata/  temp/
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

print_separator() {
    echo "=================================================="
}

command_exists() {
    command -v "$1" >/dev/null 2>&1
}

show_help() {
    cat <<EOF
Usage: ./scripts/gofmt-all.sh [options]

Runs goimports across every Go file in the repository.

Options:
  -l, --check    List files whose formatting differs from goimports' and
                 exit 1 if any are found. Files are not modified.
  -h, --help     Show this help message

By default (no flags) files are rewritten in place.
Excludes: .git/, vendor/, node_modules/, testdata/, temp/
EOF
}

check_mode=0
if [ $# -gt 0 ]; then
    case "$1" in
        -l|--check) check_mode=1 ;;
        -h|--help)  show_help; exit 0 ;;
        *) echo "Error: unexpected argument $1" >&2; show_help >&2; exit 1 ;;
    esac
fi

if ! command_exists goimports; then
    echo "Error: goimports is not installed — go install golang.org/x/tools/cmd/goimports@latest" >&2
    exit 1
fi

# Collect Go files, skipping vendored code, test fixtures and scratch dirs.
go_files=()
while IFS= read -r f; do
    go_files+=("$f")
done < <(find "$REPO_ROOT" \
    -type f -name '*.go' \
    ! -path '*/.git/*' \
    ! -path '*/vendor/*' \
    ! -path '*/node_modules/*' \
    ! -path '*/testdata/*' \
    ! -path '*/temp/*')

if [ "${#go_files[@]}" -eq 0 ]; then
    echo "No Go files found."
    exit 0
fi

print_separator
if [ "$check_mode" -eq 1 ]; then
    echo "Checking goimports on ${#go_files[@]} files..."
    print_separator
    output="$(goimports -l "${go_files[@]}" 2>&1)" || true
    if [ -n "$output" ]; then
        echo "The following files are not goimports-ed (gofmt or import grouping):"
        echo "$output"
        echo ""
        echo "Run './scripts/gofmt-all.sh' to fix."
        exit 1
    fi
    output="$(python3 "$REPO_ROOT/scripts/import-groups.py" --check "${go_files[@]}")" || true
    if [ -n "$output" ]; then
        echo "The following files have more than two import groups (blank line inside the import block):"
        echo "$output"
        echo ""
        echo "Run './scripts/gofmt-all.sh' to fix."
        exit 1
    fi
    echo "All Go files are goimports-ed."
    exit 0
fi

echo "Formatting ${#go_files[@]} files in place..."
print_separator
python3 "$REPO_ROOT/scripts/import-groups.py" "${go_files[@]}"
goimports -w "${go_files[@]}"
echo "Done."
