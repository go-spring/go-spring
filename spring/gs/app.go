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

package gs

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"syscall"
	"testing"

	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_app"
	"go-spring.org/spring/gs/internal/gs_bean"
	"go-spring.org/spring/gs/internal/gs_conf"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// inited indicates whether an application has been created.
// Once set to true, it prevents further gs.Provide() calls, so all bean
// definitions are registered before the application is created.
var inited bool

// App defines the configuration interface of a Go-Spring application.
// Methods on App are only valid during application configuration
// and must not be called after the application has started.
type App interface {
	// Property sets a key-value property in the application configuration.
	Property(key string, val string)
	// Provide registers an object or constructor as a bean in the application.
	Provide(objOrCtor any, args ...gs.Arg) *gs_bean.BeanDefinition
}

// AppStarter wraps a gs_app.App and manages its lifecycle.
// It provides methods for initialization, configuration, starting,
// stopping, running, and testing the application.
type AppStarter struct {
	app *gs_app.App
	cfg func(App)
}

// newApp creates a new application instance.
func newApp() *AppStarter {
	inited = true
	installPanicLogging()
	return &AppStarter{app: gs_app.NewApp()}
}

// installPanicLogging routes panics recovered through goutil into the log
// pipeline, unless the application installed its own goutil.OnPanic hook.
func installPanicLogging() {
	goutil.SetOnPanicIfDefault(func(ctx context.Context, info goutil.PanicInfo) {
		log.Error(ctx, log.TagAppDef,
			errutil.Explain(nil, "panic recovered: %v", info.Panic),
			"goroutine panic",
			log.String("stack", string(info.Stack)))
	})
}

// Configure creates a new application and registers a configuration
// function that will be applied before the application starts.
//
// Example:
//
//	gs.Configure(func(app gs.App) {
//	    app.Property("server.port", "8080")
//	    app.Provide(&MyService{})
//	}).Run()
func Configure(cfg func(App)) *AppStarter {
	return newApp().Configure(cfg)
}

// Configure allows you to modify the application configuration.
// Accumulates configuration functions - each call adds to the chain.
// Configuration functions execute in order of registration during startApp().
//
// Important:
//   - Multiple Configure() calls accumulate, not replace
//   - Order matters: earlier configs execute before later ones
//   - All configs run before app.Start() is called
func (s *AppStarter) Configure(cfg func(App)) *AppStarter {
	prev := s.cfg
	s.cfg = func(app App) {
		if prev != nil {
			prev(app)
		}
		cfg(app)
	}
	return s
}

// startApp starts the application lifecycle by printing the banner,
// applying the configuration function, and starting the underlying gs_app.App.
// Returns an error if the application fails to start.
func (s *AppStarter) startApp() error {

	// Print banner
	printBanner()

	log.Info(s.app.Context(), log.TagAppDef, "application starting")

	// Apply user configuration
	if s.cfg != nil {
		s.cfg(s.app)
	}

	log.Debug(s.app.Context(), log.TagAppDef, "configuration applied, starting app")

	// Start application
	if err := s.app.Start(); err != nil {
		err = errutil.Explain(err, "start app failed")
		log.Error(s.app.Context(), log.TagAppDef, err, "start app failed")
		return err
	}

	log.Info(s.app.Context(), log.TagAppDef, "application started successfully")
	return nil
}

// Args returns os.Args[1:] with Go-Spring's command-line properties removed
// ("-D key=value" / "-Dkey=value" / "-D key"; the prefix is overridable with
// GS_ARGS_PREFIX). Every other argument is returned unchanged and in its
// original order, ready for the application's own flag parser:
//
//	flag.CommandLine.Parse(gs.Args())
//	gs.Run()
//
// gs.Run still reads its properties from os.Args itself.
func Args() []string {
	_, rest, _ := gs_conf.SplitCmdArgs()
	return rest
}

// Run creates and starts a new application using default settings.
// Blocks until termination signal is received (SIGINT/SIGTERM).
func Run() {
	newApp().Run()
}

