# starter-kratos/http basic example

[English](README.md) | [中文](README_CN.md)

## What it teaches

One configured kratos HTTP server. A required `Server` bean calls `NewInstance` and mounts routes on the native kratos Router through `Instance.HTTP`. The handler bean is injected; a missing query parameter becomes a native kratos `errors.BadRequest` rendered by the default error encoder.

## Configuration

```properties

spring.kratos-http.api.addr=127.0.0.1:18201
spring.kratos-http.api.name=kratos-http-basic
```

## Manual testing

```bash
curl 'http://127.0.0.1:18201/greet?name=world' ; curl -i 'http://127.0.0.1:18201/greet'
```

`smoke.Run` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs the server on 18201; the self-test checks the greeting and the 400 for a missing name. Requires a zero exit and a released port.
