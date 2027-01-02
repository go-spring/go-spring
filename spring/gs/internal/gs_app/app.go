/*
 * Copyright 2024 The Go-Spring Authors.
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

//go:generate gs mock -o=app_mock.go -i=Server

package gs_app

import (
	"context"
	"sync"
	"sync/atomic"

	"go-spring.org/log"
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_bean"
	"go-spring.org/spring/gs/internal/gs_conf"
	"go-spring.org/spring/gs/internal/gs_core"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/goutil"
)

// Rooter marks a bean as an application graph root.
//
// App collects Rooter values to make those beans reachable for dependency
// injection. It does not invoke them or attach any lifecycle behavior to them.
type Rooter any

// Runner defines an interface for components that need to be executed
// after all beans have been injected but before servers start.
//
// Runners are executed synchronously and sequentially during application startup.
// Each Runner must complete quickly and should NOT block indefinitely, as this
// would prevent the application from starting. If a Runner returns an error,
// the application startup process will be terminated immediately.
//
// Typical use cases include:
//   - Database schema initialization
//   - Cache warming
//   - One-time data migration tasks
//   - Application bootstrap logic
type Runner interface {
	Run(ctx context.Context) error
}

// ReadySignal defines an interface for signaling application readiness.
// Servers can use this to indicate when they are ready to accept requests.
//
// A server's Run calls TriggerAndWait once before it returns, whatever happens
// next: the application reports its own readiness only after every server has
// made that call. A Run that returns nil without making it fails the startup.
type ReadySignal interface {
	TriggerAndWait() <-chan struct{}
}

// Server defines the lifecycle of application servers (e.g., HTTP, gRPC).
// It provides methods to start and gracefully stop the server.
//
// Servers are started concurrently in separate goroutines when the application
// runs. Each server is a long-running background process that provides services
// externally. The server must:
//   - Support graceful shutdown via the Stop(ctx) method; ctx is the root
//     context WITHOUT cancellation and WITHOUT a deadline - the app imposes
//     no shutdown timeout, so bounding the shutdown is each server's own
//     responsibility (e.g. context.WithTimeout inside Stop); the context
//     only carries values
//   - Respond to context cancellation for timely cleanup
//   - Signal readiness via ReadySignal before accepting requests
//   - Handle errors appropriately and trigger application shutdown if needed
//
// An error returned once the application is ready is the reason it shuts
// down, and the process then exits with status 1.
//
// When the application shuts down — by signal, or because a server failed
// after readiness — Stop is called on every server, including one whose Run
// returned an error. Stop must therefore be safe even if Run never reached
// serving. An error before readiness stops startup instead, and Stop is not
// called. A Server's cleanup belongs in Stop; do not also register a Destroy
// hook — the container calls Stop on shutdown, so a Destroy hook would run a
// second time after Stop (or without Run on a startup failure).
//
// Typical use cases include:
//   - HTTP servers
//   - gRPC servers
//   - WebSocket servers
//   - TCP/UDP service listeners
type Server interface {
	Run(ctx context.Context, sig ReadySignal) error
	Stop(ctx context.Context) error
}

// PreStopper is an optional interface a bean implements to be told first when
// shutdown begins: PreStop is invoked on every PreStopper — servers included,
// a server being a bean — before any server is stopped, so the bean can stop
// advertising itself or stop producing new work (flip a readiness probe to
// OUT_OF_SERVICE, deregister from discovery, stop a scheduler from firing)
// while in-flight requests keep being served. This is what lets a Kubernetes
// rolling update be lossless: on SIGTERM the readiness probe goes false, the
// endpoint controller removes the pod from Service endpoints, and — after
// whatever drain wait the server itself decides on inside Stop — the servers
// are then actually stopped.
//
// A bean is a PreStopper only by being exported as one (As[PreStopper]()),
// like any other interface it is injected by; having a PreStop method is not
// enough. The application collects them as it collects Runners and Servers,
// so an exported PreStopper is wired even when no other bean depends on it.
//
// PreStop is a flag flip, not a release: it must return promptly and must not
// close anything. Resources go to the bean's destroy hook, which runs after
// the servers have stopped. PreStoppers are independent and run in no defined
// order relative to one another; one must not wait for another.
//
// The three shutdown hooks, in the order they run: PreStopper (per bean,
// before the servers stop) -> destroy hook (per bean, reverse dependency
// order, after the servers stopped) -> RegisterStopper (process-global, after
// the container closed, so a global can flush what the drain produced).
type PreStopper interface {
	PreStop(ctx context.Context)
}

// currentApp holds the application that the package-level RefreshProperties
// facade delegates to. App.Start stores itself here, so infrastructure that
// lives outside the IoC container (config providers registered before the
// container exists, watch goroutines) can trigger property refresh without
// bean injection. The latest started app wins; gs.RunTest swap is implicit
// because each test's app stores itself on Start.
var currentApp atomic.Pointer[App]

// RefreshProperties refreshes the properties of the running application and
// propagates the changes to the IoC container. It returns an error when no
// app has started yet (or ever, e.g. in unit tests that never call Run).
// ctx carries the trigger's fields (see App.RefreshProperties); every log line
// the refresh round emits names what it is about.
func RefreshProperties(ctx context.Context) error {
	if app := currentApp.Load(); app != nil {
		return app.RefreshProperties(ctx)
	}
	return errutil.Explain(nil, "no running app, cannot refresh properties")
}

// AppStarted reports whether the running application has finished wiring its
// IoC container. Check it before calling RefreshProperties to avoid the
// "app not started yet" error, e.g. from a watch goroutine that may fire
// during startup.
func AppStarted() bool {
	return currentApp.Load() != nil && currentApp.Load().Started()
}

// App represents the core application, managing its lifecycle,
// configuration, and dependency injection. It serves as the central
// coordinator for:
//   - Bean registration and wiring via the IoC container
//   - Configuration loading and hot-refreshing
//   - Root component collection through Rooter, Runner, and Server
//   - Runner and Server lifecycle management
//   - Graceful shutdown orchestration
type App struct {
	c      *gs_core.Container // IoC container
	p      *gs_conf.AppConfig // Application configuration
	ctx    context.Context    // Root context for managing cancellation
	cancel context.CancelFunc // Function to cancel the root context
	wg     sync.WaitGroup     // WaitGroup to track running servers

	Rooters     []Rooter     `autowire:"?"`
	Runners     []Runner     `autowire:"?"`
	Servers     []Server     `autowire:"?"`
	PreStoppers []PreStopper `autowire:"?"`

	// started is set to true after the IoC container has been fully wired
	// (app.c.Refresh returned successfully). RefreshProperties refuses to
	// run before this flag is set to avoid operating on a partially-wired
	// container.
	started atomic.Bool

	// refreshMu serializes RefreshProperties calls: each refresh reads all
	// sources only after acquiring the lock, so a slower older refresh can
	// never overwrite a newer snapshot.
	refreshMu sync.Mutex

	// stopped and stopErr record why the application is shutting down.
	// A termination signal and a failing server end it the same way, through
	// the cancelled root context; whichever arrived first is the cause.
	stopMu  sync.Mutex
	stopped bool
	stopErr error
}

// NewApp creates a new App instance with an initialized root context.
func NewApp() *App {
	// nolint: staticcheck
	ctx, cancel := context.WithCancel(log.RootFields())
	return &App{
		c:      gs_core.New(),
		p:      gs_conf.NewAppConfig(),
		ctx:    ctx,
		cancel: cancel,
	}
}

// Context returns the root context for the application.
func (app *App) Context() context.Context {
	return app.ctx
}

// Started reports whether the application has finished wiring its IoC container
// (app.c.Refresh returned). Callers of RefreshProperties can check this first to
// avoid the "app not started yet" error, e.g. when a Runner runs during startup,
// before Started becomes true.
func (app *App) Started() bool {
	return app.started.Load()
}

// Property sets an app-level property in the application's configuration.
// This method allows programmatic configuration during initialization.
func (app *App) Property(key string, val string) {
	app.p.Properties.Set(key, val)
}

// Provide registers a new bean definition in the IoC container.
// The parameter can be either an existing instance or a constructor function.
// Additional arguments can be passed for dependency injection.
func (app *App) Provide(objOrCtor any, args ...gs.Arg) *gs_bean.BeanDefinition {
	return app.c.Provide(objOrCtor, args...).Caller(2)
}

// RefreshProperties reloads application properties from all sources
// and propagates the changes to the IoC container, enabling hot configuration updates.
//
// This method triggers a complete configuration refresh:
//  1. Reloads configuration from all sources (files, env vars, cmd args)
//  2. Merges configurations according to priority rules
//  3. Propagates changes to the IoC container
//  4. Updates all dynamic fields (gs.Dync[T]) automatically
//
// Thread safety:
//   - This method is thread-safe and can be called from any goroutine
//   - Concurrent calls are serialized: a refresh reads all sources after
//     acquiring the lock, so a slower older refresh can never overwrite a
//     newer snapshot (without serialization, refresh A could read sources
//     before refresh B, apply after B, and leave stale properties active
//     until the next change)
//   - Each dynamic field is swapped atomically; separate fields are swapped
//     one by one after every field validates
//   - If validation fails, no partial updates are applied
//
// The refresh runs on the application's own context and is bounded by its
// lifetime. The fields ctx carries (the trigger's identity, e.g. trace_id)
// are re-rooted onto that context, so the whole round's logs name what it is
// about; ctx may be nil.
func (app *App) RefreshProperties(ctx context.Context) error {
	if !app.started.Load() {
		return errutil.Explain(nil, "app not started yet, cannot refresh properties")
	}
	app.refreshMu.Lock()
	defer app.refreshMu.Unlock()
	// The refresh runs on the application's own context — bounded by the
	// application's lifetime, so a refresh in flight when the app shuts down
	// is aborted — with the trigger's fields re-rooted onto it, since the
	// refresh cannot be derived from the trigger's context without losing
	// that bound.
	ctx = log.WithFields(app.ctx, log.CarriedFields(ctx)...)
	p, err := app.p.Refresh(ctx)
	if err != nil {
		return err
	}
	return app.c.RefreshProperties(ctx, p)
}

// initLog initializes the application's logging system based on configuration.
// It configures the global logger if the "logging" section exists in the
// provided configuration storage. When no "logging" section is present,
// the application uses the default logging configuration.
func (app *App) initLog(p flatten.Storage) error {
	const loggingKey = "logging"
	if !p.Exists(loggingKey) { // no logging
		return nil
	}
	log.Debug(app.ctx, log.TagAppDef, "initializing logging system from configuration")
	s := flatten.NewPrefixedStorage(p, loggingKey+".")
	return log.Refresh(s)
}

// Start initializes and launches the application.
// The startup sequence is:
//  1. Install this app as the target of the package-level RefreshProperties
//     facade
//  2. Refresh application properties from all sources
//  3. Initialize logging system
//  4. Refresh the IoC container with App as the graph root, wiring Rooter,
//     Runner, Server, and other dependencies reachable from App
//  5. Execute all Runner beans sequentially
//  6. Start all configured servers in separate goroutines
//     - Each server signals readiness via ReadySignal
//     - If a server panics, returns an error, or returns nil without calling
//     sig.TriggerAndWait, ReadySignal is intercepted
//     and the application initiates a graceful shutdown
//  8. Wait until all servers signal readiness or intercept occurs
func (app *App) Start() (err error) {

	currentApp.Store(app)

	// A failed start skips WaitForShutdown, so close the providers here; a
	// provider that already loaded may have installed watchers or listeners.
	defer func() {
		if err != nil {
			conf.CloseProviders()
		}
	}()

	// Load and refresh application properties
	p, err := app.p.Refresh(app.ctx)
	if err != nil {
		return err
	}

	// Initialize logger
	if err = app.initLog(p); err != nil {
		return err
	}

	// Refresh IoC container to wire all beans
	var roots []*gs_bean.BeanDefinition
	roots = append(roots, gs_bean.NewBean(app))
	if err = app.c.Refresh(app.ctx, p, roots); err != nil {
		return err
	}

	// Mark the app as started so RefreshProperties is allowed.
	app.started.Store(true)

	// Execute all Runner beans sequentially
	for _, r := range app.Runners {
		if err = r.Run(app.ctx); err != nil {
			return err
		}
	}

	// Start all configured servers
	if len(app.Servers) > 0 {
		sig := NewReadySignal() // Coordinate readiness across servers
		for _, svr := range app.Servers {
			app.wg.Add(1)
			svrSig := sig.Add()
			goutil.Go(app.ctx, func(ctx context.Context) {
				defer app.wg.Done()
				defer func() {
					// Recover from server panics and trigger shutdown
					if r := recover(); r != nil {
						svrSig.Intercept()
						app.ShutDown(errutil.Explain(nil, "server panicked: %v", r))
						panic(r) // re-panic so goutil.Go can handle it
					}
				}()
				err := svr.Run(ctx, svrSig)
				if err == nil && !svrSig.Done() {
					err = errutil.Explain(nil, "server %T returned without calling sig.TriggerAndWait()", svr)
				}
				if err != nil {
					// Intercept comes first: a server that reported readiness
					// and failed right after has a head start of only a few
					// instructions on Start, which is about to read the flag.
					svrSig.Intercept()
					log.Error(ctx, log.TagAppDef, err, "server serve error")
					app.ShutDown(err)
				} else {
					log.Info(ctx, log.TagAppDef, "server closed")
				}
			}, goutil.InheritCancel)
		}

		// Wait until all servers signal readiness
		sig.Wait()
		sig.Close()
		if sig.Intercepted() {
			log.Info(app.ctx, log.TagAppDef, "server intercepted")
			return errutil.Explain(nil, "server intercepted")
		}
		log.Info(app.ctx, log.TagAppDef, "ready to serve requests")
	}
	return nil
}

// WaitForShutdown blocks until the application is signaled to shut down.
// After shutdown is triggered:
//  1. Every bean exported as a PreStopper — servers included — is told first
//  2. All servers are stopped concurrently
//  3. Waits for all server goroutines to complete
//  4. Closes the IoC container
//
// Process-global cleanup (gs.RegisterStopper stoppers, which include the logging
// system) is NOT done here: it lives in the top-level defer in Run/RunTest so the
// same cleanup also covers the Start-failure path that never reaches here. The
// defer runs right after this returns, preserving the intended sequence:
// pre-stop -> servers stop -> container closes -> stoppers flush (log last).
func (app *App) WaitForShutdown() {
	// Block until the root context is cancelled
	<-app.ctx.Done()

	// Graceful drain: every PreStopper flips to "stopping" before we stop
	// serving, so drain-aware servers stop advertising readiness (e.g.
	// actuator /readiness -> OUT_OF_SERVICE) while in-flight requests keep
	// being served. The app imposes no delay and no timeout here: how long to
	// wait for load balancers to de-route, and how long shutdown may take,
	// are decided by each server itself (inside its Stop).
	drainCtx := context.WithoutCancel(app.ctx)
	for _, preStop := range app.PreStoppers {
		preStop.PreStop(drainCtx)
	}

	// Stop all servers concurrently. The context passed to Stop is the root
	// context without cancellation and without a deadline: it only carries
	// values, never cancellation.
	stopCtx := context.WithoutCancel(app.ctx)
	var stopWg sync.WaitGroup
	for _, svr := range app.Servers {
		stopWg.Add(1)
		goutil.Go(app.ctx, func(ctx context.Context) {
			defer stopWg.Done()
			var err error
			err = svr.Stop(stopCtx)
			if err != nil {
				log.Error(ctx, log.TagAppDef, err, "shutdown server failed")
			}
		}, goutil.DetachCancel)
	}

	// Wait indefinitely for all servers and their goroutines to stop. The app
	// imposes no timeout: each server bounds its own shutdown (e.g. inside
	// Stop); a server that hangs hangs the process, by design.
	stopWg.Wait()
	app.wg.Wait()

	// Stop config providers before the container goes away: their watchers and
	// listeners call RefreshProperties, and an app that is mid-close must not be
	// refreshed. This is also what releases the resources a provider acquired
	// while loading (see provider.Provider). Closing is synchronous and takes no
	// context, so it cannot be cut short by the very cancellation that started
	// the shutdown.
	conf.CloseProviders()

	// The container is closed under the same context the servers were stopped
	// with: the application's values without its cancellation.
	app.c.Close(stopCtx)
	// Detach from the package-level RefreshProperties facade so a shut-down
	// app never receives refreshes (e.g. between two gs.RunTest runs in the
	// same test binary). CompareAndSwap: a newer app may already have taken
	// over the facade.
	currentApp.CompareAndSwap(app, nil)
	log.Info(app.ctx, log.TagAppDef, "shutdown complete")
}

// ShutDown initiates a graceful shutdown of the application and cancels the
// root context. cause is nil when a termination signal ends it, and the
// failure of the server that brought it down otherwise.
//
// Whichever shutdown starts first is the reason the application stopped; a
// later call changes nothing. A signal that arrives while a failed server is
// already bringing the application down is not why it stopped, and a server
// that returns an error because the shutdown cancelled it has not failed.
func (app *App) ShutDown(cause error) {
	app.stopMu.Lock()
	defer app.stopMu.Unlock()
	if app.stopped {
		return
	}
	app.stopped, app.stopErr = true, cause
	if cause == nil {
		log.Info(app.ctx, log.TagAppDef, "shutting down")
	} else {
		log.Error(app.ctx, log.TagAppDef, cause, "shutting down on server failure")
	}
	app.cancel()
}

// Err reports why the application stopped: nil when a termination signal
// ended it, otherwise the failure of the server that brought it down.
func (app *App) Err() error {
	app.stopMu.Lock()
	defer app.stopMu.Unlock()
	return app.stopErr
}
