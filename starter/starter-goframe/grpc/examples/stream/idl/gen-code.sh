#!/usr/bin/env bash
#
# Regenerates stream.pb.go and stream_grpc.pb.go under idl/stream/ from
# stream.proto. Run this after editing stream.proto. Requires protoc,
# protoc-gen-go and protoc-gen-go-grpc on PATH.
#
# paths=source_relative keeps the generated files next to the module-relative
# source path instead of under the go_package import path.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

protoc \
    --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    stream.proto

mv stream.pb.go stream_grpc.pb.go stream/
