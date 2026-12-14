# starter-kitex Retry Example

Kitex's client-side failure retry, built from the `kitex` core packages and passed per call with
`callopt.WithRetryPolicy`. The server and the starter are untouched: retry is a client decision.
No registry and no docker; the client connects to `host:port` directly.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. Retry is opt-in per call.** Kitex does not retry arbitrary failures by default. The policy is
built once and handed to the call:

```go
fp := retry.NewFailurePolicy()
fp.WithMaxRetryTimes(2)        // two retries after the first call
fp.WithFixedBackOff(5)         // milliseconds between attempts
fp.WithSpecifiedResultRetry(rr)
p := retry.BuildFailurePolicy(fp)

cli.Echo(ctx, req, callopt.WithRetryPolicy(p))
```

**2. The predicate sees the RPC error, not the business status code.** A status set with
`kerrors.NewBizStatusError` travels on the RPCInfo's `BizStatusErr` and becomes the call result only
*after* the retry loop, so a retry predicate cannot match its code. Match an error kind instead. The
example matches `kerrors.ErrRemoteOrNetwork`; narrow it to the kinds your service treats as
transient:

```go
rr := &retry.ShouldResultRetry{
    ErrorRetryWithCtx: func(ctx context.Context, err error, ri rpcinfo.RPCInfo) bool {
        return errors.Is(err, kerrors.ErrRemoteOrNetwork)
    },
}
```

Kitex retries timeouts by default; a non-nil `ShouldResultRetry` adds this kind on top of that.

**3. Retry is for idempotent calls only.** The handler here is a read. Do not opt a write into a
retry policy unless the operation is safe to repeat; Kitex cannot know that for you.

**4. The wire format carries the error.** Both sides install the TTHeader meta handlers, so a
handler error is reported to the client as a remote error the predicate can inspect.

**5. The same policy can be configured on the client.** `client.WithRetryMethodPolicies` takes a
method-name map and `client.WithFailureRetry` a wildcard policy; both are client-level equivalents
of the per-call option used here.

## What the self-test asserts

- `Echo("flaky")` succeeds, and the server saw exactly **3** attempts for it (the first two fail);
- the same call **without** a policy returns the server's error, and the server saw exactly **1**
  attempt.

## Layout

- `idl/echo.thrift`: the service
- `kitex_gen/`: the generated stubs
- `main.go`: the handler, the retry policy, the extension functions and the self-test
- `conf/app.properties`: the server's addr and name

## Manual Testing

Terminal 1, start the service and keep it running:

```bash
cd starter/starter-kitex/examples/retry
go run . -manual
```

The service listens on `127.0.0.1:8890`. `Echo` with a `flaky` message needs three attempts with
the retry policy and fails on the first one without it.

Press `Ctrl+C` to stop the service.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example; the example self-asserts the retried call and the call
without a policy, and exits non-zero on failure. No external service is needed.
