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

// Tests for app.go: app bootstrapping, Configure/Web, RunTest and its
// signature validation, and the Start-failure shutdown path.

package gs

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sync/atomic"
	"testing"

	"go-spring.org/spring/conf"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/testing/assert"
)

func init() {
	Provide(func() *GlobalService {
		return &GlobalService{}
	})
}

type GlobalService struct {
	Name string `value:"${name:=global}"`
}

// contextArgProbe receives the startup context through a marked constructor
// parameter.
type contextArgProbe struct {
	got context.Context
}

// TestContextArgInjectsStartupContext proves a constructor explicitly bound
// with ContextArg receives the application root context.
func TestContextArgInjectsStartupContext(t *testing.T) {
	probe := &contextArgProbe{}
	Configure(func(g App) {
		g.Provide(func(ctx context.Context) *contextArgProbe {
			probe.got = ctx
			return probe
		}, ContextArg()).As[Rooter]()
	}).RunTest(t, func(*struct{}) {
		assert.That(t, probe.got != nil).True()
		assert.That(t, probe.got.Err()).Nil()
	})
}

// closeRecorderProvider is a config provider that only counts its Close calls,
// used to prove the runtime releases providers on shutdown.
type closeRecorderProvider struct {
	closes atomic.Int32
}

func (p *closeRecorderProvider) Load(ctx context.Context, optional bool, source string, _ flatten.Storage) (map[string]string, error) {
	return nil, nil
}

func (p *closeRecorderProvider) Close() {
	p.closes.Add(1)
}

// TestRunTestClosesConfigProviders proves the shutdown path reaches the config
// providers: a provider registered in init() is closed when the application
// stops, so its watchers and listeners do not outlive the app (which matters
// when a process runs several instances, e.g. sequential gs.RunTest runs).
//
// Two closes are expected, not one: the graceful shutdown path closes the
// providers while the container is still alive, and the deferred safety net
// (which covers a failed start) closes them again. Closing twice must stay
// harmless — that is part of the Provider contract.
func TestRunTestClosesConfigProviders(t *testing.T) {
	p := &closeRecorderProvider{}
	conf.RegisterProvider("close-recorder", p)

	RunTest(t, func(s *struct {
		Name string `value:"${name:=app}"`
	}) {
		// Nothing to assert inside the app: the interesting moment is shutdown.
		assert.That(t, s.Name).Equal("app")
	})

	assert.Number(t, p.closes.Load()).Equal(2)
}

type App1Service struct {
	Name string         `value:"${name:=app1}"`
	Svr  *GlobalService `autowire:""`
}

func TestApp1(t *testing.T) {
	RunTest(t, func(s *App1Service) {
		assert.That(t, s.Name).Equal("app1")
		assert.That(t, s.Svr).NotNil()
		assert.That(t, s.Svr.Name).Equal("global")
	})
}

func TestApp2(t *testing.T) {
	Configure(func(g App) {
		g.Property("name", "myapp2")
	}).RunTest(t, func(s *struct {
		Name string         `value:"${name:=app2}"`
		Svr  *GlobalService `autowire:""`
		App1 *App1Service   `autowire:"?"`
	}) {
		assert.That(t, s.Name).Equal("myapp2")
		assert.That(t, s.Svr).NotNil()
		assert.That(t, s.Svr.Name).Equal("myapp2")
		assert.That(t, s.App1).Nil() // no App1Service bean in this app
	})
}

// failingRunner is a gs.Runner whose Run always errors, so App.Start fails after
// the IoC container is wired (and after any module setup has registered stoppers).
type failingRunner struct{}

func (failingRunner) Run(context.Context) error {
	return errFailingRunner
}

var errFailingRunner = errors.New("failing runner")

