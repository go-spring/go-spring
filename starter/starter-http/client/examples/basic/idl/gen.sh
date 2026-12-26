#!/usr/bin/env bash
#
# Regenerates ../proto/ from greet.idl with gs-http-gen. Run it after editing
# the IDL; the output is committed, like any generated stub. The tool reads
# *.idl and meta.json from its working directory, so it runs from here.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

bin="$(mktemp)"
rm -f "${bin}"
trap 'rm -f "${bin}"' EXIT

# Built from the in-repo source so the example and the generator move together.
(cd ../../../../../../gs/gs-http-gen && GOWORK=off go build -o "${bin}" .)

rm -rf ../proto
mkdir -p ../proto
"${bin}" --client --output ../proto --go_package proto

# The tool writes its output with the executable bit set; source is not,
# and groups imports its own way; both are normalized before committing.
chmod 644 ../proto/*
goimports -w ../proto/*.go

echo "generated: $(ls ../proto | tr '\n' ' ')"
