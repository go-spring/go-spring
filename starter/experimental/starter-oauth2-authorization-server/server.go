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
	"crypto/subtle"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/httputil"
)

// AuthServer is the OAuth2 authorization server. It is a Contributor-form
// bean: it owns no listener. The application mounts Handler() onto the HTTP
// server it already runs (typically under an /oauth2 prefix via
// http.StripPrefix). Tokens it issues verify against
// starter-oauth2-resourceserver sharing the same key material or discovering
// /jwks through /.well-known/oauth-authorization-server.
//
// All extension points are injected through the container:
//   - [ClientRegistry] (default: static [ConfigClientRegistry] from config)
//   - [AuthorizationStore] (default: in-memory [MemoryStore])
//   - [ResourceOwnerAuthenticator] (optional; nil disables /authorize)
//   - [TokenCustomizer] (optional; nil leaves the standard claims as-is)
type AuthServer struct {
	cfg        Config
	signer     *signer
	clients    ClientRegistry
	store      AuthorizationStore
	owner      ResourceOwnerAuthenticator
	customizer TokenCustomizer
}

// NewAuthServer builds the authorization server, failing fast on an ambiguous
// or unparsable signing key or missing required collaborators.
func NewAuthServer(
	ctx *gs.ContextProvider,
	c Config,
	clients ClientRegistry,
	store AuthorizationStore,
	owner ResourceOwnerAuthenticator,
	customizer TokenCustomizer,
) (*AuthServer, error) {
	if clients == nil {
		return nil, errutil.Explain(nil, "oauth2-authorization-server: ClientRegistry is required")
	}
	if store == nil {
		return nil, errutil.Explain(nil, "oauth2-authorization-server: AuthorizationStore is required")
	}
	sgn, err := newSigner(c)
	if err != nil {
		log.Error(ctx.Context, log.TagAppDef, err, "create signer failed")
		return nil, err
	}
	log.Info(ctx.Context, log.TagAppDef, "create oauth2 authorization server success",
		log.String("issuer", c.Issuer),
		log.String("access_token_ttl", c.AccessTokenTTL.String()),
		log.String("refresh_token_ttl", c.RefreshTokenTTL.String()))
	return &AuthServer{
		cfg:        c,
		signer:     sgn,
		clients:    clients,
		store:      store,
		owner:      owner,
		customizer: customizer,
	}, nil
}

// Handler returns a mux serving the OAuth2 authorization server endpoints:
//   - /.well-known/oauth-authorization-server (RFC 8414 metadata, when issuer is set)
//   - /authorize                              (RFC 6749 §4.1 + RFC 7636 PKCE)
//   - /token                                  (authorization_code, client_credentials, refresh_token)
//   - /jwks                                   (RFC 7517 JWK Set)
//   - /introspect                             (RFC 7662 token introspection)
//   - /revoke                                 (RFC 7009 token revocation)
//
// Mount it where the application likes — commonly under an /oauth2 prefix via
// http.StripPrefix("/oauth2", as.Handler()), with issuer set to the matching
// base URL (e.g. "https://auth.examples/basic/wiring_test.go.com/oauth2").
func (s *AuthServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server", s.handleMetadata)
	mux.HandleFunc("/authorize", s.handleAuthorize)
	mux.HandleFunc("/token", s.handleToken)
	mux.HandleFunc("/jwks", s.handleJWKS)
	mux.HandleFunc("/introspect", s.handleIntrospect)
	mux.HandleFunc("/revoke", s.handleRevoke)
	return mux
}

// handleMetadata publishes the RFC 8414 authorization server metadata document
// derived from Config.Issuer so both starter-oauth2-client and
// starter-oauth2-resourceserver can discover this server automatically.
func (s *AuthServer) handleMetadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	issuer := strings.TrimSuffix(s.cfg.Issuer, "/")
	if issuer == "" {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                issuer + "/authorize",
		"token_endpoint":                        issuer + "/token",
		"jwks_uri":                              issuer + "/jwks",
		"introspection_endpoint":                issuer + "/introspect",
		"revocation_endpoint":                   issuer + "/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{grantAuthCode, grantClientCreds, grantRefresh},
		"code_challenge_methods_supported":      []string{methodS256, methodPlain},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post", "none"},
	})
}