// ListenAndServe creates and starts a new application that serves h on addr
// through a standard net/http server, and blocks until termination signal is
// received (SIGINT/SIGTERM) like [Run]. A nil h serves http.DefaultServeMux.
// The server reads no property: its address is addr, its timeouts are those of
// starter-http/server's defaults, and TLS, middleware and further servers are
// that starter's.
//
// Example:
//
//	http.HandleFunc("/ping", ping)
//	gs.ListenAndServe(":8080", nil)
func ListenAndServe(addr string, h http.Handler) {
	newApp().ListenAndServe(addr, h)
}

// ListenAndServe registers a net/http server on addr as the application's
// Server and runs the application like [AppStarter.Run]: the configuration
// functions apply, the server binds before readiness and serves after it, and
// a termination signal ends the process. A nil h serves http.DefaultServeMux.
func (s *AppStarter) ListenAndServe(addr string, h http.Handler) {
	s.app.Provide(newHTTPServer(addr, h)).As[gs_app.Server]()
	s.Run()
}

// teardown releases everything the application owns. Run and RunTest defer it
// so a failure to start tears down the same way a graceful shutdown does. The
// config providers are closed here as a safety net: the graceful shutdown path
// closes them earlier, while the container is still alive, and closing twice is
// a documented no-op. The context for the stoppers is stripped of cancellation,
// like the servers' Stop: by the time this runs the app context is already
// cancelled, and a stopper that talks to a remote server must still be allowed
// to finish.
func (s *AppStarter) teardown() {
	ctx := context.WithoutCancel(s.app.Context())
	conf.CloseProviders()
	runStoppers(ctx)
	log.Destroy()
}

// exit terminates the process. It is a variable so that what Run does with a
// failed start can be observed from a test instead of ending it.
var exit = os.Exit

// testError reports to the test that the application failed. It is a variable
// for the same reason as exit: what RunTest does with a server failure can be
// observed from a test instead of failing it.
var testError = func(t *testing.T, err error) { t.Error(err) }

// Run starts the application, applies configuration, and waits for
// termination signals (e.g., SIGTERM, Ctrl+C) to trigger a graceful shutdown.
//
// Run has no callback for "the application is up, take over from here", and
// that is deliberate: the entry points stay few. Such a callback would not
// save the wait either. Servers start in goroutines of their own and some
// report readiness before they bind their port, so code that has to act on a
// running server waits on its own terms either way. A program that needs to
// do something after startup waits by itself and then asks for the shutdown —
// cloud/smoke.Run does this with a fixed delay, the example's test, and a
// SIGTERM to its own process. A gs.Runner is not the place for it: runners
// finish before the servers start.
//
// It does not return: a failed start, or a server that fails once the
// application is ready, exits the process with status 1, after the teardown a
// graceful shutdown would run. Logging the error alone is not enough — the
// exit status is what a shell, a smoke script and an orchestrator read, and a
// zero status would report a process that never served, or stopped serving,
// as a success.
func (s *AppStarter) Run() {
	code := 0
	defer func() {
		s.teardown()
		if code != 0 {
			exit(code)
		}
	}()

	// Error has already been logged
	if err := s.startApp(); err != nil {
		code = 1
		return
	}

	// Listen for termination signals in a separate goroutine
	// Handles SIGINT (Ctrl+C) and SIGTERM for graceful shutdown
	goutil.Go(s.app.Context(), func(ctx context.Context) {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
		sig := <-ch
		signal.Stop(ch)
		close(ch)
		log.Info(ctx, log.TagAppDef, "received signal", log.Any("sig", sig))
		s.app.ShutDown(nil)
	}, goutil.InheritCancel)

	// Wait for shutdown to complete
	// Blocks until all servers have stopped and cleanup is done
	s.app.WaitForShutdown()

	// A server failure after readiness ends the application through the same
	// shutdown as a signal; the cause is what tells the two apart.
	if err := s.app.Err(); err != nil {
		code = 1
	}
}

