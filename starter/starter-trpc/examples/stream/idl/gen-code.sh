#!/usr/bin/env bash
#
# Regenerates stream.pb.go and stream.trpc.go under idl/ from stream.proto using
# the tRPC command-line tool. Run this after editing stream.proto. Requires:
#
#   go install trpc.group/trpc-go/trpc-cmdline/trpc@latest
#
# --rpconly emits only the RPC stubs (messages + service desc + client proxy),
# not a full project scaffold. The trailing "mockgen" warning about go.mod is
# harmless — the .pb.go/.trpc.go files are generated before it. The example is
# a single module, so no per-idl go.mod is kept.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

trpc create --rpconly --protofile stream.proto -o .
rm -f go.mod
