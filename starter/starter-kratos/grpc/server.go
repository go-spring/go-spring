package StarterKratosGRPC

import (
	"context"
	"github.com/go-kratos/kratos/v2"
	kgrpc "github.com/go-kratos/kratos/v2/transport/grpc"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Server adapts a kratos gRPC server to the Go-Spring server lifecycle: it
// runs the kratos.App that owns the transport server.
type Server struct {
	addr string
	srv  *kgrpc.Server
	app  *kratos.App
	done chan struct{}
}

// NewServer wraps an assembled transport server and the kratos.App that
// serves it in a [Server]. It is how a Driver returns what it built.
func NewServer(cfg Config, srv *kgrpc.Server, app *kratos.App) *Server {
	return &Server{addr: cfg.Addr, srv: srv, app: app, done: make(chan struct{})}
}

// GRPC returns the native transport server, for a Driver that registers its
// services on the standard assembly.
func (s *Server) GRPC() *kgrpc.Server { return s.srv }

// Run starts the kratos.App once Go-Spring signals readiness. app.Run blocks
// until Stop is called, so it runs in a goroutine while Run parks on done;
// when Stop closes done, Run tears the App down with app.Stop().
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
	log.Info(ctx, log.TagAppDef, "kratos grpc server starting", log.String("addr", s.addr))
	errCh := make(chan error, 1)
	go func() { errCh <- s.app.Run() }()

	select {
	case err := <-errCh:
		if err != nil {
			log.Error(ctx, log.TagAppDef, err, "kratos grpc app exited with error")
		}
		return errutil.Explain(err, "kratos grpc app exited with error")
	case <-s.done:
		return s.app.Stop()
	}
}

// Stop signals Run to tear down the kratos.App. The teardown itself is driven
// by Run via app.Stop() (which takes no context), so ctx only tags the
// shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "kratos grpc server shutting down", log.String("addr", s.addr))
	close(s.done)
	return nil
}
