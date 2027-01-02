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

package gs_app

import (
	"bytes"
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"go-spring.org/gs-mock/gsmock"
	"go-spring.org/log"
	"go-spring.org/spring/gs/internal/gs_dync"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/testing/assert"
)

var logBuf = &safeBuffer{}

type safeBuffer struct {
	mutex sync.Mutex
	buf   bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) Reset() {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.buf.Reset()
}

func (b *safeBuffer) String() string {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.buf.String()
}

func init() {
	log.Stdout = logBuf
	goutil.OnPanic = func(ctx context.Context, info goutil.PanicInfo) {
		log.Panic(ctx, log.TagAppDef, "panic", log.Any("panic", info.Panic), log.Any("stack", info.Stack))
	}
}

func Reset() {
	logBuf.Reset()
	os.Args = nil
	os.Clearenv()
}

type funcRunner struct {
	fn func(ctx context.Context) error
}

func (f *funcRunner) Run(ctx context.Context) error {
	return f.fn(ctx)
}

type funcServer struct {
	run     func(ctx context.Context, sig ReadySignal) error
	stop    func(ctx context.Context) error
	preStop func(ctx context.Context)
}

func (f *funcServer) Run(ctx context.Context, sig ReadySignal) error {
	return f.run(ctx, sig)
}

func (f *funcServer) Stop(ctx context.Context) error {
	if f.stop == nil {
		return nil
	}
	return f.stop(ctx)
}

func (f *funcServer) PreStop(ctx context.Context) {
	if f.preStop != nil {
		f.preStop(ctx)
	}
}

// preStopper is the seam a plain (non-server) bean is registered through: the
// bean's declared type is the interface, the method lives on the concrete
// value behind it — the shape a starter's constructor returns.
type preStopper interface {
	PreStop(ctx context.Context)
}

type funcPreStopper struct {
	preStop func(ctx context.Context)
}

func (f *funcPreStopper) PreStop(ctx context.Context) { f.preStop(ctx) }

