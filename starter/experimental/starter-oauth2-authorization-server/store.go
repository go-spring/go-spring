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
package StarterOAuth2AuthorizationServer

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/stdlib/randutil"
)

// RegisteredClient describes one OAuth2 client known to the authorization
// server. A confidential client authenticates with Secret; a public client
// (Public=true) carries no secret and must use PKCE on authorization_code.
type RegisteredClient struct {
	ID           string
	Secret       string
	Public       bool
	RedirectURIs []string
	Scopes       []string
	GrantTypes   []string
}

// grantAllowed reports whether the client may use the grant; an empty
// allow-list permits all supported grants.
func (c RegisteredClient) grantAllowed(grant string) bool {
	if len(c.GrantTypes) == 0 {
		return true
	}
	return slices.Contains(c.GrantTypes, grant)
}

// ClientRegistry looks up registered OAuth2 clients. The starter provides a
// config-backed default ([ConfigClientRegistry]) under gs.OnMissingBean; an
// application whose clients live in a database contributes its own
// ClientRegistry bean to replace it without changing server code.
type ClientRegistry interface {
	FindByID(ctx context.Context, clientID string) (RegisteredClient, bool, error)
}

// ConfigClientRegistry serves a static set of clients loaded from
// spring.security.oauth2.authorizationserver.clients.
type ConfigClientRegistry struct {
	clients map[string]RegisteredClient
}

// NewConfigClientRegistry returns a static registry over the configured
// clients. Client rules are enforced at binding by [ClientConfig.Validate].
func NewConfigClientRegistry(clients map[string]ClientConfig) (*ConfigClientRegistry, error) {
	out := make(map[string]RegisteredClient, len(clients))
	for id, cfg := range clients {
		out[id] = cfg.registered(id)
	}
	return &ConfigClientRegistry{clients: out}, nil
}

// FindByID returns the client registered under clientID, if any.
func (r *ConfigClientRegistry) FindByID(_ context.Context, clientID string) (RegisteredClient, bool, error) {
	c, ok := r.clients[clientID]
	return c, ok, nil
}

// AuthorizationCode is a pending authorization code captured at /authorize so
// /token can redeem it once. The PKCE challenge is carried across the redirect
// and matched against the verifier the client reveals at redemption.
type AuthorizationCode struct {
	ClientID    string
	RedirectURI string
	Scopes      []string
	Subject     string
	Authorities []string
	Challenge   string
	Method      string
	ExpiresAt   time.Time
}

// RefreshToken backs an issued refresh token: it lets /token mint a fresh
// access token for the same subject and (a subset of) the originally granted
// scopes, and lets /introspect inspect it without consuming it.
type RefreshToken struct {
	ClientID    string
	Subject     string
	Scopes      []string
	Authorities []string
	ExpiresAt   time.Time
}

// AuthorizationStore holds the server's mutable token state: single-use
// authorization codes, rotatable refresh tokens, and revoked access-token JTIs.
// The starter provides an in-memory default ([MemoryStore]) under
// gs.OnMissingBean; a multi-node deployment contributes a shared-store bean
// (Redis, SQL) implementing this interface.
type AuthorizationStore interface {
	SaveCode(ctx context.Context, code string, rec AuthorizationCode) error
	ConsumeCode(ctx context.Context, code string) (AuthorizationCode, bool, error)

	SaveRefresh(ctx context.Context, token string, rec RefreshToken) error
	ConsumeRefresh(ctx context.Context, token string) (RefreshToken, bool, error)
	LookupRefresh(ctx context.Context, token string) (RefreshToken, bool, error)
	DeleteRefresh(ctx context.Context, token string) error

	RevokeAccess(ctx context.Context, jti string, expiresAt time.Time) error
	IsAccessRevoked(ctx context.Context, jti string) (bool, error)
}

// MemoryStore is the default in-memory [AuthorizationStore], suitable for a
// single-node deployment or local development. Expiry is checked lazily on
// read and a cheap sweep runs on write, so it owns no background goroutine
// and needs no destroy hook.
type MemoryStore struct {
	mu      sync.Mutex
	codes   map[string]AuthorizationCode
	refresh map[string]RefreshToken
	revoked map[string]time.Time
}

// NewMemoryStore returns an empty in-memory authorization store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		codes:   map[string]AuthorizationCode{},
		refresh: map[string]RefreshToken{},
		revoked: map[string]time.Time{},
	}
}

// SaveCode stores rec under code.
func (s *MemoryStore) SaveCode(_ context.Context, code string, rec AuthorizationCode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	s.codes[code] = rec
	return nil
}