// RunTest runs a test function against a new application, wiring it leniently.
// It creates the object the test function takes — one pointer to a struct —
// registers it as a root bean so the container injects its fields, starts the
// application, calls the test function with the object, and shuts the
// application down. The test fails when the application fails to start or a
// server fails while the test runs.
//
// Example:
//
//	func TestExample(t *testing.T) {
//	    gs.RunTest(t, func(ts *struct {
//	        DB *Database `autowire:""`
//	    }) {
//	        // ts.DB is auto-injected
//	        result := ts.DB.Query(...)
//	        assert.NotNil(t, result)
//	    })
//	}
//
// # Lenient wiring
//
// RunTest sets spring.force-autowire-is-nullable, which loosens the wiring of
// the whole assembly in two ways. Run never sets it, so production is not
// affected.
//
//   - A required dependency that has no bean keeps its zero value instead of
//     failing the wiring. What is not registered, or was dropped by a
//     condition, arrives as nil.
//   - A bean whose constructor fails is kept as its zero value and counted as
//     wired. The error is a "construct bean failed" warning in the log.
//
// This is deliberate. A struct often has to require a dependency, because in
// production a missing one must stop the application from starting, so it
// cannot tag the field "?". In a unit test that dependency may be missing or
// impossible to build — a client that needs real infrastructure — while the
// code under test never touches it. The test cannot edit the struct's tags, so
// RunTest relaxes the assembly for it.
//
// What a test has to keep in mind:
//
//   - nil means "not registered" or "failed to build". The log tells which.
//   - A test asserting that a bean is absent passes for either reason. To
//     prove that its construction was rejected, check for the warning or
//     switch leniency off.
//   - A forgotten "?" cannot be noticed here.
//   - The application collects every Runner, Server and PreStopper bean
//     regardless of what the test asks for, and their construction failures
//     are swallowed the same way.
//
// To wire a test the way production does, set the property back before
// RunTest:
//
//	gs.Configure(func(app gs.App) {
//		app.Property("spring.force-autowire-is-nullable", "false")
//	}).RunTest(t, func(ts *struct { ... }) { ... })
func RunTest(t *testing.T, f any) {
	newApp().RunTest(t, f)
}

// RunTest is [RunTest] on a configured application. See that function for the
// lenient wiring it turns on and for how to switch it off.
func (s *AppStarter) RunTest(t *testing.T, f any) {
	defer s.teardown()

	ft, fv, err := validateRunTestFunc(f)
	if err != nil {
		t.Error(err)
		return
	}
	obj := reflect.New(ft.In(0).Elem())

	// Register the root bean
	s.app.Provide(obj.Interface()).As[Rooter]()

	// Lenient wiring, for the reasons given on [RunTest].
	s.app.Property("spring.force-autowire-is-nullable", "true")

	if err := s.startApp(); err != nil {
		t.Error(err)
		return
	}

	// A server that failed while the test ran fails the test too, whatever the
	// test's own assertions found: they ran against a server that had stopped
	// serving, or was about to.
	defer func() {
		s.app.ShutDown(nil)
		s.app.WaitForShutdown()
		if err := s.app.Err(); err != nil {
			testError(t, err)
		}
	}()

	// Execute the test function
	fv.Call([]reflect.Value{obj})
}

// validateRunTestFunc validates the signature of the test function.
// It checks that the function takes exactly one argument and that the
// argument is a pointer-to-struct. If the function is nil or has an
// invalid signature, it returns an error. If the function is valid, it
// returns the function type and value.
func validateRunTestFunc(f any) (reflect.Type, reflect.Value, error) {
	if f == nil {
		return nil, reflect.Value{}, errutil.Explain(nil, "RunTest requires func(*Struct), got <nil>")
	}

	fv := reflect.ValueOf(f)
	ft := fv.Type()
	if ft.Kind() != reflect.Func {
		return nil, reflect.Value{}, errutil.Explain(nil, "RunTest requires func(*Struct), got %s", ft)
	}
	if fv.IsNil() {
		return nil, reflect.Value{}, errutil.Explain(nil, "RunTest requires non-nil func(*Struct)")
	}
	if ft.NumIn() != 1 {
		return nil, reflect.Value{}, errutil.Explain(nil, "RunTest requires exactly one argument, got %d", ft.NumIn())
	}

	argType := ft.In(0)
	if argType.Kind() != reflect.Pointer || argType.Elem().Kind() != reflect.Struct {
		return nil, reflect.Value{}, errutil.Explain(nil, "RunTest argument must be pointer to struct, got %s", argType)
	}

	return ft, fv, nil
}
