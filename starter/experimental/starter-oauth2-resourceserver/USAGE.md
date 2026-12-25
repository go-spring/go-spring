# starter-oauth2-resourceserver Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `jwks.go`, `validator.go`,
`validator_test.go`) and the runnable [examples/basic/wiring_test.go/](examples/basic/wiring_test.go/) (smoke: `examples/basic/wiring_test.go/check.sh`).
**JWT claim semantics are [RFC 7519](https://datatracker.ietf.org/doc/html/rfc7519); discovery
is [OIDC Discovery](https://openid.net/specs/openid-connect-discovery-1_0.html) and
[RFC 8414](https://datatracker.ietf.org/doc/html/rfc8414)** — everything below is go-spring's
increment: binding, beans, fail-fast assembly, key-source discipline.

**Activation**: one `*Validator` bean per entry under
`spring.security.oauth2.resourceserver.jwt.<name>`, exported as a `security.TokenValidator`; the
prefix names the implementation, `conf.BindEach` binds every entry and there is no `backend`
discriminator. An empty table registers nothing. **Exactly one key source per entry**
(`issuer-uri` / `jwk-set-uri` / `public-key(-file)` / `secret`); zero or more than one fails at
configuration binding.

---

## 1. Complete worked project

An orders API that accepts bearer tokens minted by an authorization server. The examples/basic/wiring_test.go is this
layout, with a stand-in identity provider inside its own process (discovery document + JWKS,
with key rotation) so it needs nothing external:

```
examples/basic/wiring_test.go/
├── go.mod
├── main.go            # the app: three entries, one mux
├── idp.go             # examples/basic/wiring_test.go only: the stand-in authorization server
├── wiring_test.go     # wiring check (milliseconds)
└── conf/
    └── app.properties
```

**conf/app.properties** — one entry per key source:

```properties
# A shared HMAC secret
spring.security.oauth2.resourceserver.jwt.hmac.secret=example-shared-secret
spring.security.oauth2.resourceserver.jwt.hmac.audiences=example-api

# A JWKS endpoint, directly
spring.security.oauth2.resourceserver.jwt.remote.jwk-set-uri=http://127.0.0.1:9091/jwks
spring.security.oauth2.resourceserver.jwt.remote.audiences=example-api

# Resolved through OIDC discovery; also pins iss
spring.security.oauth2.resourceserver.jwt.oidc.issuer-uri=http://127.0.0.1:9091
spring.security.oauth2.resourceserver.jwt.oidc.audiences=example-api
```

**main.go** — inject the seam and compose it with the middleware:

```go
gs.Provide(func(hmac, remote, oidc security.TokenValidator) *gs.HttpServeMux {
    mux := http.NewServeMux()
    for name, v := range map[string]security.TokenValidator{"hmac": hmac, "remote": remote, "oidc": oidc} {
        sub := http.NewServeMux()
        sub.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
            a, _ := security.FromContext(r.Context())
            fmt.Fprintf(w, "hello %s", a.Principal.Subject)
        })
        mux.Handle("/"+name+"/", http.StripPrefix("/"+name, StarterHTTPServer.Authenticate(v, true)(sub)))
    }
    return &gs.HttpServeMux{Handler: mux}
}, gs.IndexArg(0, gs.TagArg("hmac")), gs.IndexArg(1, gs.TagArg("remote")), gs.IndexArg(2, gs.TagArg("oidc")))
```

**Verify** (what `examples/basic/wiring_test.go/check.sh` does):

```bash
bash examples/basic/wiring_test.go/check.sh
# Expected output contains:
#   Response from resource server: rejected missing, forged, wrong-audience,
#   alg-confused and foreign-issuer tokens; verified hmac, jwk-set-uri and
#   issuer-uri tokens; picked up a rotated key without restart
```

---

## 2. Assembly and sequence

### 2.1 Bean lifecycle

```
import starter-oauth2-resourceserver
  └─ gs.Module(OnProperty("spring.security.oauth2.resourceserver.jwt"))
        └─ per <name>: c.source() check → Provide(newValidator).Name(<name>).As[security.TokenValidator]()
gs.Run()
  ├─ config binding: exactly one key source per entry, else it fails here
  ├─ bean construction: newValidator
  │     ├─ resolves the key source; algorithm incompatible with it → error
  │     ├─ issuer-uri: reads the discovery document now (failure = startup failure),
  │     │             checks the document's issuer
  │     └─ jwk-set-uri / issuer-uri: builds the jwksCache only, fetches nothing
  ├─ request time: the first validation fetches the JWKS; afterwards it is served from the cache
  └─ shutdown: no destroy (no goroutine, no dedicated connection)
```

### 2.2 One validation, layer by layer

`v.Validate(ctx, token)` behind `Authenticate(v, true)`:

1. `jwt.Parser.ParseWithClaims`: the algorithm set is limited by the key source (never HS* for
   an asymmetric source); `exp`/`nbf`/`iat` with `leeway`; `iss` when issuer or issuer-uri is set.
2. keyfunc:
   - `secret` / `public-key`: the local key is returned directly.
   - `jwk-set-uri` / `issuer-uri`: the header `kid` is looked up in the `jwksCache`; never
     loaded, past `jwks-refresh`, or unknown `kid` → reload (skipped when the last attempt
     was under 1s ago). A failed reload with keys cached → Warn, keep serving the cache;
     nothing cached → error.
3. With `audiences` non-empty, `aud` must match one of them.
4. `scope-claim`/`roles-claim` (string or array) are flattened into `Authorities`, and the
   authenticated `security.Authentication` is returned.

---

## 3. Per-key behavior

| Key | Type | Default | Behavior | When wrong |
|-----|------|---------|----------|-----------|
| `issuer-uri` | string | — | Reads `{issuer}/.well-known/openid-configuration` at startup, then the RFC 8414 path on 404; checks the document's `issuer` equals the configured value; pins the expected `iss` | Unreachable / mismatched issuer → **startup failure** |
| `jwk-set-uri` | string | — | JWKS endpoint; fetched lazily | An endpoint error surfaces on the first request |
| `issuer` | string | — | Overrides the expected `iss` | Token `iss` mismatch → 401 |
| `public-key` / `public-key-file` | string | — | Static PEM; the file wins over the inline value | Parse failure → startup failure |
| `secret` | string | — | HMAC key; only HS* is accepted | Only HS*-signed tokens verify |
| `audiences` | []string | — | Any one `aud` match is enough; empty = no check | No match → 401 |
| `algorithm` | string | compatible set | Case-insensitive; must be compatible with the source family | Incompatible → startup failure |
| `jwks-refresh` | duration | `15m` | Cache lifetime | — |
| `jwks-timeout` | duration | `10s` | Timeout of each discovery/JWKS fetch | A hung IdP blocks the first request for at most this long |
| `scope-claim` / `roles-claim` | string | `scope` / `roles` | Claim names mapped to authorities | Wrong name → no authorities, `Authorize` answers 403 everywhere |
| `leeway` | duration | `0` | Tolerance for `exp`/`nbf`/`iat` | The default 0 is a hidden trap on multi-clock deployments; give it 30s–1m as needed |
| `tls.enabled` etc. | — | off | TLS settings for the discovery/JWKS fetches (`ca-file`, `server-name`, `insecure-skip-verify`) | A private-CA IdP without it → startup failure (issuer-uri) or first-request failure |

### Choosing a key source

| Situation | Use |
|-----------|-----|
| A standard OIDC / OAuth2 authorization server (Keycloak, Auth0, Okta, Azure AD, …) | `issuer-uri` |
| Publishes only a JWKS, no discovery document | `jwk-set-uri` |
| A fixed public key, no dependency on remote availability | `public-key(-file)` |
| A symmetric key shared out of band with the signer (non-OAuth2 setups included) | `secret` |

### The opaque-token table

`spring.security.oauth2.resourceserver.opaque-token.<name>.*`, one `*OpaqueValidator` per entry, exported as a `security.TokenValidator` like the JWT ones:

| Key | Type | Default | Behavior | When wrong |
|-----|------|---------|----------|-----------|
| `introspection-uri` | string | — | The RFC 7662 endpoint; the token goes in the body (never in access logs) | **Binding-time error**; a wrong URL → first request fails with `introspection endpoint ...` |
| `client-id` | string | — | This resource server's identity as an introspection client | **Binding-time error** |
| `client-secret` | string | — | Empty = `none`, client_id only | Wrong → first request fails with `rejected client` |
| `client-auth-method` | string | `basic` | `basic` (Basic header) / `post` (body) / `none` | Disagrees with the authorization server → same as above |
| `audiences` | []string | — | The answer's `aud` (string or array) must match one | No match → 401 |
| `subject-claim` / `scope-claim` / `roles-claim` | string | `sub` / `scope` / `roles` | Members mapped to identity and authorities | Wrong names → empty subject / no authorities |
| `cache-ttl` | duration | `0` | Caches positive answers; never negative ones | Set near the access-token TTL → revocations lag by up to cache-ttl |
| `timeout` | duration | `3s` | Per-introspection timeout | — |
| `tls.*` | — | off | TLS for calls to the introspection endpoint | Private CA without it → first request fails |

One validation: `POST introspection-uri` (token + `token_type_hint=access_token`) → non-200 or
undecodable → error; `active=false` → error; with `audiences` set the `aud` must match; `sub` /
`scope` / `roles` map onto the `Authentication`. Nothing is cached by default, so a revocation
takes effect on the authorization server's word.

---

## 4. Verification and drills

```bash
bash examples/basic/wiring_test.go/check.sh     # asserts: the 401/200 paths, three sources, the alg-confusion refusal, key rotation
cd examples/basic/wiring_test.go && go test ./  # the wiring check
```

Drills:

- **Key rotation**: covered by the examples/basic/wiring_test.go — once the stand-in IdP swaps its key, the new token
  passes on its first request and the old key's token is rejected. Note the reload throttle is
  1s when you try it yourself: wait a second after the swap.
- **IdP outage**: point `jwk-set-uri` at an endpoint that answers 500; the cached keys keep
  working and the log carries `JWKS reload failed, serving cached keys`.
- **Same-process IdP**: a `jwk-set-uri` pointing back at this process's `/jwks` does not deadlock
  (lazy); an `issuer-uri` pointing back does, because the discovery document is read at startup —
  the price of making discovery fail-fast.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup: `no verification key source configured` | The entry has no key | Add `issuer-uri` / `jwk-set-uri` / `public-key(-file)` / `secret` |
| Startup: `multiple verification key sources configured` | e.g. `secret` + `issuer-uri` | Keep one |
| Startup: `issuer ... publishes no discovery document` | Issuer down / wrong URL / TLS | Fix `issuer-uri`; private CA → `tls.ca-file`; check `jwks-timeout` |
| Startup: `discovery document for ... advertises issuer ...` | issuer-uri and document disagree | Follow the document's `issuer` |
| Startup: `algorithm ... is not compatible` | Pin contradicts the key source family | Align `algorithm` with the source |
| First request: `fetch JWKS ...` | `jwk-set-uri` unreachable | Check the endpoint; is the IdP up |
| Every request 401 | issuer/audience/algorithm mismatch or wrong key | Compare `iss` vs `issuer-uri`, `aud` vs `audiences`, the signing key |
| All authorities 403 after a token format change | authority claim renamed | Compare `scope-claim`/`roles-claim` |
| Tokens for a freshly rotated key are 401 | Inside the 1s throttle window | Retry after 1s; confirm the new key is published |
| No validator bean at all | Misspelled prefix / empty table | Keys must sit under `spring.security.oauth2.resourceserver.jwt.<name>.*` |

---

## 6. Design scorecard

| Metric | Value |
|--------|-------|
| Config keys | 13 + `tls.*` |
| Required | Exactly 1 key source per entry |
| External dependencies for the quickstart | 0 (in-process stand-in IdP) |
| Gotchas | 3 (leeway defaults to 0, the 1s reload throttle, same-process issuer-uri) |

Decisions (settled, not suspects):

- **One implementation**: `starter-security-jwt` and `starter-oauth2-resource-server` merge into
  this starter; "just a shared secret" is the `secret` source.
- **No `required` in the validator config**: it is a middleware parameter, so sibling starters
  cannot disagree on it.
- **Discovery eager, keys lazy**: fail-fast is reserved for what startup can know (a wrong
  setting); remote availability stays out of the startup path.
- **The discovery document's issuer is checked strictly**: OIDC requires it and Spring enforces it.

Registered gaps (open):

- No observability on authentication failures: the 401 path has no counter/log, so the security
  posture is invisible in metrics. Wait for a unified inbound security emission point; do not
  build instruments in this starter.
- No Ed25519/OKP JWK and no curves beyond P-256/384/521; extend `jwk.publicKey` when needed.
