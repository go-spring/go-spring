# starter-oauth2-client example

Demonstrates an OAuth2 client application: one provider (OIDC discovery) and
two registrations — a confidential machine-to-machine client and a public
client running authorization-code + PKCE. The example runs a discoverable
stand-in authorization server (:9401) and a protected resource (:9402) inside
its own process, so it needs no external identity provider.

## Features

- **client_credentials**: `HTTPClient()` fetches the token on the first request, caches it and attaches the bearer header
- **The standard seam**: the same bean injected as `oauth2.TokenSource`, with `Peek`/`Valid`/`Expiry` observation handles
- **Declarative route auth**: `spring.http-client.secured.oauth2=downstream`, called through the standard `httpclt` seam with the token attached
- **A composable authentication layer**: `Transport(next)` wrapped around a custom transport
- **authorization_code + PKCE**: the public client's `BeginAuthorization` → callback state check → `Exchange` → `Refresh`
- **resilience**: business calls retry transient 503s transparently (governance rules live-reloaded from files)
- **observability**: actuator probes and Prometheus metrics; traces exported under the otel profile

## Manual verification

Terminal 1, start the service:

```bash
cd starter/experimental/starter-oauth2-client/examples/basic
go run . -manual
```

Terminal 2, run the checks:

```bash
# The protected resource (fetch a token from :9401 first)
curl -i http://127.0.0.1:9401/oauth/token -d 'grant_type=client_credentials' \
  -u demo-client:demo-secret -d audience=https://api.example.com
curl -i http://127.0.0.1:9402/api/hello -H 'Authorization: Bearer demo-access-token'
```

Press Ctrl+C to stop the service.

## Smoke test

```bash
./check.sh
```

`check.sh` runs the example and waits for its self-check; exit code 0 means it passed. It needs docker (the otel profile starts Jaeger).
