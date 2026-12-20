# config-nacos conformance probe

A long-running config probe for the behavior the normal examples/basic/wiring_test.go does not
cover: invalid content (last-good), deleted keys, server restart, and CLI/env
precedence. It is component-specific, so it lives with the Nacos config
starter rather than in `contrib/`.

## Run

Start Nacos, then:

```bash
# from this directory (starter/starter-config-nacos/conformance)
go run .            # prints VALUE=<int> every 500ms
```

Publish through the SDK's gRPC path (works on Nacos 2.x and 3.x):

```bash
go run ./publish gs-conf-probe 'demo.message=42'
go run ./publish gs-conf-probe 'demo.message=oops'   # refresh fails; VALUE stays 42
go run ./publish delete gs-conf-probe                # optional import falls back to 0
```

The automated sequence is `bash check.sh` (the examples/basic/wiring_test.go's `check.sh` calls
`../conformance/check.sh`): it asserts last-good, delete fallback, restart
reconnect, CLI/env precedence, and required-missing startup failure.

`conf/app.properties` imports `gs-conf-probe` from `127.0.0.1:8848` as an
optional config. Change the import/address there to point at another server.

## What to watch

- valid value: `VALUE=42`
- invalid value: refresh failure in the log, `VALUE` stays at the last good one
- delete: the optional import falls back to the default (`VALUE=0`)
- CLI/env override: run with `-Ddemo.message=7` or `GS_DEMO_MESSAGE=8`