func TestApp(t *testing.T) {

	t.Run("env and default properties merge by layer", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()
		app.Property("a", "123")
		_ = os.Setenv("GS_A_B", "456")
		err := app.Start()
		assert.That(t, err).Nil()

		// A leaf added by a higher-precedence layer (env: a.b=456) does not
		// conflict with the lower-precedence default layer's leaf (a=123):
		// layered storages merge by precedence instead of rejecting the
		// structure change, and each key resolves from its own layer.
		ls := app.p.Layered.Load()
		assert.That(t, ls).NotNil()
		v, ok := ls.Value("a.b")
		assert.That(t, ok).True()
		assert.That(t, v).Equal("456")
		v, ok = ls.Value("a")
		assert.That(t, ok).True()
		assert.That(t, v).Equal("123")
	})

	t.Run("bean creation failure", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()
		app.c.Provide(func() (Runner, error) {
			return nil, errutil.Explain(nil, "fail to create bean")
		})
		err := app.Start()
		assert.Error(t, err).Matches("fail to create bean")
	})

	t.Run("runner panic", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		r := &funcRunner{fn: func(ctx context.Context) error {
			panic("runner panic")
		}}

		app := NewApp()
		app.c.Provide(r).As[Runner]()

		assert.Panic(t, func() {
			_ = app.Start()
		}, "runner panic")
	})

	t.Run("runner return error", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		r := &funcRunner{fn: func(ctx context.Context) error {
			return errutil.Explain(nil, "runner return error")
		}}

		app := NewApp()
		app.c.Provide(r).As[Runner]()
		err := app.Start()
		assert.Error(t, err).Matches("runner return error")
	})

	t.Run("multiple runners with error", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()

		// success
		r1 := &funcRunner{fn: func(ctx context.Context) error {
			return nil
		}}
		app.c.Provide(r1).As[Runner]().Name("r1")

		// error
		r2 := &funcRunner{fn: func(ctx context.Context) error {
			return errutil.Explain(nil, "runner error")
		}}
		app.c.Provide(r2).As[Runner]().Name("r2")

		err := app.Start()
		assert.Error(t, err).Matches("runner error")
	})

	t.Run("server return error", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		m := gsmock.NewManager()
		r := NewServerMockImpl(m)
		r.MockStop().ReturnDefault()
		r.MockRun().ReturnValue(errutil.Explain(nil, "server return error"))

		app := NewApp()
		app.c.Provide(r).As[Server]()
		err := app.Start()
		assert.Error(t, err).String("server intercepted")
		time.Sleep(50 * time.Millisecond)
		assert.String(t, logBuf.String()).Contains("error=server return error||msg=server serve error")
	})

	t.Run("server panic", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		m := gsmock.NewManager()
		r := NewServerMockImpl(m)
		r.MockStop().ReturnDefault()
		r.MockRun().Handle(func(ctx context.Context, sig ReadySignal) error {
			panic("server panic")
		})

		app := NewApp()
		app.c.Provide(r).As[Server]()
		err := app.Start()
		assert.Error(t, err).String("server intercepted")
		time.Sleep(50 * time.Millisecond)
		assert.String(t, logBuf.String()).Contains("msg=panic||panic=server panic")
	})

	t.Run("server return nil without calling TriggerAndWait", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()
		app.c.Provide(&funcServer{
			run: func(ctx context.Context, sig ReadySignal) error {
				return nil
			},
		}).As[Server]().Name("early")

		// Start runs in its own goroutine because the bug it guards against
		// is a Start that never returns.
		started := make(chan error, 1)
		go func() { started <- app.Start() }()
		select {
		case err := <-started:
			assert.Error(t, err).String("server intercepted")
			// Intercept releases Start before the server's goroutine logs the
			// cause and records it, so wait for that goroutine to finish.
			app.wg.Wait()
			assert.Error(t, app.Err()).Matches("server \\*gs_app\\.funcServer returned without calling sig\\.TriggerAndWait\\(\\)")
			assert.String(t, logBuf.String()).Contains("returned without calling sig.TriggerAndWait()||msg=server serve error")
		case <-time.After(2 * time.Second):
			app.ShutDown(nil)
			t.Fatal("Start hangs when a server returns nil without calling TriggerAndWait")
		}
	})

	t.Run("server intercept releases ready waiters", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		readyForFail := make(chan struct{})
		readySignal := make(chan *ReadySignalImpl, 1)
		waitDone := make(chan struct{})

		app := NewApp()
		app.c.Provide(&funcServer{
			run: func(ctx context.Context, sig ReadySignal) error {
				ch := sig.TriggerAndWait()
				readySignal <- sig.(*ServerReadySignal).c
				close(readyForFail)
				<-ch
				return nil
			},
		}).As[Server]().Name("ready")
		app.c.Provide(&funcServer{
			run: func(ctx context.Context, sig ReadySignal) error {
				<-readyForFail
				return errutil.Explain(nil, "server return error")
			},
		}).As[Server]().Name("fail")

		err := app.Start()
		assert.Error(t, err).String("server intercepted")

		go func() {
			app.WaitForShutdown()
			close(waitDone)
		}()

		select {
		case <-waitDone:
		case <-time.After(100 * time.Millisecond):
			(<-readySignal).Close()
			<-waitDone
			t.Fatal("WaitForShutdown did not release server waiting on ready signal after intercept")
		}
	})

	t.Run("success", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()
		{
			r := &funcRunner{fn: func(ctx context.Context) error {
				return nil
			}}
			app.c.Provide(r).As[Runner]().Name("r1")
		}
		{
			r := &funcRunner{fn: func(ctx context.Context) error {
				return nil
			}}
			app.c.Provide(r).As[Runner]().Name("r2")
		}
		{
			m := gsmock.NewManager()
			r := NewServerMockImpl(m)
			r.MockStop().ReturnDefault()
			r.MockRun().Handle(func(ctx context.Context, sig ReadySignal) error {
				<-sig.TriggerAndWait()
				return nil
			})

			app.c.Provide(r).As[Server]().Name("s1")
		}
		{
			m := gsmock.NewManager()
			r := NewServerMockImpl(m)
			r.MockStop().ReturnDefault()
			r.MockRun().Handle(func(ctx context.Context, sig ReadySignal) error {
				<-sig.TriggerAndWait()
				return nil
			})

			app.c.Provide(r).As[Server]().Name("s2")
		}
		go func() {
			time.Sleep(50 * time.Millisecond)
			app.ShutDown(nil)
		}()
		err := app.Start()
		assert.That(t, err).Nil()
		assert.That(t, len(app.Servers)).Equal(2)
		assert.That(t, len(app.Runners)).Equal(2)
		app.WaitForShutdown()
		time.Sleep(50 * time.Millisecond)
		assert.String(t, logBuf.String()).Contains("shutdown complete")
	})

	t.Run("shutdown error", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()

		m := gsmock.NewManager()
		r := NewServerMockImpl(m)
		r.MockStop().Handle(func(ctx context.Context) error {
			return errutil.Explain(nil, "server shutdown error")
		})
		r.MockRun().Handle(func(ctx context.Context, sig ReadySignal) error {
			<-sig.TriggerAndWait()
			return nil
		})

		app.c.Provide(r).As[Server]()
		go func() {
			time.Sleep(50 * time.Millisecond)
			app.ShutDown(nil)
		}()
		err := app.Start()
		assert.That(t, err).Nil()
		app.WaitForShutdown()
		time.Sleep(50 * time.Millisecond)
		assert.String(t, logBuf.String()).Contains("error=server shutdown error||msg=shutdown server failed")
	})

	t.Run("wait for shutdown waits for stop", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()

		stopStarted := make(chan struct{})
		stopRelease := make(chan struct{})
		waitDone := make(chan struct{})

		m := gsmock.NewManager()
		r := NewServerMockImpl(m)
		r.MockRun().Handle(func(ctx context.Context, sig ReadySignal) error {
			<-sig.TriggerAndWait()
			return nil
		})
		r.MockStop().Handle(func(ctx context.Context) error {
			close(stopStarted)
			<-stopRelease
			return nil
		})

		app.c.Provide(r).As[Server]()
		go func() {
			time.Sleep(50 * time.Millisecond)
			app.ShutDown(nil)
		}()
		err := app.Start()
		assert.That(t, err).Nil()

		go func() {
			app.WaitForShutdown()
			close(waitDone)
		}()

		<-stopStarted
		select {
		case <-waitDone:
			t.Fatal("WaitForShutdown returned before Stop completed")
		case <-time.After(50 * time.Millisecond):
		}

		close(stopRelease)
		select {
		case <-waitDone:
		case <-time.After(time.Second):
			t.Fatal("WaitForShutdown did not return after Stop completed")
		}
	})

	t.Run("pre-stop runs before stop", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()

		var preStopAt, stopAt time.Time
		app.c.Provide(&funcServer{
			run: func(ctx context.Context, sig ReadySignal) error {
				<-sig.TriggerAndWait()
				return nil
			},
			preStop: func(ctx context.Context) {
				preStopAt = time.Now()
			},
			stop: func(ctx context.Context) error {
				stopAt = time.Now()
				return nil
			},
		}).As[Server]().As[PreStopper]()

		go func() {
			time.Sleep(50 * time.Millisecond)
			app.ShutDown(nil)
		}()
		err := app.Start()
		assert.That(t, err).Nil()
		app.WaitForShutdown()

		assert.That(t, preStopAt.IsZero()).False()
		assert.That(t, stopAt.IsZero()).False()
		assert.That(t, stopAt.After(preStopAt)).True()
	})

	t.Run("pre-stop reaches a plain bean exported as PreStopper", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()

		var beanPreStopAt, stopAt time.Time
		// Declared through the interface, like a starter's constructor that
		// returns an interface type: the export is what makes it a PreStopper.
		app.c.Provide(func() (preStopper, error) {
			return &funcPreStopper{preStop: func(ctx context.Context) {
				beanPreStopAt = time.Now()
			}}, nil
		}).As[Rooter]().As[PreStopper]()
		app.c.Provide(&funcServer{
			run: func(ctx context.Context, sig ReadySignal) error {
				<-sig.TriggerAndWait()
				return nil
			},
			stop: func(ctx context.Context) error {
				stopAt = time.Now()
				return nil
			},
		}).As[Server]().As[PreStopper]()

		go func() {
			time.Sleep(50 * time.Millisecond)
			app.ShutDown(nil)
		}()
		err := app.Start()
		assert.That(t, err).Nil()
		assert.That(t, len(app.PreStoppers)).Equal(2)
		app.WaitForShutdown()

		assert.That(t, beanPreStopAt.IsZero()).False()
		assert.That(t, stopAt.After(beanPreStopAt)).True()
	})

	t.Run("a PreStop method is not enough without the export", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()

		var preStopAt time.Time
		// The bean has a PreStop method, but nothing declares it a PreStopper.
		app.c.Provide(&funcPreStopper{preStop: func(ctx context.Context) {
			preStopAt = time.Now()
		}}).As[Rooter]()

		assert.Error(t, app.Start()).Nil()
		assert.That(t, len(app.PreStoppers)).Equal(0)
		app.ShutDown(nil)
		app.WaitForShutdown()

		assert.That(t, preStopAt.IsZero()).True()
	})

	t.Run("refresh properties before start", func(t *testing.T) {
		Reset()
		t.Cleanup(Reset)

		app := NewApp()
		err := app.RefreshProperties(context.Background())
		assert.Error(t, err).Matches("app not started yet, cannot refresh properties")
	})

}

// dyncConfig registers a gs.Dync field so a hot refresh has something to
// propagate through the IoC container.
type dyncConfig struct {
	Addr gs_dync.Value[string] `value:"${addr:=127.0.0.1:5050}"`
}

// RefreshProperties is documented as callable from any goroutine. Concurrent
// refreshes must be race-free — run with -race to make that a hard gate.
func TestRefreshProperties_Concurrent(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	app := NewApp()
	app.c.Provide(&dyncConfig{})
	err := app.Start()
	assert.That(t, err).Nil()

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = app.RefreshProperties(context.Background())
		}()
	}
	wg.Wait()
}
