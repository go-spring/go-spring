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
	"testing"

	"go-spring.org/spring/gs"
)

// TestEntryRegistersBothBeans pins what one entry becomes: the *http.Client and
// the *TokenSource under the entry's own name. Constructing them is lazy — no
// token endpoint is dialed until the first request.
func TestEntryRegistersBothBeans(t *testing.T) {
	gs.Web(false).Configure(func(app gs.App) {
		app.Property("spring.oauth2.client.downstream.client-id", "demo-client")
		app.Property("spring.oauth2.client.downstream.client-secret", "demo-secret")
		app.Property("spring.oauth2.client.downstream.token-url", "http://127.0.0.1:1/oauth/token")
	}).RunTest(t, func(ts *struct {
		Client *http.Client `autowire:"downstream"`
		Tokens *TokenSource `autowire:"downstream"`
	}) {
		if ts.Client == nil {
			t.Fatal("expected the *http.Client bean under the entry's name")
		}
		if ts.Tokens == nil {
			t.Fatal("expected the *TokenSource bean under the entry's name")
		}
	})
}
