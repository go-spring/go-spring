#!/usr/bin/env bash
#
# Regenerates stream.pb.go and stream_grpc.pb.go under idl/stream/ from
# stream.proto. Run this after editing stream.proto. Requires protoc,
# protoc-gen-go and protoc-gen-go-grpc on PATH.
#
# paths=source_relative puts the files under idl/stream/, next to the proto,
# instead of under the go_package import path.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

mkdir -p stream
protoc --proto_path=. \
  --go_out=paths=source_relative:./stream \
  --go-grpc_out=paths=source_relative:./stream \
  stream.proto
