package StarterKratosHTTP

import (
	"context"

	"github.com/go-kratos/kratos/v2"
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-spring.org/log"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/errutil"
)

// RegisterFunc registers the application's routes/services on this server,
// after the starter has built the transport server and the kratos.App that
// serves it, and before it serves. It is required: a configured entry without
// a RegisterFunc bean fails at dependency resolution instead of being silently
// skipped.
//
// It is called once per ${spring.kratos-http.<name>} entry, and name is that
// entry's name. Which bean an entry uses is explicit config, never a naming
// convention: the entry's ${register-func} key names it, and an empty key means
// the single RegisterFunc bean in the container (an error once several are
// registered). A single bean therefore serves every instance when its function
// dispatches on the name it is handed:
//
//	gs.Provide(func() StarterKratosHTTP.RegisterFunc {
//		return func(name string, s *StarterKratosHTTP.Server) error {
//			s.HTTP().Handle("/ping", http.MethodGet, ping)
//			return nil
//		}
//	})
//
// The transport server is built from [Config] (address, network, timeout).
type RegisterFunc func(name string, s *Server) error

// OptionsFunc contributes native kratos.Option values to the kratos.App that
// serves this instance — the construction seam for registries
// (kratos.Registrar), metadata, start/stop hooks and the like. The starter
// registers a no-op default; an application bean of the same type replaces it
// (OnMissingBean). An error stops construction.
//
// Middleware is not an app option in kratos: install it on the native transport
// server inside [RegisterFunc] with s.HTTP().Use.
type OptionsFunc func(c Config) ([]kratos.Option, error)

// Server adapts a kratos HTTP server to the Go-Spring server lifecycle: it
// runs the kratos.App that owns the transport server.
type Server struct {
	addr string
	srv  *khttp.Server
	app  *kratos.App
	done chan struct{}
}

var _ gs.Server = (*Server)(nil)

// newServer builds the transport server and the kratos.App from c — the app
// carrying only the service name — hands them to the application's
// [RegisterFunc], and returns the result ready to serve.
//
// An error from [RegisterFunc] is a construction error, so a failing
// registration stops startup instead of surfacing on the first request.
func newServer(name string, c Config, opt OptionsFunc, r RegisterFunc) (*Server, error) {
	extra, err := opt(c)
	if err != nil {
		return nil, errutil.Explain(err, "kratos http: build app options")
	}
	srv := khttp.NewServer(c.ServerOptions()...)
	appOpts := append([]kratos.Option{kratos.Name(c.Name), kratos.Server(srv)}, extra...)
	app := kratos.New(appOpts...)
	s := &Server{addr: c.Addr, srv: srv, app: app, done: make(chan struct{})}
	if err := r(name, s); err != nil {
		return nil, errutil.Explain(err, "kratos http: register on server %q", name)
	}
	log.Debug(context.Background(), log.TagAppDef, "create kratos HTTP server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return s, nil
}

// HTTP returns the native transport server, for registering routes/services
// inside a [RegisterFunc].
func (s *Server) HTTP() *khttp.Server { return s.srv }

// Run starts the kratos.App once Go-Spring signals readiness. app.Run blocks
// until Stop is called, so it runs in a goroutine while Run parks on done;
// when Stop closes done, Run tears the App down with app.Stop().
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	<-sig.TriggerAndWait()
	// The listening address rides on the context: every line this server logs
	// about its own lifecycle carries it without repeating it.
	ctx = log.WithFields(ctx, log.String("addr", s.addr))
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
		log.Error(ctx, log.TagAppDef, err, "kratos http app exited with error")
		return errutil.Explain(err, "kratos http app exited with error")
	case <-s.done:
		return s.app.Stop()
	}
}

// Stop signals Run to tear down the kratos.App. The teardown itself is driven
// by Run via app.Stop() (which takes no context), so ctx only tags the
// shutdown log.
func (s *Server) Stop(ctx context.Context) error {
	log.Info(ctx, log.TagAppDef, "kratos http server shutting down", log.String("addr", s.addr))
	close(s.done)
	return nil
}
