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

package StarterGin

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"

	"github.com/gin-gonic/gin"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// RouterRegister mounts routes and middleware onto the engine the server is
// about to serve. It receives a bare *gin.Engine (gin.New, no middleware), so
// the application owns the whole chain, recovery included.
type RouterRegister func(e *gin.Engine)

// Server adapts a Gin engine to the Go-Spring server lifecycle. It owns a
// standard http.Server so it can serve either plaintext HTTP or, when TLS is
// configured, HTTPS.
type Server struct {
	svr     *http.Server
	tls     bool
	tlsConf *tls.Config
}

// NewServer builds a *gin.Engine, applies reg, and wraps it in an HTTP server
// configured from cfg. It returns an error when the TLS block is misconfigured,
// so the server fails at construction instead of on the first request.
func NewServer(cfg Config, reg RouterRegister) (*Server, error) {
	e := gin.New()
	reg(e)
	var tlsConf *tls.Config
	if cfg.TLS.Enabled {
		var err error
		tlsConf, err = cfg.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "gin: build TLS")
		}
	}
	log.Debug(context.Background(), log.TagAppDef, "create gin server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr), log.Bool("tls", cfg.TLS.Enabled),
			log.String("read_timeout", cfg.ReadTimeout.String()), log.String("write_timeout", cfg.WriteTimeout.String()),
			log.String("idle_timeout", cfg.IdleTimeout.String()),
		}
	})
	return &Server{
		svr: &http.Server{
			Addr: cfg.Addr,
			// Handler is the engine after reg has mounted the application's
			// routes and middleware.
			Handler: e,
			// No separate header-timeout config: read-header time reuses
			// ReadTimeout (also bounds slowloris-style slow-header attacks).
			ReadTimeout:       cfg.ReadTimeout,
			ReadHeaderTimeout: cfg.ReadTimeout,
			WriteTimeout:      cfg.WriteTimeout,
			IdleTimeout:       cfg.IdleTimeout,
		},
		tls:     cfg.TLS.Enabled,
		tlsConf: tlsConf,
	}, nil
}

// Run binds the listener immediately and starts serving after Go-Spring signals
// readiness. When TLS is enabled it serves HTTPS via tls.NewListener with the
// prebuilt server config (ca-file makes it require client certificates).
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.svr.Addr)
	if err != nil {
		return errutil.Explain(err, "failed to listen on %s", s.svr.Addr)
	}
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.svr.Addr))
	log.Info(ctx, log.TagAppDef, "gin server starting", log.Bool("tls", s.tls))
	if s.tls {
		err = s.svr.Serve(tls.NewListener(ln, s.tlsConf))
	} else {
		err = s.svr.Serve(ln)
	}
	if errutil.IsServerClosed(err) {
		log.Debug(ctx, log.TagAppDef, "gin server stopped", nil)
		return nil
	}
	if err != nil {
		log.Error(ctx, log.TagAppDef, err, "gin server failed")
	}
	return errutil.Explain(err, "failed to serve on %s", s.svr.Addr)
}

// Stop gracefully shuts the HTTP server down with the given context, allowing
// in-flight requests to complete.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "gin server shutting down", log.String("addr", s.svr.Addr))
	return s.svr.Shutdown(ctx)
}
