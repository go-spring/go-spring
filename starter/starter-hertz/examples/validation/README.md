# starter-hertz Example

One instance whose handlers bind and validate requests with hertz's own machinery. **The starter
validates nothing**: binding (hertz's binder and the `json`/`query` tags) and the rules (the
go-tagexpr expressions in the `vd` tags) are the framework's, and they live in the
`Driver`. A failed validation is answered with a 400 JSON body naming the offending field.

## Verification

`check.sh` runs the example in-process and the example asserts every case from the outside: a
valid order passes, a missing `item` and an out-of-range `count` are each rejected naming the
field, malformed JSON is rejected as a decode error, and the query route rejects a missing
`name`. `check.sh` requires the `SMOKE OK` marker, then confirms the listener was released.

## Features

- **Body binding + validation**: `POST /orders` takes `{"item","count"}`; the rules
  (`len($) > 0 && len($) <= 32`, `$ > 0 && $ <= 100`) are `vd` tags
- **Query binding + validation**: `GET /greet?name=` requires `name`
- **Field-level 400 body**: `{"error":"validation failed","fields":[{"field":"item","rule":"required, at most 32 characters"}]}`
- **Decode errors distinguished**: malformed JSON is a 400 too, but reported as
  `{"error":"invalid request",...}`, not as a field failure

## Branching on the framework's error type

Hertz's validator reports a failed expression through an error type that lives in an internal
package, so it cannot be matched with `errors.As` directly. Its error factory is public, though:
the binder is built with a factory that returns the example's own `ruleFailure`, and the handler
branches on that type — never on a message string. Bind and Validate are two calls, which is how
a decode error is told from a rule failure:

```go
if err := binder.Bind(&c.Request, &req, c.Params); err != nil {
	invalidRequest(c, err) // the body did not decode: no field to name
	return
}
if err := binder.Validate(&c.Request, &req); err != nil {
	var failure *ruleFailure
	if !errors.As(err, &failure) {
		invalidRequest(c, err)
		return
	}
	c.JSON(http.StatusBadRequest, utils.H{"error": "validation failed",
		"fields": []fieldError{{Field: wireName(req, failure.path), Rule: failure.rule}}})
	return
}
```

The validator reports the Go field name (`Item`); `wireName` maps it back to the key the caller
wrote (`item`), read from the struct tag. `rule` is the message the `vd` tag declares with
`msg:'...'`.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8054
spring.hertz.api.driver=api
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-hertz/examples/validation
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8054/orders
# -> 200, {"count":2,"item":"book","order_id":"ord-book"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"count":2}' http://127.0.0.1:8054/orders
# -> 400, {"error":"validation failed","fields":[{"field":"item","rule":"required, at most 32 characters"}]}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8054/orders
# -> 400, a fields entry for "count" with rule "must be 1..100"

curl -i http://127.0.0.1:8054/greet
# -> 400, a fields entry for "name"
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 8054 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
