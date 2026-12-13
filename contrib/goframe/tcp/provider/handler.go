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

package main

import (
	"bufio"
	"context"
	"net"
	"strconv"
	"time"

	etcdreg "github.com/gogf/gf/contrib/registry/etcd/v2"
	"github.com/gogf/gf/v2/net/gsvc"
	"github.com/gogf/gf/v2/net/gtcp"
	"go-spring.org/spring/gs"
	StarterGoFrameTCP "go-spring.org/starter-goframe/tcp"
	"go-spring.org/stdlib/errutil"
)

func init() {
	// gtcp has no gsvc integration, so this example registers with etcd by
	// hand around the listener lifetime and exports its own gs.Server wrapper
	// rather than configuring a spring.goframe-tcp instance. The server inside
	// is still the starter's standard assembly: there is no
	// spring.goframe-tcp entry, so the starter registers nothing here. The
	// etcd address is an application property: an empty value means no
	// registration.
	gs.Provide(NewServer,
		gs.IndexArg(0, gs.TagArg("${goframe.tcp}")),
		gs.IndexArg(1, gs.TagArg("${goframe.provider.registry.etcd:=}")),
		gs.IndexArg(2, gs.TagArg("${goframe.provider.advertise.host:=}")),
		gs.IndexArg(3, gs.TagArg("${goframe.provider.advertise.port:=0}")),
	).As[gs.Server]().Condition(gs.OnProperty("goframe.tcp.addr"))
}

// tcpServer is the component's gtcp server plus the etcd registration gtcp
// lacks: unlike ghttp / grpcx, gtcp has no gsvc integration, so the
// application registers by hand around the listener lifetime.
type tcpServer struct {
	*StarterGoFrameTCP.Server

	// name and bindAddr are the service name published into etcd and the
	// listener address polled before registering.
	name     string
	bindAddr string

	// registry is nil when registration is off.
	registry gsvc.Registry
	// advertise is the host:port published into etcd; clients dial it.
	advertise string

	// registered is the Service returned by Register; Deregister must be
	// called with the same object because the etcd registrar keeps the lease
	// keyed off it. Nil until Run registers.
	registered gsvc.Service
}

// NewServer builds the gtcp server from the application's ${goframe.tcp}
// settings through the starter's standard assembly, attaches the example's
// handler and, when an etcd address is set, prepares the manual registration.
// gtcp never asks the OS for a public IP, so a registered server must state
// the address clients connect on.
func NewServer(cfg StarterGoFrameTCP.Config, etcdAddr string, advertiseHost string, advertisePort int) (*tcpServer, error) {
	if etcdAddr != "" && (advertiseHost == "" || advertisePort <= 0) {
		return nil, errutil.Explain(nil, "goframe tcp: advertise.host and advertise.port are required when registry.etcd is set")
	}
	base, err := StarterGoFrameTCP.NewServer("tcp", cfg, func(_ string, s *StarterGoFrameTCP.Server) error {
		register(s.TCP())
		return nil
	})
	if err != nil {
		return nil, err
	}
	if etcdAddr == "" {
		return &tcpServer{Server: base}, nil
	}
	return &tcpServer{
		Server:    base,
		name:      cfg.Name,
		bindAddr:  cfg.Addr,
		registry:  etcdreg.New(etcdAddr),
		advertise: net.JoinHostPort(advertiseHost, strconv.Itoa(advertisePort)),
	}, nil
}

// Run starts the component's server and, when a registry is configured,
// publishes the advertised endpoint into etcd. Bind first, register second:
// registering before the listener is up would let consumers dial into a
// not-yet-listening port. gtcp exposes no "listening" signal, so the bind
// address is polled.
func (s *tcpServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	errCh := make(chan error, 1)
	go func() { errCh <- s.Server.Run(ctx, sig) }()
	if s.registry == nil {
		return <-errCh
	}
	if err := s.waitListening(errCh); err != nil {
		return err
	}
	// LocalService is used directly (rather than NewServiceWithName) so the
	// endpoint clients should dial can be attached; NewServiceWithName leaves
	// Endpoints empty.
	svc := &gsvc.LocalService{
		Name:      s.name,
		Endpoints: gsvc.Endpoints{gsvc.NewEndpoint(s.advertise)},
	}
	registered, err := s.registry.Register(ctx, svc)
	if err != nil {
		return err
	}
	s.registered = registered
	return <-errCh
}

// Stop deregisters from etcd first (best-effort: if etcd is already gone there
// is nothing useful to do) so no new consumer picks this instance up while its
// listener is still up, then stops the component's server.
func (s *tcpServer) Stop(ctx context.Context) error {
	if s.registered != nil {
		_ = s.registry.Deregister(ctx, s.registered)
	}
	return s.Server.Stop(ctx)
}

// waitListening polls the bind address until it accepts a connection, the
// server fails early or 5s pass.
func (s *tcpServer) waitListening(errCh chan error) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", s.bindAddr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		select {
		case err := <-errCh:
			return err
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return errutil.Explain(err, "goframe tcp: listener %s did not come up", s.bindAddr)
		}
	}
}

// register attaches echoHandler onto the raw *gtcp.Server via SetHandler.
func register(s *gtcp.Server) {
	s.SetHandler(echoHandler)
}

// echoHandler is the gtcp connection handler attached in register. It is a bufio.Reader-backed line echo: for every newline-
// terminated frame received, it writes the same bytes back. That gives the
// consumer a deterministic value to assert on.
func echoHandler(conn *gtcp.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		// ReadBytes preserves the delimiter so the echoed frame is
		// self-describing on the wire; the consumer trims it.
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			if _, werr := conn.Write(line); werr != nil {
				return
			}
		}
		if err != nil {
			// io.EOF or a broken pipe both end the loop; the deferred
			// Close will run.
			return
		}
	}
}
