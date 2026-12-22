#!/usr/bin/env bash
#
# Regenerates the Kitex stubs under kitex_gen/ from the Thrift IDL. Run this
# after editing idl/stream.thrift. Requires the kitex + thriftgo generators:
#
#   go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
#   go install github.com/cloudwego/thriftgo@latest
#
# -streamx is what emits the streaming client/server shape: Thrift streaming
# is declared with the streaming.mode annotation, and the generated client
# switches to the TTHeaderStreaming transport.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

kitex -streamx -module go-spring.org/starter-kitex/examples/stream -service numbers idl/stream.thrift
# kitex also drops a server scaffold (handler.go, build.sh, script/, kitex_info.yaml) next to the module; the example keeps its own main.go, so remove it.
rm -rf build.sh handler.go kitex_info.yaml script
