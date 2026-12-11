# starter-go-zero/rest Validation Example

[English](README.md) | [中文](README_CN.md)

Request validation in a go-zero REST handler. `httpx.Parse` fills the request struct from the query
string, then calls the struct's `Validate` method, so a request that is missing a field, has the
wrong type, or breaks a business rule is rejected before the handler runs. The starter shapes
nothing: the example's own error renderer turns the failure into a 400 JSON body.

## What it teaches

**1. Parsing and validation are two stages of one call.** The form tags declare which fields must
be present and their Go types; `httpx.Parse` enforces both while it fills the struct:

```go
type greetReq struct {
	Name string `form:"name"`
	Age  int    `form:"age"`
}
```

A field without `optional` is required (`field "name" is not set`), and the field type drives the
conversion (`age=abc` fails with a `strconv.ParseInt` error). Both mistakes are parse errors.

**2. Semantic rules live in `Validate`.** After parsing, `httpx.Parse` checks whether the request
implements `validation.Validator` (`Validate() error`) and calls it. That is where the range rule
belongs, because by then the values exist and have the right type:

```go
func (r greetReq) Validate() error {
	if r.Age < 0 || r.Age > 150 {
		return fmt.Errorf("age must be between 0 and 150, got %d", r.Age)
	}
	return nil
}
```

go-zero has no struct-tag validation DSL (unlike goframe or validator/v10). An alternative is
`httpx.SetValidator`, which installs one process-wide validator for structs that do not implement
`Validate`; a per-struct method keeps the rule next to the fields.

**3. A rejected request never reaches the handler.** The example counts handler invocations. The
missing-field, wrong-type and out-of-range requests all leave the counter untouched, so the answer
is not merely "a 400 came back" but "the business code did not run".

**4. The application owns the response shape.** The handler wraps parse and validation errors in a
local `requestError` and passes them to `httpx.ErrorCtx`; a process-wide
`httpx.SetErrorHandler` renders that as `{"code":400,"message":...}` and anything unexpected as a
500. The starter binds only `driver`, `addr` and `name`, so none of this touches it.

**5. Bounds are inclusive.** `0` and `150` are accepted, `151` is rejected.

## Routes

| Route | Result |
| --- | --- |
| `GET /greet?name=Go-Spring&age=10` | `200 {"message":"Hello, Go-Spring (age 10)!"}` |
| `GET /greet?age=10` | `400 {"code":400,"message":"field \"name\" is not set"}` |
| `GET /greet?name=Go-Spring&age=abc` | `400`, message reports the `strconv.ParseInt` failure |
| `GET /greet?name=Go-Spring&age=151` | `400 {"code":400,"message":"age must be between 0 and 150, got 151"}` |
| `GET /greet?name=Boundary&age=0` / `...&age=150` | `200`, both bounds accepted |

## What the self-test asserts

- a valid request reaches the handler, returns the greeting, and increments the counter to 1;
- a missing required `name` returns `400` with a message naming `name`, and the counter stays at 1;
- a non-integer `age` returns `400` with a message containing the offending value, and the counter
  stays at 1;
- `age=151` returns `400` with the range message, and the counter stays at 1;
- the boundary values `0` and `150` are accepted and raise the counter to 3;
- the listener is closed after `gs.RunSmoke` returns.

## Layout

- `main.go`: the `Driver`, the request struct, `Validate`, the routes and the self-test
- `conf/app.properties`: one go-zero REST entry naming the validation `Driver`

## Manual testing

Terminal 1, start the server and keep it running:

```bash
cd starter/starter-go-zero/rest/example-validation
go run . -manual
```

Terminal 2:

```bash
curl -i 'http://127.0.0.1:8888/greet?name=Go-Spring&age=10'
# -> 200 {"message":"Hello, Go-Spring (age 10)!"}

curl -i 'http://127.0.0.1:8888/greet?age=10'
# -> 400 {"code":400,"message":"field \"name\" is not set"}

curl -i 'http://127.0.0.1:8888/greet?name=Go-Spring&age=abc'
# -> 400 {"code":400,"message":"strconv.ParseInt: parsing \"abc\": invalid syntax"}

curl -i 'http://127.0.0.1:8888/greet?name=Go-Spring&age=151'
# -> 400 {"code":400,"message":"age must be between 0 and 150, got 151"}
```

Press `Ctrl+C` to stop; the example then checks the listener is closed.

## Smoke test

```bash
./check.sh
```

`check.sh` runs the example, which sends the requests above against a real server and asserts the
status codes and the handler counter. Exit code 0 means pass; no external service is needed.
