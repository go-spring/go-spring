# starter-goframe/http Validation Example

Request validation in a goframe typed handler. The rules are `v` tags on the request struct; ghttp
parses and validates the struct before calling the handler, so an invalid request never reaches the
business code. No validation code is written by hand.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. The rules live on the request struct, next to the field they constrain.**

```go
type greetReq struct {
	Name string `json:"name" v:"required|length:2,16"`
	Age  string `json:"age"  v:"required|integer|between:1,150"`
}
```

A typed handler (`func(ctx, req *greetReq) (*greetRes, error)`) makes ghttp call
`Request.Parse`, which converts the query/body and then runs the `v` rules. A handler that takes a
plain `*ghttp.Request` gets no automatic validation.

**2. A broken rule never reaches the handler.** The self-test counts handler invocations: both
rejections leave the counter untouched.

**3. The starter shapes nothing; the application does.** ghttp records the validation error as
`gcode.CodeValidationFailed` (51). The example's own `respond` middleware maps that to HTTP `400`
with `{code,message}`. `ghttp.MiddlewareHandlerResponse` is the alternative: it returns the same
code in a 200 envelope, which is why the example uses its own middleware for a teaching-friendly
status.

**4. Declare the field as a string when the type rule matters.** `Request.Parse` converts before it
validates, and goframe's converter is lenient: `"abc"` assigned to an `int` field silently becomes
`0`, so the `integer` rule never sees the original value. Keeping `Age` a `string` lets
`integer` report the real problem:

```
The age value `abc` is not an integer
```

The handler uses the validated string directly. Bounds are inclusive: `150` is accepted.

## What the self-test asserts

- a valid body reaches the handler and returns `Hello, Go-Spring (age 10)!` with code `0`;
- a missing required field returns HTTP `400` with code `51` and a message naming `name`, and the
  handler is not called;
- a non-integer `age` returns HTTP `400` with code `51` and a message naming `age`, and the handler
  is not called;
- the upper bound `150` is accepted and reaches the handler;
- the counter proves only the two valid requests invoked the handler;
- the listener is closed after `gs.RunSmoke` returns.

## Layout

- `main.go`: the single `RegisterFunc` that mounts the routes, the request/response types, the
  response middleware and the self-test
- `conf/app.properties`: one goframe HTTP entry; the single `RegisterFunc` serves it

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-goframe/http/example-validation
go run . -manual
```

Terminal 2:
```bash
curl -i -X POST http://127.0.0.1:8020/greet \
  -H 'Content-Type: application/json' -d '{"name":"Go-Spring","age":"10"}'
# -> 200 {"code":0,"message":"OK","data":{"message":"Hello, Go-Spring (age 10)!"}}

curl -i -X POST http://127.0.0.1:8020/greet \
  -H 'Content-Type: application/json' -d '{"age":"10"}'
# -> 400 {"code":51,"message":"The name field is required"}

curl -i -X POST http://127.0.0.1:8020/greet \
  -H 'Content-Type: application/json' -d '{"name":"Go-Spring","age":"abc"}'
# -> 400 {"code":51,"message":"The age value `abc` is not an integer"}
```

Press Ctrl+C to stop; the example then checks the listener is closed.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
