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

package gs

import (
	"context"
	"net"
	"net/http"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs/internal/gs_app"
	"go-spring.org/stdlib/errutil"
)

// httpServerTag tags the net/http server's lifecycle logs.
var httpServerTag = log.RegisterAppTag("http", "server")

// Timeouts of the server behind ListenAndServe, the same values as the Config
// defaults of starter-http-server. ReadHeaderTimeout reuses the read timeout,
// so it also bounds slow-header attacks.
const (
	httpReadTimeout  = 5 * time.Second
	httpWriteTimeout = 5 * time.Second
	httpIdleTimeout  = 60 * time.Second
)

// httpServer is a *http.Server run as a gs.Server: Run binds the address
// before the ready signal and serves after it, Stop drains in-flight requests.
type httpServer struct {
	addr string
	svr  *http.Server
}

// newHTTPServer builds the server listening on addr. A nil h serves
// http.DefaultServeMux.
func newHTTPServer(addr string, h http.Handler) *httpServer {
	if h == nil {
		h = http.DefaultServeMux
	}
	return &httpServer{addr: addr, svr: &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadTimeout:       httpReadTimeout,
		ReadHeaderTimeout: httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
	}}
}

// Run binds addr immediately — a port conflict fails startup — and serves
// once every server has signalled readiness. It blocks until Stop.
func (s *httpServer) Run(ctx context.Context, sig gs_app.ReadySignal) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		log.Error(ctx, httpServerTag, err, "failed to listen", log.String("addr", s.addr))
		return errutil.Explain(err, "http: listen on %s", s.addr)
	}
	log.Info(ctx, httpServerTag, "http server listening", log.String("addr", s.addr))

	<-sig.TriggerAndWait()
	err = s.svr.Serve(ln)
	if errutil.IsServerClosed(err) {
		log.Info(ctx, httpServerTag, "http server closed", log.String("addr", s.addr))
		return nil
	}
	log.Error(ctx, httpServerTag, err, "http server serve error", log.String("addr", s.addr))
	return errutil.Explain(err, "http: serve on %s", s.addr)
}

// Stop gracefully shuts the server down through http.Server.Shutdown, letting
// in-flight requests complete; ctx is the app's shutdown context.
func (s *httpServer) Stop(ctx context.Context) error {
	log.Info(ctx, httpServerTag, "http server shutting down", log.String("addr", s.addr))
	return s.svr.Shutdown(ctx)
}

var _ gs_app.Server = (*httpServer)(nil)
