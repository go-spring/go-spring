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

package StarterTRPC

import (
	"context"
	"math"

	"go-spring.org/cloud/governance"
	"go-spring.org/cloud/governance/capability/label"
	"go-spring.org/cloud/traffic"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/spring/starter"
	"go-spring.org/starter-trpc/internal/logger"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/netutil"
	trpc "trpc.group/trpc-go/trpc-go"
	"trpc.group/trpc-go/trpc-go/filter"
	"trpc.group/trpc-go/trpc-go/server"
)

func init() {
	// Component declares what this starter contributes.
	starter.Component("trpc",
		starter.Kind("trpc"),
		starter.Claims("${spring.trpc.server}", ""),
		starter.Config[Config](),
	)
	// Route tRPC's own logs into the go-spring pipeline before any framework call.
	logger.Install()

	gs.Provide(
		NewSimpleTrpcServer,
		gs.IndexArg(0, gs.TagArg("${spring.trpc.server}")),
		gs.IndexArg(3, gs.TagArg("?")), // nullable traffic.Propagator bean
	).Export(gs.As[gs.Server]()).
		Condition(gs.And(
			gs.OnProperty("spring.trpc.server.enabled").HavingValue("true").MatchIfMissing(),
			gs.OnProperty("spring.trpc.server.addr"),
		))
}

// ServiceRegister binds a service handler onto a tRPC server.Server. This
// function type keeps SimpleTrpcServer service-agnostic: it drives the
// lifecycle while each service supplies its own register bean, typically
// wrapping the generated xxx.RegisterXxxServiceService.
type ServiceRegister func(s *server.Server)

// Config defines the tRPC server configuration, bound from ${spring.trpc.server}.
//
// tRPC-Go's own trpc.NewServer() reads a trpc_go.yaml and owns configuration +
// plugin bootstrap globally. This starter takes the other fork: it builds a tRPC
// *Config programmatically from these Go-Spring properties and hands it to
// trpc.NewServerWithConfig, so there is no trpc_go.yaml and all config lives in
// conf/app.properties like every other Go-Spring service.
type Config struct {
	// Enabled gates the starter (enabled, default true) — the starter convention:
	// the switch opts OUT, the addr key below opts IN.
	Enabled bool `value:"${enabled:=true}"`

	// Addr is the host:port the service listens on, split into tRPC's IP/Port.
	Addr string `value:"${addr}" expr:"$ != ''"`
	// ServiceName is the fully-qualified tRPC service name (trpc.app.server.service).
	// It must match the callee name baked into the generated client stub.
	ServiceName string `value:"${service.name:=trpc.helloworld.greet.GreetService}"`
	// Network / Protocol default to tRPC's own tcp + trpc wire protocol.
	Network  string         `value:"${network:=tcp}"`
	Protocol string         `value:"${protocol:=trpc}"`
	Observer ObserverConfig `value:"${observer}"`
	LoadTest LoadTestConfig `value:"${loadtest}"`
}

// LoadTestConfig toggles registration of the inbound load-test identification
// filter ("loadtest"). Enabled by default; add "loadtest" to a service's filter
// chain (first position) to activate it — it tags the handler context from
// inbound metadata so downstream code can branch on `traffic.IsLoadTest`.
type LoadTestConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// ObserverConfig toggles OTel tracing/metrics filters on the tRPC server.
// Both are on by default; the filters are no-ops without starter-otel.
type ObserverConfig struct {
	Tracing TracingConfig `value:"${tracing}"`
	Metrics MetricsConfig `value:"${metrics}"`
}

// TracingConfig toggles the tracing ServerFilter. On by default.
type TracingConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// MetricsConfig toggles the metrics ServerFilter. On by default.
type MetricsConfig struct {
	Enabled bool `value:"${enabled:=true}"`
}

// SimpleTrpcServer adapts a tRPC server.Server to the Go-Spring server
// lifecycle. tRPC's own trpc.NewServer()+Serve() blocks and owns the process;
// here the server implements gs.Server so Go-Spring drives startup and graceful
// shutdown alongside every other managed server.
//
// NOTE on signals: tRPC's server.Serve() installs its own OS signal handlers
// (SIGINT/SIGTERM/SIGSEGV/SIGUSR2). It co-exists with Go-Spring's lifecycle —
// Go-Spring's shutdown calls Stop(), which invokes server.Close(nil) to close
// the server's internal closeCh and unblock Serve. A direct SIGTERM is caught by
// both, which is harmless: whichever path fires first tears the server down.
type SimpleTrpcServer struct {
	cfg Config
	reg ServiceRegister
	// center is the runtime bean (nil when governance is not imported); its
	// inbound guard — fault included — backs the always-registered
	// "governance" server filter.
	runtime *governance.Runtime
	// prop is the load-test convention bean — the application.s when it provides
	// one, go-spring.s default otherwise — the "loadtest" server filter reads the inbound marker
	// through it.
	prop traffic.Propagator
	obs  Observer
	svr  *server.Server
	done chan struct{}
}

