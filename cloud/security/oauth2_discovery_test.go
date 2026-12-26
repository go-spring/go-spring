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

package security

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscoverOAuth2Metadata_OIDC(t *testing.T) {
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                        base + "/",
			"authorization_endpoint":        base + "/authorize",
			"token_endpoint":                base + "/token",
			"device_authorization_endpoint": base + "/device",
			"userinfo_endpoint":             base + "/userinfo",
			"jwks_uri":                      base + "/jwks",
		})
	}))
	t.Cleanup(srv.Close)
	base = srv.URL

	// The trailing slash on the configured issuer is ignored on both sides.
	doc, err := DiscoverOAuth2Metadata(srv.URL+"/", srv.Client())
	require.NoError(t, err)
	assert.Equal(t, base+"/", doc.Issuer)
	assert.Equal(t, base+"/authorize", doc.AuthorizationEndpoint)
	assert.Equal(t, base+"/token", doc.TokenEndpoint)
	assert.Equal(t, base+"/device", doc.DeviceAuthEndpoint)
	assert.Equal(t, base+"/userinfo", doc.UserInfoEndpoint)
	assert.Equal(t, base+"/jwks", doc.JWKSURI)
}

func TestDiscoverOAuth2Metadata_RFC8414Fallback(t *testing.T) {
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/oauth-authorization-server" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":         base,
			"jwks_uri":       base + "/jwks",
			"token_endpoint": base + "/token",
		})
	}))
	t.Cleanup(srv.Close)
	base = srv.URL

	doc, err := DiscoverOAuth2Metadata(srv.URL, srv.Client())
	require.NoError(t, err)
	assert.Equal(t, base+"/jwks", doc.JWKSURI)
	assert.Equal(t, base+"/token", doc.TokenEndpoint)
}

func TestDiscoverOAuth2Metadata_IssuerMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":   "https://someone-else",
			"jwks_uri": "https://someone-else/jwks",
		})
	}))
	t.Cleanup(srv.Close)

	_, err := DiscoverOAuth2Metadata(srv.URL, srv.Client())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "advertises issuer")
}

func TestDiscoverOAuth2Metadata_NoDocument(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)

	_, err := DiscoverOAuth2Metadata(srv.URL, srv.Client())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "publishes no discovery document")
}

func TestDiscoverOAuth2Metadata_BadJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}))
	t.Cleanup(srv.Close)

	_, err := DiscoverOAuth2Metadata(srv.URL, srv.Client())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "publishes no discovery document")
}