// TestStopperFlushedOnStartFailure proves that when App.Start fails (so Run
// never reaches WaitForShutdown), the top-level defer in Run still flushes
// registered stoppers. Without that defer a stopper registered during setup
// would leak its buffered data on a failed boot.
//
// The same run covers what Run does after the teardown: it exits the process
// with status 1 instead of returning, so a process that never served is not
// reported as a success. exit is swapped here, since the real one would end
// the test binary.
func TestStopperFlushedOnStartFailure(t *testing.T) {
	resetStoppersForTest()

	var ran atomic.Bool
	RegisterStopper("test-start-failure", func(context.Context) error {
		ran.Store(true)
		return nil
	})

	var code int
	var flushedAtExit bool
	swapExit(t, func(c int) {
		code = c
		flushedAtExit = ran.Load()
	})

	// Run() blocks until startApp fails (failingRunner); it never enters the
	// signal-wait phase. The defer flushes the stopper registered here, then
	// exits.
	Configure(func(g App) {
		g.Provide(func() Runner { return failingRunner{} })
	}).Run()

	if !ran.Load() {
		t.Fatal("stopper was not flushed on Start failure; the failure-path defer is missing")
	}
	if !flushedAtExit {
		t.Fatal("Run exited before the teardown flushed the stoppers")
	}
	if code != 1 {
		t.Fatalf("Run exited with status %d on Start failure, want 1", code)
	}
}

// failingAfterReadyServer is a gs.Server that reports readiness, then fails
// once the test releases it — the shape of a server that reports ready before
// it binds its port and then loses the bind. A test that never releases it
// gets an ordinary server that stops when the application does.
type failingAfterReadyServer struct {
	ready chan struct{}
	fail  chan struct{}
}

var errServerAfterReady = errors.New("server failed after readiness")

func (s *failingAfterReadyServer) Run(ctx context.Context, sig ReadySignal) error {
	<-sig.TriggerAndWait()
	close(s.ready)
	select {
	case <-s.fail:
		return errServerAfterReady
	case <-ctx.Done():
		return nil
	}
}

func (s *failingAfterReadyServer) Stop(context.Context) error { return nil }

// ctxWatcherServer records the application root context a server receives, so
// tests can observe cancellation without injecting a context bean.
type ctxWatcherServer struct {
	ready chan struct{}
	ctx   context.Context
}

func (s *ctxWatcherServer) Run(ctx context.Context, sig ReadySignal) error {
	<-sig.TriggerAndWait()
	s.ctx = ctx
	close(s.ready)
	<-ctx.Done()
	return nil
}

func (s *ctxWatcherServer) Stop(context.Context) error { return nil }

// TestRunExitsOnServerFailureAfterReady proves that a server failing once the
// application is ready ends the process with status 1. The failure goes
// through the same shutdown as a termination signal, and a zero status there
// reported a process that had stopped serving as a success.
func TestRunExitsOnServerFailureAfterReady(t *testing.T) {
	resetStoppersForTest()

	svr := &failingAfterReadyServer{ready: make(chan struct{}), fail: make(chan struct{})}
	var code int
	swapExit(t, func(c int) { code = c })
	go func() {
		<-svr.ready
		close(svr.fail)
	}()

	Configure(func(g App) {
		g.Provide(func() Server { return svr })
	}).Run()

	if code != 1 {
		t.Fatalf("Run exited with status %d after a server failure, want 1", code)
	}
}

// TestRunTestReportsServerFailureAfterReady proves that RunTest reports a
// server that failed while the test ran: the test's own assertions passing
// says nothing about a server that has stopped serving. testError is swapped,
// since the real one would fail this test.
func TestRunTestReportsServerFailureAfterReady(t *testing.T) {
	var reported error
	swapTestError(t, func(_ *testing.T, err error) { reported = err })

	t.Run("server failure", func(t *testing.T) {
		svr := &failingAfterReadyServer{ready: make(chan struct{}), fail: make(chan struct{})}
		watcher := &ctxWatcherServer{ready: make(chan struct{})}
		Configure(func(g App) {
			g.Provide(func() Server { return svr })
			g.Provide(func() Server { return watcher })
		}).RunTest(t, func(*struct{}) {
			<-watcher.ready
			close(svr.fail)
			// The shutdown the failure starts cancels the root context only
			// after the cause is recorded; returning before that would let
			// RunTest's own shutdown be recorded as a clean stop.
			<-watcher.ctx.Done()
		})
		assert.That(t, errors.Is(reported, errServerAfterReady)).True()
	})

	t.Run("no failure", func(t *testing.T) {
		reported = nil
		svr := &failingAfterReadyServer{ready: make(chan struct{}), fail: make(chan struct{})}
		watcher := &ctxWatcherServer{ready: make(chan struct{})}
		Configure(func(g App) {
			g.Provide(func() Server { return svr })
			g.Provide(func() Server { return watcher })
		}).RunTest(t, func(*struct{}) {
			<-watcher.ready
			assert.Error(t, watcher.ctx.Err()).Nil()
		})
		assert.Error(t, reported).Nil()
	})
}

