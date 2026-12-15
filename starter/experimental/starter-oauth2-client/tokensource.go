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
package StarterOAuth2Client

import (
	"net/http"
	"sync/atomic"
	"time"

	"go-spring.org/stdlib/errutil"
	"golang.org/x/oauth2"
)

// errPublicClient is what every app-identity operation returns for a public
// client: a registration without a secret has no credentials to spend on the
// client_credentials grant.
var errPublicClient = errutil.Explain(nil, "oauth2-client: a public client (no client-secret) has no client-credentials token source")

// TokenSource wraps an oauth2.TokenSource and records the most recently minted
// token so callers can observe the current bearer token, its validity, and its
// expiry without forcing a fetch. It satisfies oauth2.TokenSource, so it drops
// into anything expecting one.
type TokenSource struct {
	src  oauth2.TokenSource
	last atomic.Pointer[oauth2.Token]
}

// Token returns a valid token, fetching or refreshing it as needed, and caches
// the result for later observation via Peek/Valid/Expiry.
func (t *TokenSource) Token() (*oauth2.Token, error) {
	tok, err := t.src.Token()
	if err == nil {
		t.last.Store(tok)
	}
	return tok, err
}

// Peek returns the most recently observed token without triggering a fetch, or
// nil if Token has not yet been called.
func (t *TokenSource) Peek() *oauth2.Token {
	return t.last.Load()
}

// Valid reports whether a token has been fetched and is not expired. It does not
// trigger a fetch.
func (t *TokenSource) Valid() bool {
	tok := t.last.Load()
	return tok != nil && tok.Valid()
}

// Expiry returns the expiry of the most recently observed token, or the zero
// time if none has been fetched.
func (t *TokenSource) Expiry() time.Time {
	if tok := t.last.Load(); tok != nil {
		return tok.Expiry
	}
	return time.Time{}
}

// publicRoundTripper is the transport a public client hands out: it refuses
// every request rather than send it without the credentials it does not have.
type publicRoundTripper struct{}

func (publicRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errPublicClient
}
