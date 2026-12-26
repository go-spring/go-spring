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
	"net"
	"testing"
	"time"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// TestNewInstance checks the returned instance: the configured settings and
// no processor bound.
func TestNewInstance(t *testing.T) {
	instance, err := NewInstance(newTestConfig("127.0.0.1:0"))
	assert.That(t, err).Nil()
	assert.String(t, instance.Config.Addr).Equal("127.0.0.1:0")
	assert.That(t, instance.Processor).Nil()
	instance.Processor = echoProcessor{}
	assert.That(t, instance.Processor).NotNil()
}

// TestNewInstanceUnknownWireSettings: an unknown protocol or transport name
// fails at construction, not when the server listens.
func TestNewInstanceUnknownWireSettings(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:0")
	cfg.Protocol = "xml"
	_, err := NewInstance(cfg)
	assert.Error(t, err).Matches("unknown thrift protocol")
	cfg = newTestConfig("127.0.0.1:0")
	cfg.Transport = "udp"
	_, err = NewInstance(cfg)
	assert.Error(t, err).Matches("unknown thrift transport")
}

// TestServerStarterRunStop drives the real lifecycle on an ephemeral port:
// Run serves, a raw client performs one "echo" call over binary protocol and
// the configured framed transport, Stop makes Run return nil.
func TestServerStarterRunStop(t *testing.T) {
	addr := freeAddr(t)
	cfg := newTestConfig(addr)
	cfg.Transport = "framed"
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	instance.Processor = echoProcessor{}
	server, err := NewServerStarter("test", instance)
	assert.That(t, err).Nil()

	ctx := context.Background()
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx, firedSignal{}) }()

	// Run listens before it reports readiness; retry the connect briefly.
	var trans thrift.TTransport
	for {
		sock := thrift.NewTSocketConf(addr, nil)
		trans = thrift.NewTFramedTransportConf(sock, nil)
		err = trans.Open()
		if err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("Run returned early: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	prot := thrift.NewTBinaryProtocolFactoryConf(nil).GetProtocol(trans)
	assert.That(t, prot.WriteMessageBegin(ctx, "echo", thrift.CALL, 0)).Nil()
	assert.That(t, writeEchoArgs(ctx, prot, "Hello, Thrift!")).Nil()
	assert.That(t, prot.WriteMessageEnd(ctx)).Nil()
	assert.That(t, prot.Flush(ctx)).Nil()

	name, typ, _, err := prot.ReadMessageBegin(ctx)
	assert.That(t, err).Nil()
	assert.String(t, name).Equal("echo")
	assert.Number(t, typ).Equal(thrift.REPLY)
	got, err := readEchoArgs(ctx, prot)
	assert.That(t, err).Nil()
	assert.String(t, got).Equal("echo: Hello, Thrift!")

	// Stop waits for in-flight connections to finish, so the client must hang
	// up first.
	assert.That(t, trans.Close()).Nil()

	assert.That(t, server.Stop(ctx)).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// TestServerStarterWithoutProcessor: an instance nobody bound a processor to
// fails at construction, naming the Server bean, instead of serving an empty
// server.
func TestServerStarterWithoutProcessor(t *testing.T) {
	instance, err := NewInstance(newTestConfig("127.0.0.1:0"))
	assert.That(t, err).Nil()
	_, err = NewServerStarter("api", instance)
	assert.Error(t, err).Matches("no processor")
}

// TestServerStarterTLSMisconfigured: TLS enabled without a pair fails at
// construction, which builds the server transport. Thrift loads the pair on
// Listen, so a pair that is named but unreadable fails from Run; here none is
// named at all.
func TestServerStarterTLSMisconfigured(t *testing.T) {
	cfg := newTestConfig("127.0.0.1:0")
	cfg.TLS = security.TLSConfig{Enabled: true}
	instance, err := NewInstance(cfg)
	assert.That(t, err).Nil()
	instance.Processor = echoProcessor{}
	_, err = NewServerStarter("tls", instance)
	assert.Error(t, err).Matches("thrift: build TLS")
}

// TestServerStarterStopBeforeRun: Stop is safe on a server whose Run never
// listened, as TSimpleServer.Stop only interrupts the socket and waits for
// in-flight connections.
func TestServerStarterStopBeforeRun(t *testing.T) {
	instance, err := NewInstance(newTestConfig("127.0.0.1:0"))
	assert.That(t, err).Nil()
	instance.Processor = echoProcessor{}
	server, err := NewServerStarter("stop", instance)
	assert.That(t, err).Nil()
	assert.That(t, server.Stop(context.Background())).Nil()
}

// TestServerStarterRunPortInUse: Run listens before it reports readiness, so
// a port that is already held fails Run from Listen and readiness is never
// reported.
func TestServerStarterRunPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	t.Cleanup(func() { _ = ln.Close() })
	instance, err := NewInstance(newTestConfig(ln.Addr().String()))
	assert.That(t, err).Nil()
	instance.Processor = echoProcessor{}

	sig := newProbeSignal(ln.Addr().String())
	server, err := NewServerStarter("busy", instance)
	assert.That(t, err).Nil()
	err = server.Run(context.Background(), sig)
	assert.Error(t, err).Matches("thrift: listen on")
	select {
	case <-sig.fired:
		t.Error("readiness was reported for a port in use")
	default:
	}
}

// TestServerStarterRunListensBeforeReady: the port accepts connections by the
// time Run reports readiness.
func TestServerStarterRunListensBeforeReady(t *testing.T) {
	addr := freeAddr(t)
	instance, err := NewInstance(newTestConfig(addr))
	assert.That(t, err).Nil()
	instance.Processor = echoProcessor{}
	server, err := NewServerStarter("ready", instance)
	assert.That(t, err).Nil()

	sig := newProbeSignal(addr)
	done := make(chan error, 1)
	go func() { done <- server.Run(context.Background(), sig) }()
	select {
	case <-sig.fired:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not report readiness")
	}
	assert.That(t, sig.answers).True()

	assert.That(t, server.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

// probeSignal is a gs.ReadySignal that tries addr once when Run reports
// readiness and fires at once. fired is closed at that moment, and answers
// tells whether the port accepted the connection.
type probeSignal struct {
	addr    string
	fired   chan struct{}
	answers bool
}

func newProbeSignal(addr string) *probeSignal {
	return &probeSignal{addr: addr, fired: make(chan struct{})}
}

func (s *probeSignal) TriggerAndWait() <-chan struct{} {
	conn, err := net.DialTimeout("tcp", s.addr, time.Second)
	s.answers = err == nil
	if err == nil {
		_ = conn.Close()
	}
	close(s.fired)
	ch := make(chan struct{})
	close(ch)
	return ch
}

var _ gs.ReadySignal = (*probeSignal)(nil)

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

var _ gs.ReadySignal = firedSignal{}

// freeAddr asks the kernel for a port that is free right now.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	assert.That(t, ln.Close()).Nil()
	return addr
}

// echoProcessor is a minimal thrift.TProcessor: method "echo" takes a struct
// whose field 1 is a string and replies with a struct whose field 1 echoes it.
// It stands in for the generated processor an application would pass in.
type echoProcessor struct{}

var _ thrift.TProcessor = echoProcessor{}

// ProcessorMap and AddToProcessorMap satisfy thrift.TProcessor; the dispatch
// happens inside Process.
func (echoProcessor) ProcessorMap() map[string]thrift.TProcessorFunction { return nil }

func (echoProcessor) AddToProcessorMap(string, thrift.TProcessorFunction) {}

func (echoProcessor) Process(ctx context.Context, iprot, oprot thrift.TProtocol) (bool, thrift.TException) {
	name, _, seqId, err := iprot.ReadMessageBegin(ctx)
	if err != nil {
		return false, thrift.WrapTException(err)
	}
	if name != "echo" {
		_ = iprot.Skip(ctx, thrift.STRUCT)
		_ = iprot.ReadMessageEnd(ctx)
		x := thrift.NewTApplicationException(thrift.UNKNOWN_METHOD, "Unknown function "+name)
		_ = oprot.WriteMessageBegin(ctx, name, thrift.EXCEPTION, seqId)
		_ = x.Write(ctx, oprot)
		_ = oprot.WriteMessageEnd(ctx)
		_ = oprot.Flush(ctx)
		return false, x
	}
	msg, err := readEchoArgs(ctx, iprot)
	if err != nil {
		return false, thrift.WrapTException(err)
	}
	if err := oprot.WriteMessageBegin(ctx, "echo", thrift.REPLY, seqId); err != nil {
		return false, thrift.WrapTException(err)
	}
	if err := writeEchoArgs(ctx, oprot, "echo: "+msg); err != nil {
		return false, thrift.WrapTException(err)
	}
	if err := oprot.WriteMessageEnd(ctx); err != nil {
		return false, thrift.WrapTException(err)
	}
	return true, thrift.WrapTException(oprot.Flush(ctx))
}

// readEchoArgs reads the args struct (field 1 = string) and the message end.
func readEchoArgs(ctx context.Context, iprot thrift.TProtocol) (string, error) {
	if _, err := iprot.ReadStructBegin(ctx); err != nil {
		return "", err
	}
	var msg string
	for {
		_, typ, id, err := iprot.ReadFieldBegin(ctx)
		if err != nil {
			return "", err
		}
		if typ == thrift.STOP {
			break
		}
		if id == 1 && typ == thrift.STRING {
			if msg, err = iprot.ReadString(ctx); err != nil {
				return "", err
			}
		} else if err = iprot.Skip(ctx, typ); err != nil {
			return "", err
		}
		if err = iprot.ReadFieldEnd(ctx); err != nil {
			return "", err
		}
	}
	if err := iprot.ReadStructEnd(ctx); err != nil {
		return "", err
	}
	return msg, iprot.ReadMessageEnd(ctx)
}

// writeEchoArgs writes a result struct with field 1 = msg.
func writeEchoArgs(ctx context.Context, oprot thrift.TProtocol, msg string) error {
	if err := oprot.WriteStructBegin(ctx, "EchoResult"); err != nil {
		return err
	}
	if err := oprot.WriteFieldBegin(ctx, "message", thrift.STRING, 1); err != nil {
		return err
	}
	if err := oprot.WriteString(ctx, msg); err != nil {
		return err
	}
	if err := oprot.WriteFieldEnd(ctx); err != nil {
		return err
	}
	if err := oprot.WriteFieldStop(ctx); err != nil {
		return err
	}
	return oprot.WriteStructEnd(ctx)
}