// swapTestError replaces what RunTest reports an application failure to for
// the duration of the test and restores it afterwards.
func swapTestError(t *testing.T, fn func(*testing.T, error)) {
	t.Helper()
	old := testError
	testError = fn
	t.Cleanup(func() { testError = old })
}

// swapExit replaces the process exit for the duration of the test and restores
// it afterwards.
func swapExit(t *testing.T, fn func(int)) {
	t.Helper()
	old := exit
	exit = fn
	t.Cleanup(func() { exit = old })
}

// runTestTarget is a plain struct used to exercise RunTest's signature checks.
type runTestTarget struct{}

func TestValidateRunTestFunc(t *testing.T) {

	t.Run("invalid", func(t *testing.T) {
		var nilFn func(*runTestTarget)
		cases := []struct {
			name string
			fn   any
			err  string
		}{
			{
				name: "nil",
				fn:   nil,
				err:  `RunTest requires func\(\*Struct\), got <nil>`,
			},
			{
				name: "non function",
				fn:   1,
				err:  `RunTest requires func\(\*Struct\), got int`,
			},
			{
				name: "nil function",
				fn:   nilFn,
				err:  `RunTest requires non-nil func\(\*Struct\)`,
			},
			{
				name: "no arguments",
				fn:   func() {},
				err:  `RunTest requires exactly one argument, got 0`,
			},
			{
				name: "too many arguments",
				fn:   func(*runTestTarget, int) {},
				err:  `RunTest requires exactly one argument, got 2`,
			},
			{
				name: "non pointer",
				fn:   func(runTestTarget) {},
				err:  `RunTest argument must be pointer to struct, got .*runTestTarget`,
			},
			{
				name: "non struct pointer",
				fn:   func(*int) {},
				err:  `RunTest argument must be pointer to struct, got \*int`,
			},
		}

		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				_, _, err := validateRunTestFunc(c.fn)
				assert.Error(t, err).Matches(c.err)
			})
		}
	})

	t.Run("valid", func(t *testing.T) {
		fn := func(*runTestTarget) {}
		ft, fv, err := validateRunTestFunc(fn)
		assert.That(t, err).Nil()
		assert.That(t, ft).Equal(reflect.TypeFor[func(*runTestTarget)]())
		assert.That(t, fv.IsValid()).True()
	})
}

// TestArgs pins the shared command-line filter: Go-Spring's own options are
// dropped in every supported form, and everything else is left for the
// application's flag parser.
func TestArgs(t *testing.T) {
	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })
	t.Setenv("GS_ARGS_PREFIX", "")

	os.Args = []string{"prog", "-manual", "-D", "spring.a=1", "-Dspring.b=2", "--", "pos"}
	assert.That(t, Args()).Equal([]string{"-manual", "--", "pos"})

	os.Args = []string{"prog", "-D", "debug", "-v"}
	assert.That(t, Args()).Equal([]string{"-v"})

	// A custom Go-Spring prefix leaves the application's own -D intact.
	t.Setenv("GS_ARGS_PREFIX", "-P")
	os.Args = []string{"prog", "-P", "spring.a=1", "-D", "keep"}
	assert.That(t, Args()).Equal([]string{"-D", "keep"})
}

// TestInstallPanicLoggingKeepsApplicationHook proves gs does not overwrite a
// goutil.OnPanic hook the application installed itself.
func TestInstallPanicLoggingKeepsApplicationHook(t *testing.T) {
	old := goutil.OnPanic
	t.Cleanup(func() { goutil.OnPanic = old })

	called := false
	goutil.OnPanic = func(context.Context, goutil.PanicInfo) { called = true }
	installPanicLogging()
	goutil.ReportPanic(context.Background(), "boom")
	assert.That(t, called).True()
}