// NewSimpleTrpcServer creates a SimpleTrpcServer from ${spring.trpc.server}
// config and the registered ServiceRegister bean. center is the runtime bean,
// captured here and its inbound guard reused by the "governance" server filter
// (nil when governance is not imported). prop is the load-test
// convention bean — the application.s when it provides one, go-spring.s default
// otherwise — handed to the "loadtest" server filter.
func NewSimpleTrpcServer(cfg Config, reg ServiceRegister, runtime *governance.Runtime, prop traffic.Propagator, obs Observer) *SimpleTrpcServer {
	log.Debug(context.Background(), log.TagAppDef, "create trpc server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr),
			log.String("service", cfg.ServiceName),
			log.String("network", cfg.Network),
			log.String("protocol", cfg.Protocol),
		}
	})
	return &SimpleTrpcServer{cfg: cfg, reg: reg, runtime: runtime, prop: prop, obs: obs, done: make(chan struct{})}
}

// Run builds the tRPC server from a programmatic *trpc.Config (no trpc_go.yaml)
// and starts serving once Go-Spring signals readiness. server.Serve blocks
// internally, so it runs in a goroutine while Run parks on the done channel;
// Stop closes the server and done to hand control back to Go-Spring.
func (s *SimpleTrpcServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))

	host, port, err := netutil.SplitHostPort(s.cfg.Addr)
	if err != nil {
		return errutil.Explain(err, "failed to parse addr %s", s.cfg.Addr)
	}
	if port > math.MaxUint16 {
		return errutil.Explain(nil, "failed to parse port from addr %s: exceeds 65535", s.cfg.Addr)
	}

	// Inbound governance is the first server filter: it admits (rate limit /
	// bulkhead), injects faults and settles the outcome before any
	// later filter or handler runs. A nil center is the standalone case, so the
	// filter is simply not installed.
	var filters []string
	if s.runtime != nil {
		in, err := s.runtime.InboundFor("trpc", label.ServiceLabel("trpc", s.cfg.Addr))
		if err != nil {
			return err
		}
		filter.Register("governance", GuardServerFilter(in, s.prop), nil)
		filters = append(filters, "governance")
	}

	// Build the tRPC config in code instead of loading trpc_go.yaml, so the
	// whole service is configured through Go-Spring properties. NewServerWithConfig
	// repairs defaults and builds the service; plugin setup is intentionally left
	// out (this direct-connect starter uses no naming/registry plugins).
	cfg := &trpc.Config{}
	cfg.Server.Service = []*trpc.ServiceConfig{
		{
			Name:     s.cfg.ServiceName,
			IP:       host,
			Port:     uint16(port),
			Network:  s.cfg.Network,
			Protocol: s.cfg.Protocol,
			Filter:   filters,
		},
	}
	s.svr = trpc.NewServerWithConfig(cfg)

	// Register observability filters so every RPC gets tracing and/or metrics.
	// The filters ride the OTel globals; without starter-otel they are no-ops.
	if s.cfg.Observer.Tracing.Enabled {
		filter.Register("tracing", TracingServerFilter(), nil)
	}
	if s.cfg.Observer.Metrics.Enabled && s.obs != nil {
		mf, err := s.obs.Metrics()
		if err != nil {
			return err
		}
		filter.Register("metrics", mf, nil)
	}
	// Register the load-test identification filter. Add "loadtest" to a
	// service's filter chain (first position) to activate it; it tags the
	// handler context from inbound metadata when the marker is present.
	if s.cfg.LoadTest.Enabled {
		filter.Register("loadtest", LoadTestServerFilter(s.prop), nil)
	}
	// Bind the concrete service handler; the adapter itself stays service-agnostic.
	s.reg(s.svr)

	<-sig.TriggerAndWait()

	log.Info(ctx, log.TagAppDef, "trpc server starting")
	errCh := make(chan error, 1)
	go func() {
		// Serve binds the listener and blocks until Close/ a signal.
		errCh <- s.svr.Serve()
	}()

	select {
	case err = <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "trpc server failed")
		}
		return errutil.Explain(err, "failed to serve on %s", s.cfg.Addr)
	case <-s.done:
		return nil
	}
}

// Stop closes the underlying tRPC server, which unblocks Serve, then
// signals Run to return so Go-Spring can complete shutdown. tRPC's Close takes
// no context, so ctx only tags the shutdown log.
func (s *SimpleTrpcServer) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "trpc server shutting down",
		log.String("addr", s.cfg.Addr))
	if s.svr != nil {
		_ = s.svr.Close(nil)
	}
	close(s.done)
	return nil
}
