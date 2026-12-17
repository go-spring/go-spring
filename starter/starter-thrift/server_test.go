package StarterThrift

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
)

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

var _ gs.ReadySignal = firedSignal{}

// freeAddr grabs an ephemeral port the server can bind.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// echoProcessor is a minimal thrift.TProcessor: method "echo" takes a struct
// whose field 1 is a string and replies with a struct whose field 1 echoes it.
// It stands in for the generated processor an application would pass in.
type echoProcessor struct{}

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

var ctx = context.Background()

// TestServerLifecycle drives the real lifecycle on an ephemeral port: Run
// serves, a raw client performs one "echo" call over binary protocol and the
// configured framed transport, Stop makes Run return nil.
func TestServerLifecycle(t *testing.T) {
	addr := freeAddr(t)
	s, err := DefaultDriver{}.CreateServer(context.Background(), "test", Config{Addr: addr, Transport: "framed"})
	assert.That(t, err).Nil()
	s.SetProcessor(echoProcessor{})

	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background(), firedSignal{}) }()

	// Serve binds the listener after Run starts; retry the connect briefly.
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

	assert.That(t, s.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

// TestDefaultDriverCreateServer: the standard assembly returns a server with
// no processor bound; a driver binds one after CreateServer returns.
func TestDefaultDriverCreateServer(t *testing.T) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	assert.That(t, svr.Processor()).Nil()
	svr.SetProcessor(echoProcessor{})
	assert.That(t, svr.Processor()).NotNil()
}

// TestNewServerDispatch: the gs entry hands the injected Driver the entry's
// name and Config and returns the Driver's server; a nil return and a Driver
// error are construction errors.
func TestNewServerDispatch(t *testing.T) {
	var gotName, gotAddr string
	d := driverFunc(func(_ context.Context, name string, c Config) (*Server, error) {
		gotName, gotAddr = name, c.Addr
		return &Server{}, nil
	})
	s, err := newServer(&gs.ContextProvider{Context: context.Background()}, "api", Config{Addr: ":8000"}, d)
	assert.That(t, err).Nil()
	assert.That(t, s).NotNil()
	assert.String(t, gotName).Equal("api")
	assert.String(t, gotAddr).Equal(":8000")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, "api", Config{Addr: ":8000"}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, nil
	}))
	assert.Error(t, err).Matches("nil server")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, "api", Config{Addr: ":8000"}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, errors.New("boom")
	}))
	assert.Error(t, err).Matches("boom")
}

// driverFunc adapts a function to the Driver interface for tests.
type driverFunc func(ctx context.Context, name string, c Config) (*Server, error)

func (f driverFunc) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	return f(ctx, name, c)
}

// TestRunWithoutProcessor: a driver that binds nothing fails at Run, naming
// the instance, instead of serving an empty server.
func TestRunWithoutProcessor(t *testing.T) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	err = svr.Run(context.Background(), firedSignal{})
	assert.Error(t, err).Matches("no processor")
}
