#!/usr/bin/env bash
#
# Regenerates stream.pb.go and stream.trpc.go under idl/proto/ from stream.proto using
# the tRPC command-line tool. Run this after editing stream.proto. Requires:
#
#   go install trpc.group/trpc-go/trpc-cmdline/trpc@latest
#
# --rpconly emits only the RPC stubs (messages + service desc + client proxy),
# not a full project scaffold; --nogomod and --mock=false keep the example a
# single module with no per-idl go.mod or mock code.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

trpc create --rpconly --nogomod --mock=false --protofile stream.proto -o proto
