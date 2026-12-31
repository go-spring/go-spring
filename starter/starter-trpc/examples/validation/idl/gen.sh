#!/usr/bin/env bash
#
# Regenerates greet.pb.go, greet.trpc.go and greet.pb.validate.go under idl/proto
# from greet.proto. Run this after editing greet.proto. Requires:
#
#   go install trpc.group/trpc-go/trpc-cmdline/trpc@latest
#   go install github.com/envoyproxy/protoc-gen-validate@latest
#   protoc, with the google/protobuf well-known types on an include path
#   (set PROTOBUF_INCLUDE when protoc does not ship them)
#
# --rpconly emits only the RPC stubs (messages + service desc + client proxy),
# not a full project scaffold; --nogomod and --mock=false keep the example a
# single module with no per-idl go.mod or mock code.
#
# The validation file is generated separately by protoc-gen-validate, with the
# module's validate/validate.proto on the include path.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

trpc create --rpconly --nogomod --mock=false --protofile greet.proto -o proto

wkt_include="${PROTOBUF_INCLUDE:-}"
if [[ -z "$wkt_include" ]]; then
	for d in /opt/homebrew/include /opt/homebrew/opt/protobuf/include \
		/opt/homebrew/opt/protobuf@*/include \
		/usr/local/include /usr/include \
		"$(dirname "$(dirname "$(command -v protoc)")")/include"; do
		if [[ -f "$d/google/protobuf/descriptor.proto" ]]; then
			wkt_include="$d"
			break
		fi
	done
fi
if [[ -z "$wkt_include" ]]; then
	echo "protoc cannot find google/protobuf/descriptor.proto; set PROTOBUF_INCLUDE" >&2
	exit 1
fi

protoc -I. -I "$wkt_include" \
	-I "$(go list -m -f '{{.Dir}}' github.com/envoyproxy/protoc-gen-validate)" \
	--validate_out=lang=go,paths=source_relative:./proto greet.proto
