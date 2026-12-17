#!/usr/bin/env bash
#
# Regenerates the Kitex stubs under kitex_gen/ from the protobuf IDL. Run this
# after editing idl/echo.proto. Requires the kitex generator plus protoc and
# the protoc-gen-go plugin on PATH (fastpb is used when available):
#
#   go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

kitex -module go-spring.org/starter-kitex/examples/protobuf -service echo idl/echo.proto
# The tool also scaffolds an application; only the stubs belong to the example.
rm -f build.sh handler.go main.go kitex_info.yaml idl/kitex_info.yaml
rm -rf script
