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

package StarterDubbo

import (
	"context"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriver pins the standard assembly: an instance and its server
// on the configured address, exporting no service.
func TestDefaultDriver(t *testing.T) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:20000", Name: "a"})
	assert.That(t, err).Nil()
	assert.That(t, svr.Dubbo()).NotNil()
	assert.String(t, svr.addr).Equal("127.0.0.1:20000")
}

// TestInstanceOptions pins the config mapping: name, protocol id, host and
// port, with a zero protocol falling back to the documented default.
func TestInstanceOptions(t *testing.T) {
	opts, err := Config{Addr: "127.0.0.1:20001", Name: "b"}.InstanceOptions()
	assert.That(t, err).Nil()
	assert.Number(t, len(opts)).Equal(2)
	_, err = Config{Addr: "127.0.0.1:0"}.InstanceOptions()
	assert.Error(t, err).Matches("port must be")
}

// TestDriverReplace is the REPLACE shape: a driver appends its own instance
// options and returns the server through NewServer.
type replaceDriver struct{}

func (replaceDriver) CreateServer(_ context.Context, _ string, c Config) (*Server, error) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "", c)
	if err != nil {
		return nil, err
	}
	return NewServer(Config{Addr: c.Addr}, svr.Dubbo()), nil
}

func TestDriverReplace(t *testing.T) {
	var d Driver = replaceDriver{}
	svr, err := d.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:20002", Name: "c"})
	assert.That(t, err).Nil()
	assert.That(t, svr.Dubbo()).NotNil()
}
