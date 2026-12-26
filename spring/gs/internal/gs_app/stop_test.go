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
	"context"
	"errors"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// readyServer is a server that reports readiness and then behaves as run says
// once the app stops it: Start returns only after every server is ready, so
// whatever happens next is "after readiness".
func readyServer(run func(ctx context.Context) error) *funcServer {
	return &funcServer{run: func(ctx context.Context, sig ReadySignal) error {
		<-sig.TriggerAndWait()
		if run == nil {
			<-ctx.Done()
			return nil
		}
		return run(ctx)
	}}
}

// TestAppErr covers what Err reports once the app has stopped. A server that
// fails after readiness brings the app down through the same shutdown as a
// signal does, so the cause is the only thing that tells the two apart.
func TestAppErr(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	t.Run("nil before anything stops the app", func(t *testing.T) {
		app := NewApp()
		app.c.Provide(readyServer(nil)).As[Server]()
		assert.Error(t, app.Start()).Nil()
		assert.Error(t, app.Err()).Nil()
		app.ShutDown(nil)
		app.WaitForShutdown()
	})

	t.Run("server failure after readiness", func(t *testing.T) {
		fail := make(chan struct{})
		app := NewApp()
		app.c.Provide(readyServer(func(context.Context) error {
			<-fail
			return errors.New("bind: address already in use")
		})).As[Server]()
		assert.Error(t, app.Start()).Nil()

		close(fail)
		app.WaitForShutdown()
		assert.Error(t, app.Err()).String("bind: address already in use")
	})

	t.Run("a later signal does not replace the failure", func(t *testing.T) {
		fail := make(chan struct{})
		app := NewApp()
		app.c.Provide(readyServer(func(context.Context) error {
			<-fail
			return errors.New("server failed")
		})).As[Server]()
		assert.Error(t, app.Start()).Nil()

		close(fail)
		app.WaitForShutdown()
		app.ShutDown(nil) // a signal arriving while the failure is being handled
		assert.Error(t, app.Err()).String("server failed")
	})

	t.Run("an error caused by the shutdown is not a failure", func(t *testing.T) {
		// Some servers report the cancellation of their accept loop as an
		// error; that is the signal's consequence, not a reason to exit 1.
		app := NewApp()
		app.c.Provide(readyServer(func(ctx context.Context) error {
			<-ctx.Done()
			return errors.New("use of closed network connection")
		})).As[Server]()
		assert.Error(t, app.Start()).Nil()

		app.ShutDown(nil)
		app.WaitForShutdown()
		assert.Error(t, app.Err()).Nil()
	})
}
