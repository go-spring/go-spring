#!/usr/bin/env bash
#
# Regenerates greet/ (the Go server code) and openapi.json from greet.idl.
# Run this after editing greet.idl. Requires nothing but the Go toolchain: the
# generator is built from this repository's gs/gs-http-gen module.
#
# gs-http-gen reads every *.idl file and meta.json from its working directory,
# so it runs from idl/ and writes into idl/greet.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

bin="$(mktemp)"
rm -f "${bin}"
trap 'rm -f "${bin}"' EXIT
(cd ../../../../../gs/gs-http-gen && GOWORK=off go build -o "${bin}" .)

rm -rf greet
mkdir -p greet
"${bin}" --server --output greet --go_package greet
# The tool writes its output with the executable bit set; source is not,
# and groups imports its own way; both are normalized before committing.
chmod 644 greet/* openapi.json
goimports -w greet/*.go
# The OpenAPI document is generated from the same IDL, so routes, parameters
# and validation rules in the docs cannot drift from the code.
"${bin}" --openapi --output .
echo "generated: $(ls greet | tr '\n' ' ') openapi.json"
