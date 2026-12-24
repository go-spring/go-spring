#!/usr/bin/env bash
#
# Regenerates echo.pb.go and echo_grpc.pb.go under idl/echo/ from echo.proto.
# Run this after editing echo.proto. Requires protoc, protoc-gen-go and
# protoc-gen-go-grpc on PATH.
#
# paths=source_relative puts the files under idl/echo/, next to the proto,
# instead of under the go_package import path.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

mkdir -p echo
protoc --proto_path=. \
  --go_out=paths=source_relative:./echo \
  --go-grpc_out=paths=source_relative:./echo \
  echo.proto
