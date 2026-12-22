# starter-trpc RESTful Example

One protobuf service served over three protocols at once, plus a standard HTTP handler. Which
protocol each entry speaks, and on which port, is decided entirely in `trpc_go.yaml`; the code
registers the service once.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. One service, three protocols.** tRPC-Go has three HTTP-based service shapes:

| Shape | `protocol` in yaml | Routes come from | Port here |
| --- | --- | --- | --- |
| tRPC protocol | `trpc` | the stubs | 8002 |
| Generic HTTP RPC | `http` | the stubs, URL is `/<package.service>/<method>` | 8003 |
| RESTful | `restful` | the `trpc.api.http` annotations in the proto | 8004 |
| Standard HTTP | `http_no_protocol` | handlers you write, no IDL | 8005 |

**tRPC requires a port per service entry**, so one service on three protocols is three entries.

**2. The code registers once.** `pb.RegisterGreeterService(s, impl)` hands the service description to
every service entry of the server, and each takes what its protocol needs: the unary handlers for
trpc and http, the generated bindings for restful. The handlers never learn which protocol carried a
request — the framework transcodes HTTP into the same protobuf messages.

**3. HttpRule decides where a field comes from.** The three sources can appear in one RPC:

```protobuf
rpc GreetFor(GreetForRequest) returns (HelloReply) {
  option (trpc.api.http) = {
    post: "/v1/users/{user}/greetings"   // user ← URL path
    body: "text"                         // text ← request body
  };                                     // style ← bound by neither, so a query parameter
};
```

- `body: "*"`: the whole request body is the request message
- `additional_bindings`: further routes for the same RPC
- `trpc create` generates the RESTful stubs from the annotations, no extra flag

**4. RESTful can choose its success status.** A handler calling
`restful.SetStatusCodeOnSucceed(ctx, http.StatusCreated)` answers 201; the default is 200.

**5. Business errors are `errs.New`, carried differently by each protocol.** This is the upstream
recommendation, and how the framework recognises a business failure:

| Protocol | What the caller sees |
| --- | --- |
| tRPC | the call returns an error; `errs.Code(err)` is the business code |
| Generic HTTP RPC | status 200, empty body, the code in the `Trpc-Func-Ret` response header |
| RESTful | status 500, body `{"code":12001,"message":"..."}` |

The two HTTP shapes differ on purpose: generic HTTP RPC mirrors the tRPC protocol (failure leaves
the body empty and reports in headers), RESTful renders an HTTP-style error.

**6. Filters cover every entry.** The `recovery` named under `server.filter` protects the handlers of
all three protocols.

## Layout

- `idl/greet.proto`: the service and its HttpRules. Run `./idl/gen.sh` after editing it
- `main.go`: the service implementation and the self-test
- `trpc_go.yaml`: the four service entries

## Manual Testing

```bash
cd starter/starter-trpc/examples/restful
go run . -manual
```

In another terminal:

```bash
# RESTful
curl -XPOST -H"Content-Type: application/json" -d'{"name":"world"}' 127.0.0.1:8004/v1/hello
curl 127.0.0.1:8004/v1/hello/world
curl -XPOST -H"Content-Type: application/json" -d'"hi"' '127.0.0.1:8004/v1/users/Ada/greetings?style=loud' -i

# Generic HTTP RPC: the URL is the service name plus the method
curl -XPOST -H"Content-Type: application/json" -d'{"name":"world"}' 127.0.0.1:8003/trpc.helloworld.rest.Greeter/Hello

# Standard HTTP
curl 127.0.0.1:8005/healthz
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

The self-test covers a call on each protocol, RESTful's three field sources, the 201 status, the
business error code on all three protocols, and the standard HTTP handler. No external service is
needed; exit code 0 means pass.
