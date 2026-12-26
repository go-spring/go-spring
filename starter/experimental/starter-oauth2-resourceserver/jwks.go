/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterOAuth2ResourceServer

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// minJWKSReload bounds how often the cache goes back to the issuer. It applies
// to every fetch — refresh, unknown-kid reload and the very first load alike —
// so a token carrying an attacker-chosen "kid" (or an issuer that is down)
// costs at most one request per second, not one per rejected token.
const minJWKSReload = time.Second

// httpClient builds the client used for the discovery and JWKS fetches,
// applying the entry's TLS settings when they are enabled.
func (c Config) httpClient() (*http.Client, error) {
	tlsCfg, err := c.TLS.BuildClient()
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-resourceserver: tls")
	}
	client := &http.Client{Timeout: c.JWKSTimeout}
	if tlsCfg != nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = tlsCfg
		client.Transport = tr
	}
	return client, nil
}

// discoverJWKSURI resolves the JWKS endpoint of an issuer from its metadata
// document: the OIDC discovery document first, then the RFC 8414 authorization
// server metadata document. Per OIDC, the document's "issuer" must equal the
// issuer identifier that was asked for — a mismatch means the issuer-uri points
// at the wrong party, so it fails construction rather than trusting whatever
// keys the document advertises.
func discoverJWKSURI(c Config, client *http.Client) (string, error) {
	const prefix = "oauth2-resourceserver: "
	issuer := strings.TrimSuffix(c.IssuerURI, "/")
	doc, err := fetchMetadata(issuer+"/.well-known/openid-configuration", client)
	if err != nil {
		// A plain OAuth2 authorization server (no OIDC) publishes its metadata
		// under the RFC 8414 path instead.
		doc, err = fetchMetadata(issuer+"/.well-known/oauth-authorization-server", client)
		if err != nil {
			return "", errutil.Explain(err, prefix+"issuer %s publishes no discovery document", issuer)
		}
	}
	if got := strings.TrimSuffix(doc.issuer, "/"); got != issuer {
		return "", errutil.Explain(nil, prefix+"discovery document for %s advertises issuer %q", issuer, doc.issuer)
	}
	return doc.jwksURI, nil
}

type issuerMetadata struct {
	issuer  string
	jwksURI string
}

