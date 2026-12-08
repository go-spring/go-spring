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

package StarterThrift

import (
	"context"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Server adapts a thrift.TSimpleServer to the Go-Spring server lifecycle.
type Server struct {
	cfg  Config
	proc thrift.TProcessor
	svr  *thrift.TSimpleServer
}

// NewServer creates a Server from cfg and the application's processor. The
// processor is the application's hook: it is handed to TSimpleServer as is,
// so any middleware must already be wrapped around it. Protocol and transport
// names are validated here, so an unknown value fails at construction instead
// of at startup.
func NewServer(cfg Config, proc thrift.TProcessor) (*Server, error) {
	s := &Server{cfg: cfg, proc: proc}
	if _, err := s.protocolFactory(); err != nil {
		return nil, err
	}
	if _, err := s.transportFactory(); err != nil {
		return nil, err
	}
	log.Debug(context.Background(), log.TagAppDef, "create thrift server success", func() []log.Field {
		return []log.Field{
			log.String("addr", cfg.Addr),
			log.String("protocol", cfg.Protocol),
			log.String("transport", cfg.Transport),
		}
	})
	return s, nil
}

// newTransport builds a server transport honoring the client timeout and,
// when enabled, TLS.
func (s *Server) newTransport() (thrift.TServerTransport, error) {
	if s.cfg.TLS.Enabled {
		tlsCfg, err := s.cfg.TLS.BuildClient()
		if err != nil {
			return nil, errutil.Explain(err, "thrift: build TLS")
		}
		return thrift.NewTSSLServerSocketTimeout(s.cfg.Addr, tlsCfg, s.cfg.ClientTimeout)
	}
	return thrift.NewTServerSocketTimeout(s.cfg.Addr, s.cfg.ClientTimeout)
}

// protocolFactory maps the configured protocol name to a thrift
// TProtocolFactory. The server and client must agree on the protocol.
func (s *Server) protocolFactory() (thrift.TProtocolFactory, error) {
	switch s.cfg.Protocol {
	case "", "binary":
		return thrift.NewTBinaryProtocolFactoryConf(nil), nil
	case "compact":
		return thrift.NewTCompactProtocolFactoryConf(nil), nil
	case "json":
		return thrift.NewTJSONProtocolFactory(), nil
	case "header":
		// THeaderProtocol self-frames and carries per-message headers, which is
		// what makes W3C trace-context propagation possible. Pair it with
		// transport "none" (it manages framing itself).
		return thrift.NewTHeaderProtocolFactoryConf(nil), nil
	default:
		return nil, errutil.Explain(nil, "unknown thrift protocol %q (want binary/compact/json/header)", s.cfg.Protocol)
	}
}

// transportFactory maps the configured transport name to a thrift
// TTransportFactory. "none" keeps the raw socket (identity factory); the
// server and client must agree.
func (s *Server) transportFactory() (thrift.TTransportFactory, error) {
	switch s.cfg.Transport {
	case "", "none":
		return thrift.NewTTransportFactory(), nil
	case "buffered":
		return thrift.NewTBufferedTransportFactory(s.cfg.BufferSize), nil
	case "framed":
		conf := &thrift.TConfiguration{MaxFrameSize: int32(s.cfg.BufferSize)}
		return thrift.NewTFramedTransportFactoryConf(thrift.NewTTransportFactory(), conf), nil
	default:
		return nil, errutil.Explain(nil, "unknown thrift transport %q (want none/buffered/framed)", s.cfg.Transport)
	}
}

// Run assembles the TSimpleServer and serves after Go-Spring signals
// readiness. Serve blocks until Stop interrupts it.
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.cfg.Addr))

	transport, err := s.newTransport()
	if err != nil {
		return errutil.Explain(err, "failed to listen on %s", s.cfg.Addr)
	}
	protoFactory, err := s.protocolFactory()
	if err != nil {
		return err
	}
	transFactory, err := s.transportFactory()
	if err != nil {
		return err
	}
	s.svr = thrift.NewTSimpleServer4(s.proc, transport, transFactory, protoFactory)
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "thrift server starting")
	if err = s.svr.Serve(); err != nil {
		log.Error(ctx, log.TagAppDef, err, "thrift server failed")
		return errutil.Explain(err, "failed to serve on %s", s.cfg.Addr)
	}
	return nil
}

// Stop stops the underlying Thrift server. Thrift's Stop interrupts the
// accept loop and waits for in-flight connections; it takes no context, so
// ctx only tags the shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "thrift server shutting down",
		log.String("addr", s.cfg.Addr))
	return s.svr.Stop()
}
