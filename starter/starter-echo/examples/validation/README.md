# starter-echo Example

[English](README.md) | [中文](README_CN.md)

One instance whose handlers bind and validate requests with echo's own machinery. **The starter
validates nothing**: binding (`c.Bind` with `json` / `query` tags) is the framework's, and so is
the validator — echo ships none, so the application installs one on the engine, inside the
`Server`, next to the routes. A failed validation is answered with a 400 JSON body naming
the offending field.

## Verification

`check.sh` runs the example in-process and the example asserts every case from the outside: a
valid order passes, a missing `item` and an out-of-range `count` are each rejected naming the
field, malformed JSON is rejected before validation, and the query route rejects a missing
`name`. `check.sh` requires a zero exit, then confirms the listener was released.

## Features

- **JSON body binding**: `POST /orders` binds `{item, count}` with `c.Bind` and validates it
  against `validate` tags (`required,min=1,max=32`, `required,gt=0,lte=100`)
- **Query binding**: `GET /greet?name=` binds through the `query` tag — echo binds query
  parameters only for explicit tags — and `name` is required
- **Field-level 400s**: `{"error":"validation failed","fields":[{"field":"item","rule":"required"}]}`
- **The validator is the application's**: echo's `c.Validate` answers
  `ErrValidatorNotRegistered` until an `echo.Validator` is installed; this example adapts
  `go-playground/validator` to it
- **One error handler**: `e.HTTPErrorHandler` owns the shape of every 4xx and 5xx

## Branching on the framework's error type

`c.Validate` returns whatever the installed validator returns; for go-playground that is
`validator.ValidationErrors` when a rule fails, and the handler does not parse message strings:

```go
var verrs validator.ValidationErrors
if !errors.As(err, &verrs) {
	return err // not a validation verdict
}
for _, fe := range verrs {
	fields = append(fields, fieldError{Field: fe.Field(), Rule: fe.Tag()})
}
```

`fe.Field()` already names the key the caller wrote (`item`): the validator is built with a tag
name function that reads the `json` tag, else the `query` tag, else the Go field name. A body that cannot be bound is reported by `c.Bind` as an
`*echo.HTTPError` and answered as `{"error":"malformed request"}`, apart from validation.

## Configuration

`conf/app.properties`:

```properties
spring.echo.api.addr=127.0.0.1:8041
```

There is no validation key: the tags are code, and the validator is wired by the `Server`
bean.

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/validation
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8041/orders
# -> 200, {"count":2,"item":"book","order_id":"ord-book"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"count":2}' http://127.0.0.1:8041/orders
# -> 400, {"error":"validation failed","fields":[{"field":"item","rule":"required"}]}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8041/orders
# -> 400, a fields entry for "count" with rule "lte"

curl -i 'http://127.0.0.1:8041/greet'
# -> 400, a fields entry for "name"
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `smoke.Run` and prints `SMOKE OK` at the end; `check.sh` requires a
zero exit, then verifies that port 8041 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
