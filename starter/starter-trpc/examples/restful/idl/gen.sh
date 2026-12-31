#!/usr/bin/env bash
#
# Regenerates greet.pb.go and greet.trpc.go under idl/proto/ from greet.proto using
# the tRPC command-line tool. Run this after editing greet.proto. Requires:
#
#   go install trpc.group/trpc-go/trpc-cmdline/trpc@latest
#
# --rpconly emits only the RPC stubs (messages + service desc + client proxy),
# not a full project scaffold; --nogomod and --mock=false keep the example a
# single module with no per-idl go.mod or mock code.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

trpc create --rpconly --nogomod --mock=false --protofile greet.proto -o proto
