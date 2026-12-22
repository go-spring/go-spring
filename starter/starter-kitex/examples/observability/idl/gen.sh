#!/usr/bin/env bash
#
# Regenerates the Kitex stubs under kitex_gen/ from the Thrift IDL. Run this
# after editing idl/echo.thrift. Requires the kitex + thriftgo generators:
#
#   go install github.com/cloudwego/kitex/tool/cmd/kitex@latest
#   go install github.com/cloudwego/thriftgo@latest
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

kitex -module go-spring.org/starter-kitex/examples/observability -service echo idl/echo.thrift
# kitex also drops a server scaffold (handler.go, build.sh, script/, kitex_info.yaml) next to the module; the example keeps its own main.go, so remove it.
rm -rf build.sh handler.go kitex_info.yaml script
