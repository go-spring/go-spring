# starter-gin Example

One instance whose handlers bind and validate requests with gin's own machinery. **The starter
validates nothing**: binding (`c.ShouldBindJSON`, `c.ShouldBindQuery`) and the struct tags
(`json`/`form`, `binding`) are the framework's, and they live in the `Driver`. A failed
validation is answered with a 400 JSON body naming the offending field.

## Verification

`check.sh` runs the example in-process and the example asserts every case from the outside: a
valid order passes, a missing `item` and an out-of-range `count` are each rejected naming the
field, malformed JSON is rejected as a decode error, and the query route rejects a missing
`name`. `check.sh` requires the `SMOKE OK` marker, then confirms the listener was released.

## Features

- **Body binding + validation**: `POST /orders` takes `{"item","count"}`; the rules
  (`required`, `min`/`max`, `gt`/`lte`) are struct tags
- **Query binding + validation**: `GET /greet?name=` requires `name`
- **Field-level 400 body**: `{"error":"validation failed","fields":[{"field":"item","rule":"required"}]}`
- **Decode errors distinguished**: malformed JSON is a 400 too, but reported as
  `{"error":"invalid request",...}`, not as a field failure

## Branching on the framework's error type

gin's binding returns the error as `validator.ValidationErrors` when a rule fails; the handler
does not parse message strings:

```go
var verrs validator.ValidationErrors
if !errors.As(err, &verrs) {
	c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request", "detail": err.Error()})
	return false
}
for _, fe := range verrs {
	fields = append(fields, fieldError{Field: wireName(req, fe.Field()), Rule: fe.Tag()})
}
```

`fe.Field()` is the Go field name (`Item`); `wireName` maps it back to the key the caller
wrote (`item`), read from the struct tag.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.gin.api.addr=127.0.0.1:8032
spring.gin.api.driver=api
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-gin/examples/validation
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8032/orders
# -> 200, {"count":2,"item":"book","order_id":"ord-book"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"count":2}' http://127.0.0.1:8032/orders
# -> 400, {"error":"validation failed","fields":[{"field":"item","rule":"required"}]}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8032/orders
# -> 400, a fields entry for "count" with rule "lte"

curl -i http://127.0.0.1:8032/greet
# -> 400, a fields entry for "name"
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 8032 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
