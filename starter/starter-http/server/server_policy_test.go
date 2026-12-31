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

package StarterHTTPServer

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go-spring.org/cloud/governance/capability/ratelimit"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/governance/dataplane/inbound/admission"
	serverfault "go-spring.org/cloud/governance/dataplane/inbound/fault"
	"go-spring.org/cloud/traffic"
)

// testProp is the traffic convention these fixtures run under.
var testProp = traffic.NewDefaultPropagator(traffic.DefaultBinding())

// serveServerPolicy drives one request through the inbound filter and reports the
// response plus how often the handler ran. The inbound authority is armed with
// the empty document, so governance never rejects — the tests are about the
// filter's pass-through behavior over the process-wide no-op providers.
func serveServerPolicy(t *testing.T, handler http.HandlerFunc) (*httptest.ResponseRecorder, int) {
	t.Helper()
	handlerRuns := 0
	fact, err := ratelimit.NewFactory([]ratelimit.Provider{ratelimit.NewLocalProvider()})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := admission.NewManager(fact)
	if err != nil {
		t.Fatal(err)
	}
	in, err := inbound.Over("http-server", "http-server::9090", mgr, nil, serverfault.NewManager())
	if err != nil {
		t.Fatal(err)
	}
	mw := serverPolicyWith(in, testProp)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerRuns++
		handler(w, r)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	return rec, handlerRuns
}

func TestServerPolicy_PassThroughRunsHandlerOnce(t *testing.T) {
	rec, handlerRuns := serveServerPolicy(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}
	if handlerRuns != 1 {
		t.Fatalf("handler runs: got %d, want 1", handlerRuns)
	}
}

func TestOperationActionUsesRoutePattern(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		want    string
	}{
		{"path pattern", "/users/{id}", "GET /users/{id}"},
		{"method pattern", "GET /users/{id}", "GET /users/{id}"},
		{"no pattern", "", "GET /users/42"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
			req.Pattern = tt.pattern
			if got := operation(req, testProp).Action; got != tt.want {
				t.Fatalf("operation action = %q, want %q", got, tt.want)
			}
		})
	}
}

// A handler's own 5xx response must survive the filter untouched.
func TestServerPolicy_Handler5xxSurvives(t *testing.T) {
	rec, _ := serveServerPolicy(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("the handler's own response must survive: got %d, want 500", rec.Code)
	}
}

// The wrapper must stay transparent for the interfaces handlers rely on:
// http.ResponseController reaches the original writer through Unwrap, and
// http.Flusher is forwarded.
func TestServerPolicy_StatusWriterStaysTransparent(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}

	if got := sw.Unwrap(); got != http.ResponseWriter(rec) {
		t.Fatalf("Unwrap must return the original writer, got %T", got)
	}
	if _, ok := any(sw).(http.Flusher); !ok {
		t.Fatal("statusWriter must implement http.Flusher")
	}
	sw.WriteHeader(http.StatusTeapot)
	if sw.status != http.StatusTeapot || !sw.written {
		t.Fatalf("WriteHeader should be recorded: status=%d written=%v", sw.status, sw.written)
	}
	// A second WriteHeader must not overwrite the recorded status, matching
	// net/http's own "first header wins" rule.
	sw.WriteHeader(http.StatusOK)
	if sw.status != http.StatusTeapot {
		t.Fatalf("first WriteHeader wins: got %d, want 418", sw.status)
	}
}
