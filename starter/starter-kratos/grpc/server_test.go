package StarterKratosGRPC

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v2"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/emptypb"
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

// echoService is a hand-written ServiceDesc so the test needs no generated
// code. kratos' grpc server already registers grpc.health.v1.Health itself,
// so the stock health service cannot stand in for "a service the application
// registered through the hook".
type echoSvc struct{}

func (echoSvc) Echo(context.Context, *emptypb.Empty) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

var echoService = grpc.ServiceDesc{
	ServiceName: "test.Echo",
	HandlerType: (*interface {
		Echo(context.Context, *emptypb.Empty) (*emptypb.Empty, error)
	})(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Echo",
		Handler: func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
			in := new(emptypb.Empty)
			if err := dec(in); err != nil {
				return nil, err
			}
			if interceptor == nil {
				return in, nil
			}
			info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/test.Echo/Echo"}
			handler := func(ctx context.Context, req interface{}) (interface{}, error) {
				return req.(*emptypb.Empty), nil
			}
			return interceptor(ctx, in, info, handler)
		},
	}},
}

// TestServerEcho starts a real kratos gRPC transport server on an ephemeral
// port, registers a service through the hook and checks a real client call
// lands on it.
func TestServerEcho(t *testing.T) {
	addr := freeAddr(t)
	svr, err := newServer("test", Config{Addr: addr}, noopOptions, func(_ string, s *Server) error {
		s.GRPC().RegisterService(&echoService, echoSvc{})
		return nil
	})
	assert.That(t, err).Nil()
	assert.That(t, svr.app).NotNil()

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()
	defer func() {
		_ = svr.Stop(context.Background())
		select {
		case err := <-done:
			assert.That(t, err).Nil()
		case <-time.After(5 * time.Second):
			t.Fatal("server did not stop")
		}
	}()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	assert.That(t, err).Nil()
	defer conn.Close()

	// kratos binds the listener inside app.Run; retry until it answers.
	for range 100 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = conn.Invoke(ctx, "/test.Echo/Echo", &emptypb.Empty{}, &emptypb.Empty{})
		cancel()
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assert.That(t, err).Nil()
}

// noopOptions adds nothing to the kratos.App.
func noopOptions(Config) ([]kratos.Option, error) { return nil, nil }
