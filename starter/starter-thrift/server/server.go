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

package StarterThriftServer

import (
	"context"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// serverTag tags this starter's server logs.
var serverTag = log.RegisterAppTag("thrift", "server")

// Server is the bean that assembles a Thrift [Instance]. Every entry
// spring.thrift.<name> requires exactly one Server bean, named <name>;
// [NewInstance] is the standard assembly an application's Server bean builds
// on.
//
// The name a Server receives is OPAQUE: it identifies the entry and is
// good for logs and labels only. A server with a different processor is
// another Server bean, named after its own entry.
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}

// Instance is what a Thrift server serves with: the entry's wire settings,
// with the protocol and transport names validated, and the processor the
// application binds. The native TSimpleServer is built from Config when the
// starter wraps the instance.
type Instance struct {
	Config    Config
	Processor thrift.TProcessor
}

// NewInstance builds the standard [Instance]: Config with its protocol and
// transport names validated. It binds no processor; a Server bean calls it
// and sets Instance.Processor. An unknown protocol or transport is a
// construction error, so a bad configuration stops startup instead of
// surfacing when the server listens.
func NewInstance(config Config) (*Instance, error) {
	instance := &Instance{Config: config}
	if _, err := instance.protocolFactory(); err != nil {
		return nil, err
	}
	if _, err := instance.transportFactory(); err != nil {
		return nil, err
	}
	return instance, nil
}

// protocolFactory maps the configured protocol name to a thrift
// TProtocolFactory. The server and client must agree on the protocol.
func (i *Instance) protocolFactory() (thrift.TProtocolFactory, error) {
	switch i.Config.Protocol {
	case "", "binary":
		return thrift.NewTBinaryProtocolFactoryConf(nil), nil
	case "compact":
		return thrift.NewTCompactProtocolFactoryConf(nil), nil
	case "json":
		return thrift.NewTJSONProtocolFactory(), nil
	case "header":
		// THeaderProtocol self-frames and carries per-message headers, which is
		// what makes W3C trace-context propagation possible. Pair it with
		// transport "none" (it manages framing itself); Validate rejects the
		// framed pairing at bind time.
		return thrift.NewTHeaderProtocolFactoryConf(nil), nil
	default:
		return nil, errutil.Explain(nil, "unknown thrift protocol %q (want binary/compact/json/header)", i.Config.Protocol)
	}
}

// transportFactory maps the configured transport name to a thrift
// TTransportFactory. "none" keeps the raw socket (identity factory); the
// server and client must agree.
func (i *Instance) transportFactory() (thrift.TTransportFactory, error) {
	switch i.Config.Transport {
	case "", "none":
		return thrift.NewTTransportFactory(), nil
	case "buffered":
		return thrift.NewTBufferedTransportFactory(i.Config.BufferSize), nil
	case "framed":
		conf := &thrift.TConfiguration{MaxFrameSize: int32(i.Config.BufferSize)}
		return thrift.NewTFramedTransportFactoryConf(thrift.NewTTransportFactory(), conf), nil
	default:
		return nil, errutil.Explain(nil, "unknown thrift transport %q (want none/buffered/framed)", i.Config.Transport)
	}
}

// newTransport builds a server transport honoring the client timeout and,
// when enabled, TLS.
func (i *Instance) newTransport() (thrift.TServerTransport, error) {
	if i.Config.TLS.Enabled {
		tlsCfg, err := i.Config.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "thrift: build TLS")
		}
		return thrift.NewTSSLServerSocketTimeout(i.Config.Addr, tlsCfg, i.Config.ClientTimeout)
	}
	return thrift.NewTServerSocketTimeout(i.Config.Addr, i.Config.ClientTimeout)
}

// ServerStarter adapts a Thrift [Instance] to the Go-Spring server lifecycle.
type ServerStarter struct {
	name     string
	instance *Instance
	svr      *thrift.TSimpleServer
}

// NewServerStarter wraps a Thrift [Instance] for the Go-Spring lifecycle. It
// builds the TSimpleServer — the server transport (reading TLS when enabled)
// and the protocol and transport factories — so an instance with no processor
// or a bad TLS block fails here, at construction, rather than when the server
// runs.
func NewServerStarter(name string, instance *Instance) (*ServerStarter, error) {
	addr := instance.Config.Addr
	if instance.Processor == nil {
		return nil, errutil.Explain(nil, "thrift: instance on %s has no processor; the Server bean must bind one", addr)
	}
	transport, err := instance.newTransport()
	if err != nil {
		return nil, err
	}
	protoFactory, err := instance.protocolFactory()
	if err != nil {
		return nil, err
	}
	transFactory, err := instance.transportFactory()
	if err != nil {
		return nil, err
	}
	return &ServerStarter{
		name:     name,
		instance: instance,
		svr:      thrift.NewTSimpleServer4(instance.Processor, transport, transFactory, protoFactory),
	}, nil
}

// Run listens and serves the TSimpleServer once Go-Spring signals readiness.
// Serve blocks until Stop interrupts it.
func (s *ServerStarter) Run(ctx context.Context, sig gs.ReadySignal) error {
	addr := s.instance.Config.Addr
	if err := s.svr.Listen(); err != nil {
		return errutil.Explain(err, "thrift: listen on %s", addr)
	}

	<-sig.TriggerAndWait()

	log.Info(ctx, serverTag, "thrift server starting",
		log.String("name", s.name), log.String("addr", addr))

	if err := s.svr.Serve(); err != nil {
		log.Error(ctx, serverTag, err, "thrift server failed",
			log.String("name", s.name), log.String("addr", addr))
		return errutil.Explain(err, "thrift: serve server %q", s.name)
	}
	return nil
}

// Stop stops the underlying Thrift server. Thrift's Stop interrupts the
// accept loop and waits for in-flight connections; it takes no context, so
// ctx only tags the shutdown log.
func (s *ServerStarter) Stop(ctx context.Context) error {
	log.Info(ctx, serverTag, "thrift server shutting down",
		log.String("name", s.name), log.String("addr", s.instance.Config.Addr))
	return s.svr.Stop()
}

var _ gs.Server = (*ServerStarter)(nil)
