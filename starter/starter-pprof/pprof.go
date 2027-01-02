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

package StarterPProf

import (
	"context"
	"net"
	"net/http"
	"net/http/pprof"

	"go-spring.org/cloud/security"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
)

// Config configures the dedicated pprof HTTP server. pprof endpoints expose
// sensitive runtime internals (goroutine stacks, heap, CPU profiles), so they
// must not be reachable unauthenticated off-host. The default address binds to
// all interfaces (:9981) for operational convenience; when that is used without
// any authentication Run logs a warning. Lock it down by binding to
// loopback (127.0.0.1:9981) or by setting Token / Username+Password.
type Config struct {
	// Enabled is the opt-out switch of a default-on component
	// (spring.pprof.enabled, default true): pprof is served by default because
	// an operator endpoint is wanted on every process, so there is no key to
	// check — setting this false is the only way to turn it off. The bean
	// registration reads this property through its condition (evaluated before
	// binding); the field exists so the key appears in the generated schema.
	Enabled bool `value:"${enabled:=true}"`

	// Address is the listen address. It defaults to ":9981" (all interfaces);
	// use 127.0.0.1:9981 to restrict access to the local host.
	Address string `value:"${addr:=:9981}"`

	// Token, when set, requires each request to present it as an
	// "Authorization: Bearer <token>" header. Takes precedence over
	// Username/Password.
	Token string `value:"${token:=}"`

	// Username and Password, when both set, require HTTP Basic authentication.
	Username string `value:"${username:=}"`
	Password string `value:"${password:=}"`
}

// Validate rejects a half-configured Basic auth pair. The guard enables only
// when both fields are set, so configuring one silently leaves the pprof
// endpoints unauthenticated while the operator believes they are protected.
// The rule spans two fields, so an expr tag cannot express it.
func (c Config) Validate() error {
	if (c.Username == "") != (c.Password == "") {
		return errutil.Explain(nil, "pprof: username and password must be set together")
	}
	return nil
}

// SimplePProfServer is a plain net/http server that exposes the pprof
// endpoints. It owns its listener the way every server bean does: bound before
// the readiness signal, served after it, drained by Stop.
type SimplePProfServer struct {
	cfg Config
	svr *http.Server
}

var _ gs.Server = (*SimplePProfServer)(nil)

// NewSimplePProfServer creates a new SimplePProfServer from the config.
func NewSimplePProfServer(c Config) *SimplePProfServer {
	return &SimplePProfServer{cfg: c}
}

// Run binds the listener, builds the handler, and starts serving after
// Go-Spring signals readiness.
func (s *SimplePProfServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.cfg.Address)
	if err != nil {
		return errutil.Explain(err, "pprof: listen on %s", s.cfg.Address)
	}

	s.svr = &http.Server{Handler: s.buildHandler(ctx)}

	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "pprof server listening", log.String("addr", s.cfg.Address))
	if err := s.svr.Serve(ln); err != nil && !errutil.IsServerClosed(err) {
		return errutil.Explain(err, "pprof: serve on %s", s.cfg.Address)
	}
	return nil
}

// Stop gracefully shuts the server down; the context bounds the drain.
func (s *SimplePProfServer) Stop(ctx context.Context) error {
	if s.svr == nil {
		return nil
	}
	return s.svr.Shutdown(ctx)
}

// buildHandler registers the standard pprof handlers and wraps them with the
// configured authentication guard. It warns when the endpoints would be
// reachable off-host without any authentication.
func (s *SimplePProfServer) buildHandler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()

	// Register pprof handlers
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)

	guard := security.Guard{Token: s.cfg.Token, Username: s.cfg.Username, Password: s.cfg.Password}
	if !guard.Enabled() && !netutil.IsLoopback(s.cfg.Address) {
		log.Warn(ctx, log.TagAppDef, "pprof server listening without authentication; set ${spring.pprof.token} or ${spring.pprof.username}/${spring.pprof.password}",
			log.String("addr", s.cfg.Address))
	}
	return guard.Wrap(mux)
}
