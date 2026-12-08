# starter-go-zero/rest Example

The application exports the server itself and mounts its routes through the
`HandlerRegister` passed to `StarterGoZeroREST.NewServer`.

## Features

- **Routing**: `/greet` query parameter + JSON response

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter-go-zero/rest/example
go run . -manual
```

Terminal 2, run the verification command:
```bash
curl 'http://127.0.0.1:8888/greet?name=world'
# -> {"message":"Hi, world"}
```

Press `Ctrl+C` to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass.
