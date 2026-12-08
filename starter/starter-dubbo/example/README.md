# starter-dubbo Example

The application exports the server itself and registers its services through the
`ServiceRegister` passed to `StarterDubbo.NewServer`. It runs without a registry: the
smoke client dials `127.0.0.1:20000` directly.

## Features

- **RPC Call**: client calls the `Greet` method over Triple and verifies the response
- **Service Registration**: `greet.RegisterGreetServiceHandler` inside the application's `ServiceRegister`

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter-dubbo/example
go run . -manual
```

Terminal 2, call it with a direct-dial client:
```go
cli, _ := client.NewClient(client.WithClientURL("127.0.0.1:20000"))
svc, _ := greet.NewGreetService(cli)
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "Hello, Dubbo-Go!"}) // -> "Hello, Dubbo-Go!"
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