// ConsumeCode atomically returns and removes a live, unexpired code.
func (s *MemoryStore) ConsumeCode(_ context.Context, code string) (AuthorizationCode, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[code]
	if !ok {
		return AuthorizationCode{}, false, nil
	}
	delete(s.codes, code)
	if now().After(c.ExpiresAt) {
		return AuthorizationCode{}, false, nil
	}
	return c, true, nil
}

// SaveRefresh stores rec under token.
func (s *MemoryStore) SaveRefresh(_ context.Context, token string, rec RefreshToken) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	s.refresh[token] = rec
	return nil
}

// ConsumeRefresh atomically returns and removes a live, unexpired refresh token.
func (s *MemoryStore) ConsumeRefresh(_ context.Context, token string) (RefreshToken, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refresh[token]
	if !ok {
		return RefreshToken{}, false, nil
	}
	delete(s.refresh, token)
	if now().After(r.ExpiresAt) {
		return RefreshToken{}, false, nil
	}
	return r, true, nil
}

// LookupRefresh inspects a live, unexpired refresh token without consuming it.
func (s *MemoryStore) LookupRefresh(_ context.Context, token string) (RefreshToken, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.refresh[token]
	if !ok {
		return RefreshToken{}, false, nil
	}
	if now().After(r.ExpiresAt) {
		delete(s.refresh, token)
		return RefreshToken{}, false, nil
	}
	return r, true, nil
}

// DeleteRefresh removes token if present.
func (s *MemoryStore) DeleteRefresh(_ context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.refresh, token)
	return nil
}

// RevokeAccess marks jti as revoked until expiresAt.
func (s *MemoryStore) RevokeAccess(_ context.Context, jti string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	s.revoked[jti] = expiresAt
	return nil
}

// IsAccessRevoked reports whether jti has been revoked and has not expired.
func (s *MemoryStore) IsAccessRevoked(_ context.Context, jti string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.revoked[jti]
	if !ok {
		return false, nil
	}
	if now().After(exp) {
		delete(s.revoked, jti)
		return false, nil
	}
	return true, nil
}

// sweep drops expired entries; it runs opportunistically on each write so
// abandoned records do not accumulate without a background janitor. The caller
// must hold s.mu.
func (s *MemoryStore) sweep() {
	t := now()
	for k, v := range s.codes {
		if t.After(v.ExpiresAt) {
			delete(s.codes, k)
		}
	}
	for k, v := range s.refresh {
		if t.After(v.ExpiresAt) {
			delete(s.refresh, k)
		}
	}
	for k, exp := range s.revoked {
		if t.After(exp) {
			delete(s.revoked, k)
		}
	}
}

// opaqueToken returns a 32-byte URL-safe random string used as an authorization
// code, refresh token, or JWT jti.
func opaqueToken() string { return randutil.URLSafe(32) }

// ResourceOwnerAuthenticator authenticates the end-user at /authorize and, on
// success, returns the subject to stamp on the token and the authorities to
// grant. It is the optional bean seam through which an application plugs its
// own login / session mechanism: this starter deliberately ships no user
// database. When no bean is registered, /authorize refuses the flow with 503.
type ResourceOwnerAuthenticator interface {
	Authenticate(r *http.Request) (subject string, authorities []string, ok bool)
}

// ResourceOwnerAuthenticatorFunc adapts a plain function to
// [ResourceOwnerAuthenticator], the way [http.HandlerFunc] adapts a function
// to [http.Handler].
type ResourceOwnerAuthenticatorFunc func(r *http.Request) (subject string, authorities []string, ok bool)

// Authenticate implements [ResourceOwnerAuthenticator].
func (f ResourceOwnerAuthenticatorFunc) Authenticate(r *http.Request) (string, []string, bool) {
	return f(r)
}

// TokenContext describes the token about to be signed when [TokenCustomizer]
// runs.
type TokenContext struct {
	GrantType   string
	Client      RegisteredClient
	Subject     string
	Scopes      []string
	Authorities []string
}

// TokenCustomizer is an optional bean seam that modifies an access token's
// claims right before it is signed (for example, adding "aud" or a tenant
// claim). Returning an error aborts token issuance with 500 server_error.
// The server owns "exp" and "jti": changes to them are overwritten before
// signing, since they carry the token lifetime and the revocation key.
type TokenCustomizer interface {
	Customize(ctx context.Context, tc *TokenContext, claims jwt.MapClaims) error
}

// TokenCustomizerFunc adapts a plain function to [TokenCustomizer].
type TokenCustomizerFunc func(ctx context.Context, tc *TokenContext, claims jwt.MapClaims) error

// Customize implements [TokenCustomizer].
func (f TokenCustomizerFunc) Customize(ctx context.Context, tc *TokenContext, claims jwt.MapClaims) error {
	return f(ctx, tc, claims)
}

var (
	_ ClientRegistry     = (*ConfigClientRegistry)(nil)
	_ AuthorizationStore = (*MemoryStore)(nil)
)
