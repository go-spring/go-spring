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
	"flag"
	"fmt"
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
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
)

// inited indicates whether the application has been initialized.
// Once set to true, it prevents further gs.Provide() calls during runtime
// to ensure all bean definitions are registered during package initialization phase.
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
	return &AppStarter{app: gs_app.NewApp()}
}

// Web creates a new application and controls its built-in HTTP server.
// The server is enabled by default; Web(false) disables it by setting the
// "spring.http.server.enabled" property to "false" (useful for pure CLI
// or worker processes with no HTTP endpoints). Web(true) keeps the default.
func Web(enable bool) *AppStarter {
	return Configure(func(app App) {
		if !enable {
			app.Property("spring.http.server.enabled", "false")
		}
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

	log.Debug(s.app.Context(), log.TagAppDef, "configuration applied, starting app", nil)

	// Start application
	if err := s.app.Start(); err != nil {
		err = errutil.Explain(err, "start app failed")
		log.Error(s.app.Context(), log.TagAppDef, err, "start app failed")
		return err
	}

	log.Info(s.app.Context(), log.TagAppDef, "application started successfully")
	return nil
}

// Validate creates a new application and verifies its wiring graph without
// constructing beans or starting servers. It is the package-level counterpart
// of [Configure]...Validate(), used from a test to check the package's global
// wiring in milliseconds.
//
// Validate is one-shot: it is a preflight for [Run], not a step in front of it.
// Do not call Run on the same process/AppStarter afterwards — the validation
// pass already claimed the graph.
func Validate() error {
	return newApp().Validate()
}

// Validate applies the configured properties/beans and verifies the wiring
// graph without constructing beans or starting servers. Config files are loaded
// exactly as [AppStarter.Run] would load them, so conditions and bindings see
// the same values; no constructor, Init callback, Runner or Server runs.
//
// A Validate error covers the graph only: missing or ambiguous beans, cycles,
// unknown configuration keys and unmet conditions. A constructor that fails at
// runtime (connection refused, invalid credential) is outside its boundary.
func (s *AppStarter) Validate() error {
	if s.cfg != nil {
		s.cfg(s.app)
	}
	s.app.Provide(&ContextProvider{s.app.Context()})
	defer conf.CloseProviders()
	return s.app.Validate()
}

// Run creates and starts a new application using default settings.
// Blocks until termination signal is received (SIGINT/SIGTERM).
func Run() {
	newApp().Run()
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

// Run starts the application, applies configuration, and waits for
// termination signals (e.g., SIGTERM, Ctrl+C) to trigger a graceful shutdown.
//
// It does not return: a start failure exits the process with status 1, after
// the teardown a graceful shutdown would run. Logging the error alone is not
// enough — the exit status is what a shell, a smoke script and an orchestrator
// read, and returning normally would report a process that never served as a
// success.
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
		s.app.ShutDown()
	}, goutil.InheritCancel)

	// Wait for shutdown to complete
	// Blocks until all servers have stopped and cleanup is done
	s.app.WaitForShutdown()
}

// RunTest runs a test function using a new application instance.
// Convenience wrapper that creates a fresh AppStarter for testing.
//
// Parameters:
//   - t: Testing.T instance for test reporting and failure handling
//   - f: Test function accepting exactly one pointer-to-struct argument
//
// Requirements:
//   - Test function signature: func(*TestStruct)
//   - TestStruct fields can use autowire/value tags for injection
//   - Struct is registered as root bean with full dependency injection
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
func RunTest(t *testing.T, f any) {
	newApp().RunTest(t, f)
}

// RunTest runs a user-defined test function with an auto-created test object.
// It extracts the test object type from the test function parameter, creates
// the test object, registers it as a root bean, initializes the application,
// starts the application, executes the test, and ensures graceful shutdown.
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

	// Force autowire to be nullable
	s.app.Property("spring.force-autowire-is-nullable", "true")

	if err := s.startApp(); err != nil {
		t.Error(err)
		return
	}

	defer func() {
		s.app.ShutDown()
		s.app.WaitForShutdown()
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

// RunSmoke runs an example's self-asserting smoke function f. It parses the
// example's flags and starts the application like Run. Run blocks, so f runs
// in its own goroutine; when f returns the process is sent SIGTERM, which
// Run's signal handler turns into a graceful shutdown and a zero exit code.
// f reports failure itself by exiting non-zero.
//
// -manual skips f and keeps the application running for interactive
// verification, printing manualHint after "Server is running. " so the
// example can point at its own URLs.
func RunSmoke(f func(), manualHint string) {
	manual := flag.Bool("manual", false, "run in manual verification mode (server stays up)")
	flag.Parse()

	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")

	if *manual {
		fmt.Println("=== Manual verification mode ===")
		fmt.Println("Server is running. " + manualHint)
		fmt.Println("Press Ctrl+C to stop.")
	} else {
		go func() {
			f()
			// Through Run's signal handler, so the application shuts down
			// gracefully instead of being killed.
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}()
	}
	Run()
}
