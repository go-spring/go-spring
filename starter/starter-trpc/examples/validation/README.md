# starter-trpc Validation Example

Request validation as a tRPC-Go filter: the rules are annotations in `greet.proto`, the
`validation` filter named in `trpc_go.yaml` enforces them before the handler runs. No validation
code is written by hand.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. The rules live in the IDL, next to the field they constrain.**

```protobuf
import "validate/validate.proto";

message GreetRequest {
  string name = 1 [(validate.rules).string = {min_len: 1, max_len: 20}];
  int32 age = 2 [(validate.rules).int32 = {gte: 0, lte: 150}];
}
```

`protoc-gen-validate` turns them into `greet.pb.validate.go`: a `Validate() error` method on each
message. The filter calls it through a small interface, so the request type never names the
filter and the filter never names the request type.

**2. It is two lines to enable.** Import the plugin for its side effects and name the filter:

```go
import _ "trpc.group/trpc-go/trpc-filter/validation"
```

```yaml
server:
  filter:
    - validation
```

Set on a service entry instead, it applies to that service only; the same name under
`client.filter` validates responses on the client side.

**3. A broken rule never reaches the handler.** The filter answers with
`errs.RetServerValidateFail` (code 51) and the message names the field and the rule:

```
invalid GreetRequest.Age: value must be inside range [0, 150]
```

**4. The error code is configurable.** `plugins.auth.validation.server_validate_err_code`
replaces 51 when a product has its own code space; `enable_error_log` adds a local log line.

**5. Bounds are inclusive.** `gte: 0, lte: 150` accepts both 0 and 150; the self-test checks the
upper boundary.

## Regenerating

`idl/gen.sh` runs `trpc create` for the stubs, then `protoc-gen-validate` for
`greet.pb.validate.go`. The second step needs the protobuf well-known types on the include path;
set `PROTOBUF_INCLUDE` if `protoc` does not ship them.

## Layout

- `idl/greet.proto`: the service with its validation annotations
- `idl/proto/greet.pb.validate.go`: the generated `Validate` methods
- `main.go`: the handler and the self-test
- `trpc_go.yaml`: the `validation` filter and the service entry

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-trpc/examples/validation
go run . -manual
```

Call `trpc.helloworld.greet.GreetService/Greet` on `127.0.0.1:8011` with an empty `name` to see
code 51, and with a valid one to see the greeting.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
