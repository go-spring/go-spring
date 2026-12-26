#!/usr/bin/env bash
#
# Regenerates echo.pb.go and echo_grpc.pb.go under proto/ from echo.proto.
# Run this after editing echo.proto. Requires protoc, protoc-gen-go and
# protoc-gen-go-grpc on PATH.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

mkdir -p proto
protoc --proto_path=. \
  --go_out=paths=source_relative:./proto \
  --go-grpc_out=paths=source_relative:./proto \
  echo.proto
