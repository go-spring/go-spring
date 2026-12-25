# starter-oauth2-authorization-server example

End-to-end single-process demonstration combining
`starter-oauth2-authorization-server` and `starter-oauth2-resourceserver` with
zero external dependencies and a self-asserting smoke run.

## Features

- **Container seams**: registers `ResourceOwnerAuthenticator` and `TokenCustomizer` (stamping `aud`) as beans
- **authorization_code + PKCE (S256)**: public client code exchange, PKCE mismatch rejection
- **Resource server interop**: verified by `starter-oauth2-resourceserver` behind `starter-http-server`'s Authenticate / Authorize / CORS / CSRF middleware chain
- **refresh_token rotation**: replaying a rotated refresh token is rejected
- **client_credentials**: confidential client access-token issuance
- **Introspection & revocation**: `/oauth2/introspect` active -> `/oauth2/revoke` -> `"active": false`
- **Discovery & JWKS**: `/.well-known/oauth-authorization-server` and `/jwks`

## Manual verification

Terminal 1:

```bash
cd starter/experimental/starter-oauth2-authorization-server/examples/basic
go run . -manual
```

Terminal 2:

```bash
curl -s http://127.0.0.1:9090/oauth2/.well-known/oauth-authorization-server
curl -s http://127.0.0.1:9090/oauth2/token \
  -d 'grant_type=client_credentials&client_id=svc&client_secret=svc-secret&scope=read'
```

Press Ctrl+C to stop.

## Smoke test

```bash
./check.sh
```
