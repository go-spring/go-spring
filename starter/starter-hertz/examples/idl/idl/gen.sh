#!/usr/bin/env bash
#
# Regenerates gen/ from greet.idl with gs-http-gen. Run it after editing the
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

rm -rf gen
mkdir -p gen
"${bin}" --server --output gen --go_package greet

# The OpenAPI document derived from the same IDL, for clients and docs.
"${bin}" --openapi --output .

# The tool writes its output with the executable bit set; source is not.
chmod 644 gen/* openapi.json

echo "generated: $(ls gen | tr '\n' ' ') openapi.json"