// handleJWKS publishes the verification key set. For an HMAC signing key the
// set is empty (there is no public key to publish); resource servers share the
// secret out of band instead.
func (s *AuthServer) handleJWKS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(s.signer.jwks)
}

// handleAuthorize implements the authorization endpoint of the
// authorization_code grant. It validates the client and redirect_uri, enforces
// PKCE for public clients, authenticates the resource owner via the injected
// [ResourceOwnerAuthenticator], and redirects back with a single-use code.
func (s *AuthServer) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clientID := q.Get("client_id")
	redirectURI := q.Get("redirect_uri")

	client, ok, err := s.clients.FindByID(r.Context(), clientID)
	if err != nil {
		http.Error(w, "client lookup failed", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "unknown client_id", http.StatusBadRequest)
		return
	}
	// The redirect_uri must be validated against the allow-list before it is
	// used as a redirect target, otherwise it becomes an open redirect.
	if !slices.Contains(client.RedirectURIs, redirectURI) {
		http.Error(w, "redirect_uri not registered for client", http.StatusBadRequest)
		return
	}
	if !client.grantAllowed(grantAuthCode) {
		redirectError(w, r, redirectURI, "unauthorized_client", q.Get("state"))
		return
	}
	if q.Get("response_type") != "code" {
		redirectError(w, r, redirectURI, "unsupported_response_type", q.Get("state"))
		return
	}

	challenge := q.Get("code_challenge")
	method := q.Get("code_challenge_method")
	if challenge == "" && client.Public {
		redirectError(w, r, redirectURI, "invalid_request", q.Get("state"))
		return
	}
	if challenge != "" && method != "" && method != methodPlain && method != methodS256 {
		redirectError(w, r, redirectURI, "invalid_request", q.Get("state"))
		return
	}

	scopes, err := grantedScopes(q.Get("scope"), client)
	if err != nil {
		redirectError(w, r, redirectURI, "invalid_scope", q.Get("state"))
		return
	}

	if s.owner == nil {
		http.Error(w, "authorization_code flow not enabled (no ResourceOwnerAuthenticator)", http.StatusServiceUnavailable)
		return
	}
	subject, authorities, ok := s.owner.Authenticate(r)
	if !ok {
		http.Error(w, "resource owner not authenticated", http.StatusUnauthorized)
		return
	}

	code := opaqueToken()
	if err := s.store.SaveCode(r.Context(), code, AuthorizationCode{
		ClientID:    clientID,
		RedirectURI: redirectURI,
		Scopes:      scopes,
		Subject:     subject,
		Authorities: authorities,
		Challenge:   challenge,
		Method:      method,
		ExpiresAt:   now().Add(s.cfg.CodeTTL),
	}); err != nil {
		redirectError(w, r, redirectURI, "server_error", q.Get("state"))
		return
	}

	u, _ := url.Parse(redirectURI)
	rq := u.Query()
	rq.Set("code", code)
	if state := q.Get("state"); state != "" {
		rq.Set("state", state)
	}
	u.RawQuery = rq.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// handleToken implements the token endpoint for all three supported grants.
func (s *AuthServer) handleToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		tokenError(w, http.StatusMethodNotAllowed, "invalid_request", "POST required")
		return
	}
	if err := r.ParseForm(); err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request", "malformed form")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case grantAuthCode:
		s.tokenAuthCode(w, r)
	case grantClientCreds:
		s.tokenClientCredentials(w, r)
	case grantRefresh:
		s.tokenRefresh(w, r)
	default:
		tokenError(w, http.StatusBadRequest, "unsupported_grant_type", "unknown grant_type")
	}
}

// tokenAuthCode redeems an authorization code, enforcing client identity,
// redirect_uri equality, and the PKCE verifier.
func (s *AuthServer) tokenAuthCode(w http.ResponseWriter, r *http.Request) {
	client, ok := s.authenticateClient(w, r, true)
	if !ok {
		return
	}
	if !client.grantAllowed(grantAuthCode) {
		tokenError(w, http.StatusBadRequest, "unauthorized_client", "grant not allowed for client")
		return
	}

	rec, found, err := s.store.ConsumeCode(r.Context(), r.PostForm.Get("code"))
	if err != nil {
		tokenError(w, http.StatusInternalServerError, "server_error", "failed to redeem code")
		return
	}
	if !found {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "code invalid or expired")
		return
	}
	if rec.ClientID != client.ID || rec.RedirectURI != r.PostForm.Get("redirect_uri") {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "code does not match client/redirect_uri")
		return
	}
	// PKCE: required whenever a challenge was captured at /authorize (always
	// the case for public clients).
	if rec.Challenge != "" && !verifyPKCE(r.PostForm.Get("code_verifier"), rec.Challenge, rec.Method) {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
		return
	}

	s.issueTokens(w, r, grantAuthCode, client, rec.Subject, rec.Scopes, rec.Authorities, true)
}

