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
	"testing"

	"go-spring.org/stdlib/testing/assert"
	"golang.org/x/oauth2"
)

func TestProviderConfig_Validate(t *testing.T) {
	assert.Error(t, (ProviderConfig{}).Validate()).Matches("one of issuer-uri or token-uri")
	assert.Error(t, (ProviderConfig{TokenURI: "https://t"}).Validate()).Nil()
	assert.Error(t, (ProviderConfig{IssuerURI: "https://i"}).Validate()).Nil()
}

// TestRegistration_AuthStyle pins the client-auth-method mapping, in
// particular the rule that a registration without a secret never sends one.
func TestRegistration_AuthStyle(t *testing.T) {
	cases := []struct {
		method, secret string
		want           oauth2.AuthStyle
	}{
		{"", "s", oauth2.AuthStyleAutoDetect},
		{"auto", "s", oauth2.AuthStyleAutoDetect},
		{"basic", "s", oauth2.AuthStyleInHeader},
		{"post", "s", oauth2.AuthStyleInParams},
		{"none", "s", oauth2.AuthStyleInParams},
		{"", "", oauth2.AuthStyleInParams},
		{"basic", "", oauth2.AuthStyleInParams}, // a public client has no secret to put in the header
	}
	for _, tc := range cases {
		got := (RegistrationConfig{ClientAuthMethod: tc.method, ClientSecret: tc.secret}).authStyle()
		assert.That(t, got).Equal(tc.want)
	}
}
