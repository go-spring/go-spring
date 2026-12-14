#!/usr/bin/env bash
#
# Regenerates proto/stream.pb.go (messages) and proto/stream.triple.go (Triple
# stubs) from stream.proto. Run this after editing stream.proto. Requires:
#
#   protoc                  https://github.com/protocolbuffers/protobuf/releases
#   protoc-gen-go           go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
#   protoc-gen-go-triple    go install github.com/dubbogo/protoc-gen-go-triple/v3@latest
#
# protoc-gen-go-triple resolves the Go module it writes into, so protoc must
# run from inside the example module (not from idl/); paths=source_relative
# keeps the output next to the proto under idl/proto. GOWORK=off stops the
# repo go.work (which does not list these modules) from leaking into the
# plugin's module lookup.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

GOWORK=off protoc -I idl \
    --go_out=idl/proto --go_opt=paths=source_relative \
    --go-triple_out=idl/proto \
    idl/stream.proto
