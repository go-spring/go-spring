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
// any authentication the constructor logs a warning. Lock it down by binding to
// loopback (127.0.0.1:9981) or by setting Token / Username+Password.
type Config struct {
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
	svr *http.Server
}

var _ gs.Server = (*SimplePProfServer)(nil)

// Run binds the listener immediately and starts serving after Go-Spring
// signals readiness.
func (s *SimplePProfServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.svr.Addr)
	if err != nil {
		return errutil.Explain(err, "pprof: listen on %s", s.svr.Addr)
	}
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "pprof server listening", log.String("addr", s.svr.Addr))
	if err := s.svr.Serve(ln); err != nil && !errutil.IsServerClosed(err) {
		return errutil.Explain(err, "pprof: serve on %s", s.svr.Addr)
	}
	return nil
}

// Stop gracefully shuts the server down; the context bounds the drain.
func (s *SimplePProfServer) Stop(ctx context.Context) error { return s.svr.Shutdown(ctx) }

// NewSimplePProfServer creates a new SimplePProfServer from the config. It
// registers the standard pprof handlers, wraps them with the configured
// authentication guard, and warns when the endpoints would be reachable
// off-host without any authentication.
func NewSimplePProfServer(ctx *gs.ContextProvider, c Config) *SimplePProfServer {
	mux := http.NewServeMux()

	// Register pprof handlers
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)

	guard := security.Guard{Token: c.Token, Username: c.Username, Password: c.Password}
	if !guard.Enabled() && !netutil.IsLoopback(c.Address) {
		log.Warn(ctx.Context, log.TagAppDef, "pprof server listening without authentication; set ${spring.pprof.token} or ${spring.pprof.username}/${spring.pprof.password}",
			log.String("addr", c.Address))
	}

	return &SimplePProfServer{svr: &http.Server{Addr: c.Address, Handler: guard.Wrap(mux)}}
}
