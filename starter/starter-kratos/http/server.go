package StarterKratosHTTP

import (
	"context"
	"sync"

	"github.com/go-kratos/kratos/v2"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// Server adapts a kratos HTTP server to the Go-Spring server lifecycle: it
// runs the kratos.App that owns the transport server.
// A [Driver] builds it and returns it ready to serve; the standard assembly
// is [DefaultDriver.CreateServer].
type Server struct {
	addr     string
	srv      *khttp.Server
	app      *kratos.App
	done     chan struct{}
	stopOnce sync.Once
}

// NewServer builds the transport server and the kratos.App from c — the app
// carrying the service name and the transport server, plus any opts — and
// returns it ready to serve, nothing registered. It is the building block of
// [Driver], and what [DefaultDriver.CreateServer] returns. A driver registers
// routes/services on [Server.HTTP] and installs middleware there; one that
// needs native kratos.Options — a registry (kratos.Registrar), metadata,
// start/stop hooks — calls this with them.
func NewServer(name string, c Config, opts ...kratos.Option) (*Server, error) {
	srv := khttp.NewServer(c.ServerOptions()...)
	appOpts := append([]kratos.Option{kratos.Name(c.Name), kratos.Server(srv)}, opts...)
	app := kratos.New(appOpts...)
	log.Debug(context.Background(), log.TagAppDef, "create kratos HTTP server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return &Server{addr: c.Addr, srv: srv, app: app, done: make(chan struct{})}, nil
}

// HTTP returns the native transport server, for registering routes/services
// inside a [HTTP](Driver).
func (s *Server) HTTP() *khttp.Server { return s.srv }

// Run starts the kratos.App once Go-Spring signals readiness. app.Run blocks
// until Stop is called, so it runs in a goroutine while Run parks on done;
// when Stop closes done, Run tears the App down with app.Stop().
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	log.Info(ctx, log.TagAppDef, "kratos http server starting", log.String("addr", s.addr))
	errCh := make(chan error, 1)
	go func() { errCh <- s.app.Run() }()

	select {
	case err := <-errCh:
		// A server that exited because it was shut down is a normal end, not a
		// failure; kratos may surface that as http.ErrServerClosed.
		if err == nil || errutil.IsServerClosed(err) {
			return nil
		}
		log.Error(ctx, log.TagAppDef, err, "kratos http app exited with error", log.String("addr", s.addr))
		return errutil.Explain(err, "kratos http app exited with error")
	case <-s.done:
		return s.app.Stop()
	}
}

// Stop signals Run to tear down the kratos.App. The teardown itself is driven
// by Run via app.Stop() (which takes no context), so ctx only tags the
// shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		log.Info(ctx, log.TagAppDef, "kratos http server shutting down", log.String("addr", s.addr))
		close(s.done)
	})
	return nil
}
