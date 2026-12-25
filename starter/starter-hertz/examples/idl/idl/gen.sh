#!/usr/bin/env bash
#
# Regenerates greet/ from greet.idl with gs-http-gen. Run it after editing the
# IDL; the output is committed, like any generated stub. The tool reads
# *.idl and meta.json from its working directory, so it runs from here.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

bin="$(mktemp)"
rm -f "${bin}"
trap 'rm -f "${bin}"' EXIT

# Built from the in-repo source so the example and the generator move together.
(cd ../../../../../gs/gs-http-gen && GOWORK=off go build -o "${bin}" .)

rm -rf greet
mkdir -p greet
"${bin}" --server --output greet --go_package greet

# The OpenAPI document derived from the same IDL, for clients and docs.
"${bin}" --openapi --output .

# The tool writes its output with the executable bit set; source is not,
# and groups imports its own way; both are normalized before committing.
chmod 644 greet/* openapi.json
goimports -w greet/*.go

echo "generated: $(ls greet | tr '\n' ' ') openapi.json"
