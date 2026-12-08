# starter-trpc Example

The application exports the server itself and registers its service through the
`ServiceRegister` passed to `StarterTRPC.NewServer`.

## Features

- **tRPC call**: `Greet` round-trip against a programmatic `trpc.Config` (no `trpc_go.yaml`)
- **Direct connect**: the client reaches the provider by address via `ip://127.0.0.1:8000`

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/example
go run . -manual
```

Terminal 2, call `trpc.helloworld.greet.GreetService/Greet` on `127.0.0.1:8000` with any
tRPC client; the response is `{"greeting":"Hello,<name>!"}`.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
