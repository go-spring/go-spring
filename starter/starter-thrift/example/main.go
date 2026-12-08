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

// Command example is starter-thrift's example: the application exports the
// server itself and binds its processor through StarterThrift.NewServer. The
// component ships no middleware, so the logging processor decorator below is
// the application's own. The app self-asserts real Thrift calls and exits
// non-zero on failure.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/spring/gs"
	StarterThrift "go-spring.org/starter-thrift"
	"go-spring.org/starter-thrift/example/idl/proto"
)

func init() {
	// The component registers nothing; the application exports the server
	// bean and gates it on the address, like every other gs.Server.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.thrift.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.thrift.server.addr"))
}

// NewServer builds the server from ${spring.thrift.server} and binds the
// example's processor: the application's logging decorator around the
// generated one.
func NewServer(cfg StarterThrift.Config) (*StarterThrift.Server, error) {
	return StarterThrift.NewServer(cfg, newLoggingProcessor(proto.NewEchoServiceProcessor(&Controller{})))
}

// Controller is the EchoService handler. Echo returns the request message
// unchanged, giving the client a deterministic value to assert on.
type Controller struct{}

// Echo satisfies proto.EchoService: it echoes the incoming message back.
func (c *Controller) Echo(ctx context.Context, req *proto.EchoRequest) (*proto.EchoResponse, error) {
	return &proto.EchoResponse{Message: req.Message}, nil
}

// middlewareCallCount records how many times loggingProcessor observed a
// Thrift RPC. Because the example runs the server and the test client in
// one process, the client can read this counter to prove the decorator
// was actually invoked per call.
var middlewareCallCount int64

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

	n := atomic.AddInt64(&middlewareCallCount, 1)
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
	gs.RunSmoke(func() {
		time.Sleep(500 * time.Millisecond)
		runTest()
	}, "Follow the README commands in another terminal.")
}

// runTest exercises the example end-to-end and asserts on the result. On any
// assertion failure it exits non-zero.
//
// The server is configured (conf/app.properties) with compact protocol +
// framed transport, so the client MUST match: it wraps the raw TSocket in
// TFramedTransport and uses TCompactProtocol. A protocol or transport
// mismatch between client and server would deadlock or corrupt reads.
func runTest() {
	ctx := context.Background()

	socket := thrift.NewTSocketConf(appAddr, nil)
	// Framed transport must match the server's framed transport factory.
	transport := thrift.NewTFramedTransportConf(socket, nil)
	if err := transport.Open(); err != nil {
		fail("open transport: %v", err)
	}
	defer transport.Close()

	// Compact protocol must match the server's compact protocol factory.
	client := proto.NewEchoServiceClientFactory(transport, thrift.NewTCompactProtocolFactoryConf(nil))

	// Echo round-trips with two distinct payloads: this proves the wrapped
	// processor forwards correctly across independent calls.
	resp1, err := client.Echo(ctx, &proto.EchoRequest{Message: "Hello, Thrift!"})
	if err != nil {
		fail("call Echo (1): %v", err)
	}
	fmt.Println("Response from server:", resp1.Message)
	if resp1.Message != "Hello, Thrift!" {
		fail("unexpected echo body (1): got %q", resp1.Message)
	}
	resp2, err := client.Echo(ctx, &proto.EchoRequest{Message: "Middleware works!"})
	if err != nil {
		fail("call Echo (2): %v", err)
	}
	fmt.Println("Response from server:", resp2.Message)
	if resp2.Message != "Middleware works!" {
		fail("unexpected echo body (2): got %q", resp2.Message)
	}

	// The application's decorator ran once per RPC, not once at startup.
	if got := atomic.LoadInt64(&middlewareCallCount); got != 2 {
		fail("loggingProcessor fired %d time(s), want 2", got)
	}
}

const appAddr = ":9292"

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

// ----------------------------------------------------------------------------
// Change working directory
// ----------------------------------------------------------------------------

// init sets the working directory of the application to the directory
// where this source file resides.
// This ensures that any relative file operations are based on the source file location,
// not the process launch path.
func init() {
	var execDir string
	_, filename, _, ok := runtime.Caller(0)
	if ok {
		execDir = filepath.Dir(filename)
	}
	if err := os.Chdir(execDir); err != nil {
		panic(err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fmt.Println(workDir)
}
