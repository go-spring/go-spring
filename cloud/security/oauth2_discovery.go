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
	"strings"

	"go-spring.org/stdlib/errutil"
)

// OAuth2Metadata is the part of an OAuth2 authorization server's metadata
// document that the oauth2 starters consume. The JSON names are the ones the
// OIDC discovery and RFC 8414 documents define.
type OAuth2Metadata struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	DeviceAuthEndpoint    string `json:"device_authorization_endpoint"`
	UserInfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

// DiscoverOAuth2Metadata fetches the metadata document of issuer — the OIDC
// discovery document first, then the RFC 8414 authorization-server metadata
// document — and verifies that the document's issuer equals the issuer asked
// for. A mismatch means issuer-uri points at the wrong party, so it is an
// error rather than trusting whatever endpoints the document advertises.
//
// issuer may end in "/"; the comparison ignores one trailing slash on either
// side. client carries the entry's timeout and TLS settings.
func DiscoverOAuth2Metadata(issuer string, client *http.Client) (OAuth2Metadata, error) {
	issuer = strings.TrimSuffix(issuer, "/")
	doc, err := fetchOAuth2Metadata(issuer+"/.well-known/openid-configuration", client)
	if err != nil {
		// A plain OAuth2 authorization server (no OIDC) publishes its metadata
		// under the RFC 8414 path instead.
		doc, err = fetchOAuth2Metadata(issuer+"/.well-known/oauth-authorization-server", client)
		if err != nil {
			return OAuth2Metadata{}, errutil.Explain(err, "issuer %s publishes no discovery document", issuer)
		}
	}
	if got := strings.TrimSuffix(doc.Issuer, "/"); got != issuer {
		return OAuth2Metadata{}, errutil.Explain(nil, "discovery document for %s advertises issuer %q", issuer, doc.Issuer)
	}
	return doc, nil
}

func fetchOAuth2Metadata(url string, client *http.Client) (OAuth2Metadata, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return OAuth2Metadata{}, errutil.Explain(err, "build discovery request")
	}
	resp, err := client.Do(req)
	if err != nil {
		return OAuth2Metadata{}, errutil.Explain(err, "fetch discovery document %s", url)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return OAuth2Metadata{}, errutil.Explain(nil, "fetch discovery document %s: status %d", url, resp.StatusCode)
	}
	var doc OAuth2Metadata
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return OAuth2Metadata{}, errutil.Explain(err, "decode discovery document %s", url)
	}
	return doc, nil
}
