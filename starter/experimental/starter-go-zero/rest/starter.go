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

// Package StarterGoZeroREST integrates go-zero's rest.Server (HTTP/API, and by
// extension WebSocket, which go-zero serves as an upgrade route on rest.Server)
// into the Go-Spring server lifecycle. Import it for the side effect and provide
// a HandlerRegister bean to attach routes:
//
//	import _ "go-spring.org/starter-go-zero/rest"
//
// Configuration is bound from the ${spring.go-zero.rest.server} prefix.
package StarterGoZeroREST

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/service"
	"github.com/zeromicro/go-zero/core/trace"
	"github.com/zeromicro/go-zero/rest"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/starter-go-zero/internal/logger"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("go-zero-rest",
		starter.Kind("go-zero"),
		starter.Claims("${spring.go-zero.rest.server}", ""),
		starter.Config[Config](),
	)
	gs.Provide(NewRestServer, gs.IndexArg(0, gs.TagArg("${spring.go-zero.rest.server}"))).
		Export(gs.As[gs.Server]()).
		Condition(gs.OnProperty("spring.go-zero.rest.server.port"))
}

// HandlerRegister attaches handlers onto a *rest.Server. Extracting registration
// behind this function type keeps RestServer independent of any concrete route
// table; each service supplies its own register bean.
type HandlerRegister func(server *rest.Server)

// Config binds go-zero rest.Server configuration from
// ${spring.go-zero.rest.server}.
//
// Observability note: tracing is deferred to starter-otel by default. When
// Tracing.Disabled is true (the default) go-zero does NOT start its own trace
// agent, so the rest.Server trace middleware emits spans through whatever global
// OTel TracerProvider is installed — i.e. the one starter-otel sets up when
// imported, or a no-op otherwise. Flip Tracing.Disabled=false to use go-zero's
// native OTLP export instead. Metrics remain go-zero-native (Prometheus via
// DevServer) because go-zero does not emit OTel metrics; the DevServer is off by
// default and can be enabled independently.
type Config struct {
	Name string `value:"${name:=go-zero}"`
	Host string `value:"${host:=0.0.0.0}"`
	Port int    `value:"${port}" expr:"$ > 0"`

	// Tracing: defer to starter-otel by default (Disabled=true). Endpoint /
	// Sampler / Batcher only take effect when Disabled=false, i.e. go-zero
	// native OTLP export.
	Tracing struct {
		Disabled bool    `value:"${disabled:=true}"`
		Endpoint string  `value:"${endpoint:=}"`
		Sampler  float64 `value:"${sampler:=1.0}"`
		Batcher  string  `value:"${batcher:=otlpgrpc}"`
	} `value:"${tracing}"`

	// Metrics: go-zero's DevServer exposes a Prometheus /metrics endpoint on its
	// own port. On by default so observability works out of the box.
	Metrics struct {
		Enabled bool   `value:"${enabled:=true}"`
		Port    int    `value:"${port:=6060}"`
		Path    string `value:"${path:=/metrics}"`
	} `value:"${metrics}"`

	// Log level is the only logx field still honoured after the bridge is
	// installed: logx filters by level before delegating to the bridge Writer.
	Log struct {
		Level string `value:"${level:=info}"`
	} `value:"${log}"`
}

// RestServer adapts a go-zero rest.Server to the Go-Spring server lifecycle. The
// stock go-zero pattern is a blocking srv.Start() in main(); here the server
// implements gs.Server so Go-Spring drives startup and graceful shutdown
// alongside every other managed server.
type RestServer struct {
	cfg  Config
	reg  HandlerRegister
	svr  *rest.Server
	done chan struct{}
}

// NewRestServer builds a RestServer from ${spring.go-zero.rest.server} config
// and the registered HandlerRegister bean.
func NewRestServer(cfg Config, reg HandlerRegister) *RestServer {
	log.Debug(context.Background(), log.TagAppDef, "create go-zero rest server success", func() []log.Field {
		return []log.Field{
			log.String("host", cfg.Host),
			log.Int("port", cfg.Port),
			log.String("name", cfg.Name),
		}
	})
	return &RestServer{cfg: cfg, reg: reg, done: make(chan struct{})}
}

// Run builds the rest.Server, lets the HandlerRegister bean attach routes, then
// serves once Go-Spring signals readiness. rest.Server.Start blocks internally,
// so it runs in a goroutine while Run parks on the done channel; Stop closes
// done to hand control back to Go-Spring.
func (s *RestServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", fmt.Sprintf("%s:%d", s.cfg.Host, s.cfg.Port)))

	rc := rest.RestConf{
		ServiceConf: service.ServiceConf{
			Name: s.cfg.Name,
			Log: logx.LogConf{
				ServiceName: s.cfg.Name,
				Level:       s.cfg.Log.Level,
			},
			Telemetry: trace.Config{
				Name:     s.cfg.Name,
				Endpoint: s.cfg.Tracing.Endpoint,
				Sampler:  s.cfg.Tracing.Sampler,
				Batcher:  s.cfg.Tracing.Batcher,
				Disabled: s.cfg.Tracing.Disabled,
			},
			DevServer: service.DevServerConfig{
				Enabled:       s.cfg.Metrics.Enabled,
				Port:          s.cfg.Metrics.Port,
				MetricsPath:   s.cfg.Metrics.Path,
				EnableMetrics: true,
				EnablePprof:   false,
			},
		},
		Host: s.cfg.Host,
		Port: s.cfg.Port,
	}
	s.svr = rest.MustNewServer(rc)
	s.reg(s.svr)

	// MustNewServer just ran ServiceConf.SetUp(), which called logx.SetUp() and
	// installed logx's own writer; replace it so go-zero's framework logs flow
	// into go-spring's log module. Level filtering above still applies.
	logx.SetWriter(logger.NewWriter())

	<-sig.TriggerAndWait()

	log.Info(ctx, log.TagAppDef, "go-zero rest server starting")
	errCh := make(chan error, 1)
	go func() {
		// Start binds the listener and blocks until Stop is called.
		s.svr.Start()
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-s.done:
		s.svr.Stop()
		return nil
	}
}

// Stop signals Run to return so Go-Spring can complete its shutdown
// sequence. The server teardown itself happens in Run via svr.Stop() (which
// takes no context), so ctx only tags the shutdown log.
func (s *RestServer) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "go-zero rest server shutting down",
		log.String("addr", fmt.Sprintf("%s:%d", s.cfg.Host, s.cfg.Port)))
	close(s.done)
	return nil
}
