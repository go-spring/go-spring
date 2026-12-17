package StarterKratosGRPC

import (
	"context"
	"errors"
	"sync"

	"github.com/go-kratos/kratos/v2"
	kgrpc "github.com/go-kratos/kratos/v2/transport/grpc"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
	"google.golang.org/grpc"
)

// Server adapts a kratos gRPC server to the Go-Spring server lifecycle: it
// runs the kratos.App that owns the transport server.
// A [Driver] builds it and returns it ready to serve; the standard assembly
// is [DefaultDriver.CreateServer].
type Server struct {
	addr     string
	srv      *kgrpc.Server
	app      *kratos.App
	done     chan struct{}
	stopOnce sync.Once
}

// NewServer builds the transport server and the kratos.App from c — the app
// carrying the service name and the transport server, plus any opts — and
// returns it ready to serve, nothing registered. It is the building block of
// [Driver], and what [DefaultDriver.CreateServer] returns. A driver registers
// routes/services on [Server.GRPC] and installs middleware there; one that
// needs native kratos.Options — a registry (kratos.Registrar), metadata,
// start/stop hooks — calls this with them.
func NewServer(name string, c Config, opts ...kratos.Option) (*Server, error) {
	srv := kgrpc.NewServer(c.ServerOptions()...)
	appOpts := append([]kratos.Option{kratos.Name(c.Name), kratos.Server(srv)}, opts...)
	app := kratos.New(appOpts...)
	log.Debug(context.Background(), log.TagAppDef, "create kratos GRPC server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return &Server{addr: c.Addr, srv: srv, app: app, done: make(chan struct{})}, nil
}

// GRPC returns the native transport server, for registering services inside a
// [Driver].
func (s *Server) GRPC() *kgrpc.Server { return s.srv }

// Run starts the kratos.App once Go-Spring signals readiness. app.Run blocks
// until Stop is called, so it runs in a goroutine while Run parks on done;
// when Stop closes done, Run tears the App down with app.Stop().
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "kratos grpc server starting", log.String("addr", s.addr))
	errCh := make(chan error, 1)
	go func() { errCh <- s.app.Run() }()

	select {
	case err := <-errCh:
		// kratos' gRPC transport reports a graceful stop as
		// grpc.ErrServerStopped; that is the normal end of a stopped server.
		if err == nil || errors.Is(err, grpc.ErrServerStopped) {
			return nil
		}
		log.Error(ctx, log.TagAppDef, err, "kratos grpc app exited with error", log.String("addr", s.addr))
		return errutil.Explain(err, "kratos grpc app exited with error")
	case <-s.done:
		return s.app.Stop()
	}
}

// Stop signals Run to tear down the kratos.App. The teardown itself is driven
// by Run via app.Stop() (which takes no context), so ctx only tags the
// shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		log.Info(ctx, log.TagAppDef, "kratos grpc server shutting down", log.String("addr", s.addr))
		close(s.done)
	})
	return nil
}