// tokenClientCredentials issues an access token to a confidential client acting
// on its own behalf (no resource owner, so no refresh token).
func (s *AuthServer) tokenClientCredentials(w http.ResponseWriter, r *http.Request) {
	client, ok := s.authenticateClient(w, r, false)
	if !ok {
		return
	}
	if !client.grantAllowed(grantClientCreds) {
		tokenError(w, http.StatusBadRequest, "unauthorized_client", "grant not allowed for client")
		return
	}
	scopes, err := grantedScopes(r.PostForm.Get("scope"), client)
	if err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_scope", "requested scope not allowed")
		return
	}
	// The client is its own principal; scopes double as authorities.
	s.issueTokens(w, r, grantClientCreds, client, client.ID, scopes, scopes, false)
}

// tokenRefresh rotates a refresh token and mints a fresh access token.
func (s *AuthServer) tokenRefresh(w http.ResponseWriter, r *http.Request) {
	client, ok := s.authenticateClient(w, r, true)
	if !ok {
		return
	}
	if !client.grantAllowed(grantRefresh) {
		tokenError(w, http.StatusBadRequest, "unauthorized_client", "grant not allowed for client")
		return
	}
	rec, found, err := s.store.ConsumeRefresh(r.Context(), r.PostForm.Get("refresh_token"))
	if err != nil {
		tokenError(w, http.StatusInternalServerError, "server_error", "failed to redeem refresh_token")
		return
	}
	if !found || rec.ClientID != client.ID {
		tokenError(w, http.StatusBadRequest, "invalid_grant", "refresh_token invalid or expired")
		return
	}
	// A refresh may request a narrower scope; absent, the original set is kept.
	scopes := rec.Scopes
	if req := r.PostForm.Get("scope"); req != "" {
		narrowed, err := narrowScopes(req, rec.Scopes)
		if err != nil {
			tokenError(w, http.StatusBadRequest, "invalid_scope", "scope exceeds original grant")
			return
		}
		scopes = narrowed
	}
	s.issueTokens(w, r, grantRefresh, client, rec.Subject, scopes, rec.Authorities, true)
}

