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

// Command example is starter-thrift's example: one configured instance whose
// processor is bound by an application Server bean — the logging processor
// decorator below is the application's own. The app self-asserts real Thrift calls and
// exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/cloud/governance/dataplane/inbound"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	StarterThriftServer "go-spring.org/starter-thrift/server"
	"go-spring.org/starter-thrift/server/examples/basic/idl/proto"
)

func init() {
	// One bean, one instance: the bean carries the entry's name (spring.thrift.api).
	gs.Provide(func() *apiServer { return &apiServer{} }).Name("api").As[StarterThriftServer.Server]()
}

// apiServer binds this example's services on a server built by NewInstance.
// middleware is the application's logging decorator it installed, whose call
// count the self-test reads.
type apiServer struct {
	middleware *loggingProcessor
}

func (s *apiServer) Build(ctx context.Context, name string, config StarterThriftServer.Config,
	_ *inbound.Runtime) (*StarterThriftServer.Instance, error) {
	instance, err := StarterThriftServer.NewInstance(config)
	if err != nil {
		return nil, err
	}
	// The application's logging decorator around the generated processor.
	s.middleware = newLoggingProcessor(proto.NewEchoServiceProcessor(&Controller{}))
	instance.Processor = s.middleware
	return instance, nil
}

// Controller is the EchoService handler. Echo returns the request message
// unchanged, giving the client a deterministic value to assert on.
type Controller struct{}

// Echo satisfies proto.EchoService: it echoes the incoming message back.
func (c *Controller) Echo(ctx context.Context, req *proto.EchoRequest) (*proto.EchoResponse, error) {
	return &proto.EchoResponse{Message: req.Message}, nil
}

// loggingProcessor is the application's own thrift.TProcessor decorator: it
// counts and logs each RPC's method name, then dispatches to the wrapped
// (generated) processor's per-method handler. It is the Thrift equivalent
// of an interceptor.
//
// Note on structure: a naive "read header, log, then call inner.Process"
// pattern is not workable in Thrift Go because inner.Process would read a
// fresh message header from the wire (iprot state is single-shot). The
// idiomatic wrapping therefore reproduces the tiny dispatch loop that the
// generated processor performs, but layered on top of the inner
// processor's ProcessorMap — the outer type still satisfies
// thrift.TProcessor and remains a drop-in decorator.
type loggingProcessor struct {
	inner thrift.TProcessor
	// calls records how many RPCs the decorator observed. Because the example
	// runs the server and the test client in one process, the client can read
	// the count to prove the decorator was invoked per call.
	calls atomic.Int64
}

func newLoggingProcessor(inner thrift.TProcessor) *loggingProcessor {
	return &loggingProcessor{inner: inner}
}

// Process implements thrift.TProcessor.
func (p *loggingProcessor) Process(ctx context.Context, iprot, oprot thrift.TProtocol) (bool, thrift.TException) {
	name, _, seqId, err := iprot.ReadMessageBegin(ctx)
	if err != nil {
		return false, thrift.WrapTException(err)
	}

	n := p.calls.Add(1)
	fmt.Printf("thrift middleware: method=%s seq_id=%d n=%d\n", name, seqId, n)

	if processor, ok := p.inner.ProcessorMap()[name]; ok {
		return processor.Process(ctx, seqId, iprot, oprot)
	}

	// Unknown method: mirror the standard generated behaviour so the
	// wire protocol stays well-formed.
	_ = iprot.Skip(ctx, thrift.STRUCT)
	_ = iprot.ReadMessageEnd(ctx)
	x := thrift.NewTApplicationException(thrift.UNKNOWN_METHOD, "Unknown function "+name)
	_ = oprot.WriteMessageBegin(ctx, name, thrift.EXCEPTION, seqId)
	_ = x.Write(ctx, oprot)
	_ = oprot.WriteMessageEnd(ctx)
	_ = oprot.Flush(ctx)
	return false, x
}

// ProcessorMap forwards to the wrapped processor's dispatch table.
func (p *loggingProcessor) ProcessorMap() map[string]thrift.TProcessorFunction {
	return p.inner.ProcessorMap()
}

// AddToProcessorMap forwards new registrations to the inner processor.
func (p *loggingProcessor) AddToProcessorMap(name string, tpf thrift.TProcessorFunction) {
	p.inner.AddToProcessorMap(name, tpf)
}

func main() {
	smoke.Run(runTest)
}

// runTest exercises the example end-to-end and asserts on the result. On any
// assertion failure it exits non-zero.
//
// The server is configured (conf/app.properties) with compact protocol +
// framed transport, so the client MUST match: it wraps the raw TSocket in
// TFramedTransport and uses TCompactProtocol. A protocol or transport
// mismatch between client and server would deadlock or corrupt reads.
//
// The parameter is what the self-test is given: the address the
// spring.thrift.api entry listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string     `value:"${spring.thrift.api.addr}"`
	API  *apiServer `autowire:"api"`
}) {

	socket := thrift.NewTSocketConf(ts.Addr, nil)
	// Framed transport must match the server's framed transport factory.
	transport := thrift.NewTFramedTransportConf(socket, nil)
	if err := transport.Open(); err != nil {
		smoke.Fail("open transport: %v", err)
	}
	defer transport.Close()

	// Compact protocol must match the server's compact protocol factory.
	client := proto.NewEchoServiceClientFactory(transport, thrift.NewTCompactProtocolFactoryConf(nil))

	// Echo round-trips with two distinct payloads: this proves the wrapped
	// processor forwards correctly across independent calls.
	resp1, err := client.Echo(ctx, &proto.EchoRequest{Message: "Hello, Thrift!"})
	if err != nil {
		smoke.Fail("call Echo (1): %v", err)
	}
	if resp1.Message != "Hello, Thrift!" {
		smoke.Fail("unexpected echo body (1): got %q", resp1.Message)
	}
	resp2, err := client.Echo(ctx, &proto.EchoRequest{Message: "Middleware works!"})
	if err != nil {
		smoke.Fail("call Echo (2): %v", err)
	}
	if resp2.Message != "Middleware works!" {
		smoke.Fail("unexpected echo body (2): got %q", resp2.Message)
	}

	// The application's decorator ran once per RPC, not once at startup.
	if got := ts.API.middleware.calls.Load(); got != 2 {
		smoke.Fail("loggingProcessor fired %d time(s), want 2", got)
	}
}
