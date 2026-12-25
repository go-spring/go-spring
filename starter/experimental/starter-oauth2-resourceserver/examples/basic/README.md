# starter-oauth2-resourceserver example

Demonstrates an OAuth2 resource server whose endpoints are protected by JWT
bearer authentication. The example runs a stand-in authorization server inside
its own process (discovery document + JWKS, with key rotation), so it needs no
external identity provider.

## Features

- **Three key sources**: `hmac` (shared secret), `remote` (`jwk-set-uri`), `oidc` (`issuer-uri` through discovery)
- **Opaque tokens**: the `opaque` entry resolves identities through the stand-in IdP's RFC 7662 introspection endpoint; a token it does not vouch for gets 401
- **Token authentication**: a request without a bearer token gets 401
- **Invalid token rejection**: wrong key, wrong audience or wrong issuer gets 401
- **Algorithm-confusion refusal**: a token forged by signing with the public key as an HMAC secret gets 401
- **Identity propagation**: `/<entry>/me` echoes the authenticated subject
- **Key rotation**: once the issuer swaps its key, the new token passes on its first request, without a restart

## Manual verification

Terminal 1, start the service:

```bash
cd starter/experimental/starter-oauth2-resourceserver/examples/basic
go run . -manual
```

Terminal 2, run the checks:

```bash
# No token -> 401
curl -i http://127.0.0.1:9090/hmac/me

# With token -> 200
curl -i -H 'Authorization: Bearer <token>' http://127.0.0.1:9090/oidc/me
```

Press Ctrl+C to stop the service.

## Smoke test

```bash
./check.sh
```

`check.sh` runs the example and waits for its self-check; exit code 0 means it passed.
