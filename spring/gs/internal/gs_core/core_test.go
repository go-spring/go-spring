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

package gs_core

import (
	"io"
	"net/http"
	"os"
	"runtime"
	"testing"
	"time"

	"go-spring.org/log"
	"go-spring.org/spring/gs/internal/gs"
	"go-spring.org/spring/gs/internal/gs_arg"
	"go-spring.org/spring/gs/internal/gs_bean"
	"go-spring.org/spring/gs/internal/gs_cond"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/flatten"
	"go-spring.org/stdlib/testing/assert"
)

// TestMain keeps the wiring decision trace (Info, on by default) out of the
// test output.
func TestMain(m *testing.M) {
	log.Stdout = io.Discard
	os.Exit(m.Run())
}

func TestContainer(t *testing.T) {

	t.Run("success", func(t *testing.T) {
		c := New()
		roots := []*gs_bean.BeanDefinition{
			c.Provide(&http.Server{}),
		}
		err := c.Refresh(flatten.NewProperties(nil), roots)
		assert.That(t, err).Nil()
		c.Close()
	})

	t.Run("resolve error", func(t *testing.T) {
		c := New()
		roots := []*gs_bean.BeanDefinition{
			c.Provide(&http.Server{}).Condition(
				gs_cond.OnFunc("test", func(ctx gs.ConditionContext) (bool, error) {
					return false, errutil.Explain(nil, "condition error")
				}),
			),
		}
		err := c.Refresh(flatten.NewProperties(nil), roots)
		assert.Error(t, err).Matches("condition error")

		// A failed resolving phase leaves the container claimed rather than
		// rolling State back: the resolving phase may have merged global beans,
		// so a second Refresh must not retry and duplicate them. Close is safe
		// even though the injecting phase never started.
		assert.That(t, c.State == gs.Refreshing).True("failed refresh keeps the container claimed")
		err = c.Refresh(flatten.NewProperties(nil), roots)
		assert.Error(t, err).Matches("container already refreshed")
		c.Close()
	})

	t.Run("inject error", func(t *testing.T) {
		c := New()
		roots := []*gs_bean.BeanDefinition{
			c.Provide(func(addr string) *http.Server { return nil }),
		}
		err := c.Refresh(flatten.NewProperties(nil), roots)
		assert.Error(t, err).Matches(`property "" is not set`)

		// The injecting-phase failure path is also not retryable.
		assert.That(t, c.State == gs.Refreshing).True("failed wiring keeps the container claimed")
		err = c.Refresh(flatten.NewProperties(nil), roots)
		assert.Error(t, err).Matches("container already refreshed")
		c.Close()
	})

	t.Run("duplicate object registration", func(t *testing.T) {
		c := New()
		roots := []*gs_bean.BeanDefinition{
			c.Provide(&http.Server{}),
			c.Provide(&http.Server{}),
		}
		err := c.Refresh(flatten.NewProperties(nil), roots)
		assert.Error(t, err).Matches("found duplicate beans")
	})

	t.Run("provide with dependency", func(t *testing.T) {
		c := New()
		roots := []*gs_bean.BeanDefinition{
			c.Provide(func(addr string) *http.Server {
				return &http.Server{Addr: addr}
			}, gs_arg.Tag("${server.address:=:9090}")),
		}
		err := c.Refresh(flatten.MapProperties(map[string]any{
			"server.address": ":8080",
		}), roots)
		assert.That(t, err).Nil()
	})

	t.Run("provide with missing dependency", func(t *testing.T) {
		c := New()
		roots := []*gs_bean.BeanDefinition{
			c.Provide(func(addr string) *http.Server {
				return &http.Server{Addr: addr}
			}, gs_arg.Tag("${server.address}")),
		}
		err := c.Refresh(flatten.NewProperties(nil), roots)
		assert.Error(t, err).Matches("property \"server.address\" is not set")
	})
}

func TestContainerOneShot(t *testing.T) {

	t.Run("refresh twice", func(t *testing.T) {
		c := New()
		err := c.Refresh(flatten.NewProperties(nil), nil)
		assert.That(t, err).Nil()
		err = c.Refresh(flatten.NewProperties(nil), nil)
		assert.Error(t, err).Matches("container already refreshed")
	})

	t.Run("validate twice", func(t *testing.T) {
		c := New()
		err := c.Validate(flatten.NewProperties(nil), nil)
		assert.That(t, err).Nil()
		err = c.Validate(flatten.NewProperties(nil), nil)
		assert.Error(t, err).Matches("container already refreshed")
	})

	t.Run("provide after refresh", func(t *testing.T) {
		c := New()
		err := c.Refresh(flatten.NewProperties(nil), nil)
		assert.That(t, err).Nil()
		assert.Panic(t, func() {
			c.Provide(&http.Server{})
		}, "container is already refreshing or refreshed")
	})

	t.Run("provide after validate", func(t *testing.T) {
		c := New()
		err := c.Validate(flatten.NewProperties(nil), nil)
		assert.That(t, err).Nil()
		assert.Panic(t, func() {
			c.Provide(&http.Server{})
		}, "container is already refreshing or refreshed")
	})

	t.Run("refresh after validate", func(t *testing.T) {
		c := New()
		err := c.Validate(flatten.NewProperties(nil), nil)
		assert.That(t, err).Nil()
		err = c.Refresh(flatten.NewProperties(nil), nil)
		assert.Error(t, err).Matches("container already refreshed")
	})
}

// refreshAndRelease wires one bean through a full Refresh, so the only
// reference left to its definition is the one the container drops on
// success, and returns the channel the cleanup reports on. When keep is
// non-nil the test retains the definition on purpose, to show the
// assertion can tell "released" from "still held".
func refreshAndRelease(t *testing.T, keep **gs_bean.BeanDefinition) chan string {
	released := make(chan string, 1)
	c := New()
	b := c.Provide(&http.Server{}).Name("released")
	runtime.AddCleanup(b, func(name string) { released <- name }, "released")
	err := c.Refresh(flatten.NewProperties(nil), []*gs_bean.BeanDefinition{b})
	assert.That(t, err).Nil()
	if keep != nil {
		*keep = b
	}
	return released
}

func TestRefreshReleasesBeanDefinitions(t *testing.T) {

	t.Run("definition is collected once Refresh drops it", func(t *testing.T) {
		released := refreshAndRelease(t, nil)
		runtime.GC()
		select {
		case name := <-released:
			assert.String(t, name).Equal("released")
		case <-time.After(time.Second):
			t.Fatal("timeout waiting for the bean definition to be collected")
		}
	})

	t.Run("control: a definition still referenced is not collected", func(t *testing.T) {
		var held *gs_bean.BeanDefinition
		released := refreshAndRelease(t, &held)
		runtime.GC()
		select {
		case <-released:
			t.Fatal("cleanup ran although the bean definition is still referenced")
		case <-time.After(200 * time.Millisecond):
		}
		runtime.KeepAlive(held)
	})
}
