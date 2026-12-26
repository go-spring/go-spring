# starter-oauth2-client basic example

The smallest OAuth2 client walk-through: one provider (OIDC discovery) and two
registrations — a confidential machine-to-machine client (`client_credentials`)
and a public client running authorization_code + PKCE. The example runs a
discoverable stand-in authorization server (:9401) and a protected resource
(:9402) inside its own process, so it needs no external identity provider.

Sibling examples cover the other topics: `../governance` (timeout/retry and
breaker hot reload) and `../observability` (trace export, metrics and actuator
probes).

## Features

- **client_credentials**: `HTTPClient()` fetches the token on the first request, caches it and attaches the bearer header
- **The standard seam**: the same bean injected as `oauth2.TokenSource`, with `Peek`/`Valid`/`Expiry` observation handles
- **A composable authentication layer**: `Transport(next)` wrapped around a custom transport
- **authorization_code + PKCE**: the public client's `BeginAuthorization` → callback state check → `Exchange` → `Refresh`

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

`check.sh` runs the example and waits for its self-check; exit code 0 means it passed.
