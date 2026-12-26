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

package StarterAsynqServer

import (
	"context"
	"testing"

	"github.com/hibiken/asynq"
	"go-spring.org/spring/gs"
	"go-spring.org/starter-asynq/common"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriverPlain builds the plain RedisConnOpt: addr/user/pass/db map
// through unchanged, and TLS is not enabled.
func TestDefaultDriverPlain(t *testing.T) {
	d := DefaultDriver{}
	opt, err := d.RedisConnOpt(context.Background(), Config{
		ConnConfig: common.ConnConfig{
			Addr: "127.0.0.1:6379", Username: "u", Password: "p", DB: 2,
		},
	})
	assert.Error(t, err).Nil()
	ro := opt.(asynq.RedisClientOpt)
	assert.That(t, ro.Addr).Equal("127.0.0.1:6379")
	assert.That(t, ro.Username).Equal("u")
	assert.That(t, ro.Password).Equal("p")
	assert.That(t, ro.DB).Equal(2)
	assert.That(t, ro.TLSConfig == nil).True()
}

// TestConfigDefaults pins the zero values: the worker's concurrency and
// shutdown timeout fall back to asynq's defaults at runtime.
func TestConfigDefaults(t *testing.T) {
	var c Config
	assert.That(t, c.Concurrency).Equal(0)
	assert.That(t, c.ShutdownTimeout == 0).True()
	assert.That(t, c.Health).False()
}

// fakeDriver is a Driver stub recording that it was used.
type fakeDriver struct{ called bool }

func (f *fakeDriver) RedisConnOpt(ctx context.Context, config Config) (asynq.RedisConnOpt, error) {
	f.called = true
	return asynq.RedisClientOpt{Addr: "fake:" + config.Addr}, nil
}

// TestNewServerThroughDrivers pins that the ctor dispatches to whichever Driver
// it is handed: the bundled DefaultDriver assembles the server, and so does an
// application's own Driver, used as-is.
func TestNewServerThroughDrivers(t *testing.T) {
	cp := &gs.ContextProvider{Context: context.Background()}

	s, err := NewServer(cp, Config{ConnConfig: common.ConnConfig{Addr: "127.0.0.1:6379"}}, DefaultDriver{})
	assert.Error(t, err).Nil()
	assert.That(t, s != nil).True()

	fd := &fakeDriver{}
	s, err = NewServer(cp, Config{ConnConfig: common.ConnConfig{Addr: "127.0.0.1:6379"}}, fd)
	assert.Error(t, err).Nil()
	assert.That(t, s != nil).True()
	assert.That(t, fd.called).True()
}
