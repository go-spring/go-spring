#!/usr/bin/env bash
#
# Regenerates stream.pb.go (messages) and stream.triple.go (Triple stubs) under
# idl/proto/ from stream.proto. Run this after editing stream.proto. Requires:
#
#   protoc                  https://github.com/protocolbuffers/protobuf/releases
#   protoc-gen-go           go install google.golang.org/protobuf/cmd/protoc-gen-go
#   protoc-gen-go-triple    go install github.com/dubbogo/protoc-gen-go-triple/v3@latest
#
# protoc-gen-go-triple writes relative to the enclosing Go module (it reads
# GOMOD), so this script must run from inside examples/stream. The plugin
# requires the package name after ";" in go_package; the proto carries it.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

protoc -I . \
    --go_out=proto --go_opt=paths=source_relative \
    --go-triple_out=. \
    stream.proto

# protoc-gen-go-triple v3.0.0 cannot resolve the module on go1.27 (it runs the
# invalid "go list -m ./"), so instead of trimming the module prefix it writes
# the import path verbatim under the module root:
#   <module-root>/go-spring.org/starter-dubbo/examples/stream/idl/proto/
# Move it next to the messages and drop the empty mirror.
module_root="$(dirname "$(go env GOMOD)")"
import_path="$(sed -n 's/.*option go_package = "\([^;"]*\);.*/\1/p' stream.proto)"
mirror="${module_root}/${import_path}/stream.triple.go"
if [ -f "${mirror}" ] && [ "${mirror}" != "${PWD}/proto/stream.triple.go" ]; then
    mv "${mirror}" proto/
    rm -rf "${module_root}/go-spring.org"
fi