func fetchMetadata(url string, client *http.Client) (issuerMetadata, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return issuerMetadata{}, errutil.Explain(err, "oauth2-resourceserver: build discovery request")
	}
	resp, err := client.Do(req)
	if err != nil {
		return issuerMetadata{}, errutil.Explain(err, "oauth2-resourceserver: fetch discovery document %s", url)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return issuerMetadata{}, errutil.Explain(nil, "oauth2-resourceserver: fetch discovery document %s: status %d", url, resp.StatusCode)
	}
	var doc struct {
		Issuer  string `json:"issuer"`
		JWKSURI string `json:"jwks_uri"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return issuerMetadata{}, errutil.Explain(err, "oauth2-resourceserver: decode discovery document %s", url)
	}
	if doc.JWKSURI == "" {
		return issuerMetadata{}, errutil.Explain(nil, "oauth2-resourceserver: discovery document %s has no jwks_uri", url)
	}
	return issuerMetadata{issuer: doc.Issuer, jwksURI: doc.JWKSURI}, nil
}

// jwksCache holds the verification keys published at a JWKS endpoint, keyed by
// "kid". Nothing is fetched at construction: the first load happens when the
// first token needs a key, so an entry whose issuer lives in this same process
// (a starter-oauth2-authorization-server mounted next to it) does not deadlock
// at startup against a listener that is not serving yet. Afterwards the cache
// reloads when the refresh interval elapses or when a token presents an unknown
// "kid" — the latter absorbs key rotation without waiting for the interval.
type jwksCache struct {
	url     string
	refresh time.Duration
	client  *http.Client

	mu        sync.Mutex
	keys      map[string]any
	fetched   time.Time // last successful fetch
	attempted time.Time // last fetch attempt, successful or not
}

func newJWKSCache(url string, refresh time.Duration, client *http.Client) *jwksCache {
	return &jwksCache{url: url, refresh: refresh, client: client}
}

// key returns the verification key for kid, fetching the key set first when it
// has never been loaded, is stale, or does not contain the kid.
func (c *jwksCache) key(ctx context.Context, kid string) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if c.needsReload(now, kid) {
		c.attempted = now
		if err := c.reload(); err != nil {
			if c.keys == nil {
				return nil, err
			}
			// Serve the cached keys across a failed refresh, but say so: a
			// long-lived refresh failure silently keeps rotated-out keys valid.
			log.Warn(ctx, log.TagAppDef, "oauth2-resourceserver: JWKS reload failed, serving cached keys",
				log.String("url", c.url), log.Err(err))
		}
	}
	k, ok := c.keys[kid]
	if !ok {
		return nil, errutil.Explain(nil, "oauth2-resourceserver: no JWKS key for kid %q", kid)
	}
	return k, nil
}

// needsReload reports whether the cache must go back to the endpoint before
// answering for kid. The caller must hold c.mu.
func (c *jwksCache) needsReload(now time.Time, kid string) bool {
	if !c.attempted.IsZero() && now.Sub(c.attempted) < minJWKSReload {
		return false // throttled: whatever the cache holds is what this call gets
	}
	if c.keys == nil || now.Sub(c.fetched) >= c.refresh {
		return true
	}
	_, known := c.keys[kid]
	return !known
}

// reload fetches the JWKS document and replaces the cached key set. The caller
// must hold c.mu.
func (c *jwksCache) reload() error {
	req, err := http.NewRequest(http.MethodGet, c.url, nil)
	if err != nil {
		return errutil.Explain(err, "oauth2-resourceserver: build JWKS request")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return errutil.Explain(err, "oauth2-resourceserver: fetch JWKS %s", c.url)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errutil.Explain(nil, "oauth2-resourceserver: fetch JWKS %s: status %d", c.url, resp.StatusCode)
	}

	var doc struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return errutil.Explain(err, "oauth2-resourceserver: decode JWKS %s", c.url)
	}

	keys := make(map[string]any, len(doc.Keys))
	for _, k := range doc.Keys {
		pub, err := k.publicKey()
		if err != nil {
			continue // skip keys we cannot parse (unsupported kty/curve)
		}
		keys[k.Kid] = pub
	}
	if len(keys) == 0 {
		return errutil.Explain(nil, "oauth2-resourceserver: JWKS %s contains no usable key", c.url)
	}

	c.keys = keys
	c.fetched = time.Now()
	return nil
}

// jwk is a single JSON Web Key. Only the RSA and EC members needed to
// reconstruct a public key are modeled.
type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	// RSA
	N string `json:"n"`
	E string `json:"e"`
	// EC
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// publicKey reconstructs a crypto public key from the JWK, supporting RSA and
// the P-256/384/521 EC curves.
func (k jwk) publicKey() (any, error) {
	switch k.Kty {
	case "RSA":
		return k.rsaKey()
	case "EC":
		return k.ecKey()
	default:
		return nil, errutil.Explain(nil, "oauth2-resourceserver: unsupported JWK kty %q", k.Kty)
	}
}

func (k jwk) rsaKey() (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-resourceserver: decode RSA modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-resourceserver: decode RSA exponent")
	}
	// Left-pad the exponent to 8 bytes so it can be read as a uint64.
	padded := make([]byte, 8)
	copy(padded[8-len(eBytes):], eBytes)
	e := binary.BigEndian.Uint64(padded)
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(e),
	}, nil
}

func (k jwk) ecKey() (*ecdsa.PublicKey, error) {
	var curve elliptic.Curve
	switch k.Crv {
	case "P-256":
		curve = elliptic.P256()
	case "P-384":
		curve = elliptic.P384()
	case "P-521":
		curve = elliptic.P521()
	default:
		return nil, errutil.Explain(nil, "oauth2-resourceserver: unsupported EC curve %q", k.Crv)
	}
	xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-resourceserver: decode EC x")
	}
	yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
	if err != nil {
		return nil, errutil.Explain(err, "oauth2-resourceserver: decode EC y")
	}
	return &ecdsa.PublicKey{
		Curve: curve,
		X:     new(big.Int).SetBytes(xBytes),
		Y:     new(big.Int).SetBytes(yBytes),
	}, nil
}
