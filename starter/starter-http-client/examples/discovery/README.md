# starter-http-client discovery example

Shows the generated client addressing a logical service name instead of a
fixed address: `conf/app.properties` sets `service-name=greet-svc` and
`discovery=static`, the static discovery backend resolves two in-process
backends, and the client round-robins across them (observed through `servedBy`).

## Run

```bash
./check.sh
```

No docker is required: the example starts both backends in-process and exits
once the smoke has seen replies from both instances.