// handleIntrospect implements RFC 7662 token introspection. Only confidential
// clients (resource servers / backend services) may query the endpoint. Invalid,
// expired, or revoked tokens all yield 200 {"active":false} per RFC 7662 §2.2.
func (s *AuthServer) handleIntrospect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		tokenError(w, http.StatusMethodNotAllowed, "invalid_request", "POST required")
		return
	}
	if err := r.ParseForm(); err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request", "malformed form")
		return
	}
	if _, ok := s.authenticateClient(w, r, false); !ok {
		return
	}
	tok := r.PostForm.Get("token")
	if tok == "" {
		writeJSON(w, http.StatusOK, map[string]any{"active": false})
		return
	}
	hint := r.PostForm.Get("token_type_hint")
	checkRefreshFirst := hint == "refresh_token"

	var (
		resp map[string]any
		err  error
	)
	if checkRefreshFirst {
		resp, err = s.introspectRefresh(r, tok)
		if err == nil && resp == nil {
			resp, err = s.introspectAccess(r, tok)
		}
	} else {
		resp, err = s.introspectAccess(r, tok)
		if err == nil && resp == nil {
			resp, err = s.introspectRefresh(r, tok)
		}
	}
	if err != nil {
		tokenError(w, http.StatusInternalServerError, "server_error", "introspection failed")
		return
	}
	if resp == nil {
		writeJSON(w, http.StatusOK, map[string]any{"active": false})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *AuthServer) introspectAccess(r *http.Request, raw string) (map[string]any, error) {
	claims, err := s.signer.verify(raw)
	if err != nil {
		return nil, nil
	}
	if jti, _ := claims["jti"].(string); jti != "" {
		revoked, err := s.store.IsAccessRevoked(r.Context(), jti)
		if err != nil {
			return nil, err
		}
		if revoked {
			return nil, nil
		}
	}
	out := map[string]any{
		"active":     true,
		"token_type": "Bearer",
	}
	for _, k := range []string{"sub", "client_id", "scope", "roles", "iss", "aud", "exp", "iat", "nbf", "jti"} {
		if v, ok := claims[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (s *AuthServer) introspectRefresh(r *http.Request, raw string) (map[string]any, error) {
	rec, ok, err := s.store.LookupRefresh(r.Context(), raw)
	if err != nil || !ok {
		return nil, err
	}
	out := map[string]any{
		"active":     true,
		"token_type": "refresh_token",
		"sub":        rec.Subject,
		"client_id":  rec.ClientID,
		"exp":        rec.ExpiresAt.Unix(),
	}
	if len(rec.Scopes) > 0 {
		out["scope"] = strings.Join(rec.Scopes, " ")
	}
	return out, nil
}

// handleRevoke implements RFC 7009 token revocation. Both confidential and
// public clients may revoke tokens issued to themselves; revoking an unknown,
// already-revoked, or foreign token still yields 200 OK per RFC 7009 §2.2 so
// the endpoint never leaks token validity.
func (s *AuthServer) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		tokenError(w, http.StatusMethodNotAllowed, "invalid_request", "POST required")
		return
	}
	if err := r.ParseForm(); err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request", "malformed form")
		return
	}
	client, ok := s.authenticateClient(w, r, true)
	if !ok {
		return
	}
	tok := r.PostForm.Get("token")
	if tok == "" {
		tokenError(w, http.StatusBadRequest, "invalid_request", "missing token")
		return
	}

	// Revoke refresh token if it exists and belongs to this client.
	rec, found, err := s.store.LookupRefresh(r.Context(), tok)
	if err != nil {
		tokenError(w, http.StatusInternalServerError, "server_error", "revocation failed")
		return
	}
	if found {
		if rec.ClientID == client.ID {
			if err := s.store.DeleteRefresh(r.Context(), tok); err != nil {
				tokenError(w, http.StatusInternalServerError, "server_error", "revocation failed")
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		return
	}

	// Otherwise, if it is a live access token issued to this client, record
	// its jti as revoked until its expiry so /introspect rejects it.
	if claims, err := s.signer.verify(tok); err == nil {
		if cid, _ := claims["client_id"].(string); cid == client.ID {
			if jti, _ := claims["jti"].(string); jti != "" {
				exp := now().Add(s.cfg.AccessTokenTTL)
				if nd, err := claims.GetExpirationTime(); err == nil && nd != nil {
					exp = nd.Time
				}
				if err := s.store.RevokeAccess(r.Context(), jti, exp); err != nil {
					tokenError(w, http.StatusInternalServerError, "server_error", "revocation failed")
					return
				}
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

// issueTokens signs an access token (passing it through the optional
// [TokenCustomizer]) and, when withRefresh is set, mints a refresh token, then
// writes the standard token response.
func (s *AuthServer) issueTokens(
	w http.ResponseWriter,
	r *http.Request,
	grantType string,
	client RegisteredClient,
	subject string,
	scopes, authorities []string,
	withRefresh bool,
) {
	iat := now()
	exp := iat.Add(s.cfg.AccessTokenTTL)
	claims := jwt.MapClaims{
		"sub":       subject,
		"client_id": client.ID,
		"iat":       iat.Unix(),
		"exp":       exp.Unix(),
		"jti":       opaqueToken(),
	}
	if s.cfg.Issuer != "" {
		claims["iss"] = s.cfg.Issuer
	}
	if len(scopes) > 0 {
		claims["scope"] = strings.Join(scopes, " ")
	}
	// Carry any extra authorities (roles) not already expressed as scopes.
	if roles := extra(authorities, scopes); len(roles) > 0 {
		claims["roles"] = roles
	}

	if s.customizer != nil {
		tc := &TokenContext{
			GrantType:   grantType,
			Client:      client,
			Subject:     subject,
			Scopes:      slices.Clone(scopes),
			Authorities: slices.Clone(authorities),
		}
		if err := s.customizer.Customize(r.Context(), tc, claims); err != nil {
			tokenError(w, http.StatusInternalServerError, "server_error", "token customization failed")
			return
		}
	}

	access, err := s.signer.sign(claims)
	if err != nil {
		tokenError(w, http.StatusInternalServerError, "server_error", "failed to sign token")
		return
	}

	resp := tokenResponse{
		AccessToken: access,
		TokenType:   "Bearer",
		ExpiresIn:   int64(s.cfg.AccessTokenTTL.Seconds()),
		Scope:       strings.Join(scopes, " "),
	}
	if withRefresh {
		rt := opaqueToken()
		if err := s.store.SaveRefresh(r.Context(), rt, RefreshToken{
			ClientID:    client.ID,
			Subject:     subject,
			Scopes:      scopes,
			Authorities: authorities,
			ExpiresAt:   now().Add(s.cfg.RefreshTokenTTL),
		}); err != nil {
			tokenError(w, http.StatusInternalServerError, "server_error", "failed to save refresh_token")
			return
		}
		resp.RefreshToken = rt
	}
	writeJSON(w, http.StatusOK, resp)
}

// authenticateClient looks up and authenticates the calling client. When
// allowPublic is false, public clients are rejected with 401 invalid_client.
func (s *AuthServer) authenticateClient(w http.ResponseWriter, r *http.Request, allowPublic bool) (RegisteredClient, bool) {
	clientID, secret, _ := clientCredentials(r)
	client, ok, err := s.clients.FindByID(r.Context(), clientID)
	if err != nil {
		tokenError(w, http.StatusInternalServerError, "server_error", "client lookup failed")
		return RegisteredClient{}, false
	}
	if !ok || (!allowPublic && client.Public) || !clientAuthenticated(client, secret) {
		tokenError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		return RegisteredClient{}, false
	}
	return client, true
}

// clientAuthenticated verifies the presented secret for a client. A public
// client authenticates by identity alone (it has no secret); a confidential
// client's secret is compared in constant time.
func clientAuthenticated(client RegisteredClient, secret string) bool {
	if client.Public {
		return true
	}
	if client.Secret == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(client.Secret), []byte(secret)) == 1
}

// grant types accepted at the token endpoint.
const (
	grantAuthCode    = "authorization_code"
	grantClientCreds = "client_credentials"
	grantRefresh     = "refresh_token"
)

// clientCredentials extracts the client_id/secret from HTTP Basic auth, falling
// back to the form body (client_id / client_secret) for public clients and
// bodies that carry them inline.
func clientCredentials(r *http.Request) (id, secret string, ok bool) {
	if id, secret, ok = r.BasicAuth(); ok {
		return id, secret, true
	}
	return r.PostForm.Get("client_id"), r.PostForm.Get("client_secret"), false
}

// grantedScopes parses a space-delimited scope request and rejects any scope
// outside the client's allow-list. An empty allow-list imposes no restriction.
func grantedScopes(req string, client RegisteredClient) ([]string, error) {
	scopes := strings.Fields(req)
	if len(client.Scopes) == 0 {
		return scopes, nil
	}
	for _, s := range scopes {
		if !slices.Contains(client.Scopes, s) {
			return nil, errBadScope
		}
	}
	return scopes, nil
}

// narrowScopes ensures every requested scope is within the original grant.
func narrowScopes(req string, original []string) ([]string, error) {
	scopes := strings.Fields(req)
	for _, s := range scopes {
		if !slices.Contains(original, s) {
			return nil, errBadScope
		}
	}
	return scopes, nil
}

// extra returns the authorities not already present in scopes, so a role that
// is not also a scope is still carried on the token.
func extra(authorities, scopes []string) []string {
	var out []string
	for _, a := range authorities {
		if !slices.Contains(scopes, a) {
			out = append(out, a)
		}
	}
	return out
}

// tokenResponse is the RFC 6749 §5.1 successful token response.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

// errBadScope flags a requested scope outside what the client (or the original
// grant) allows.
var errBadScope = &oauthError{code: "invalid_scope"}

type oauthError struct{ code string }

func (e *oauthError) Error() string { return e.code }

// tokenError writes an RFC 6749 §5.2 error response.
func tokenError(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

// redirectError sends the OAuth2 error back to the client's redirect_uri, which
// has already been validated against the allow-list.
func redirectError(w http.ResponseWriter, r *http.Request, redirectURI, code, state string) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		http.Error(w, code, http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set("error", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// writeJSON serializes v as JSON with no-store caching, as token responses must
// not be cached.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	httputil.WriteJSON(w, status, v)
}
