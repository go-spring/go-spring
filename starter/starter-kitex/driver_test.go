/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You can obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package StarterKitex

import (
	"context"
	"testing"

	"github.com/cloudwego/kitex/server"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriver pins the standard assembly: a bare native server on the
// configured address.
func TestDefaultDriver(t *testing.T) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:8000", Name: "echo"})
	assert.That(t, err).Nil()
	assert.That(t, svr.Kitex()).NotNil()
	assert.String(t, svr.addr).Equal("127.0.0.1:8000")
	assert.String(t, svr.name).Equal("echo")
}

// TestDriverReplace is the REPLACE shape: a driver adds its own options on
// top of the configured ones and returns the server through NewServer.
type replaceDriver struct{}

func (replaceDriver) CreateServer(_ context.Context, _ string, c Config) (*Server, error) {
	opts, err := c.ServerOptions()
	if err != nil {
		return nil, err
	}
	return NewServer(c, server.NewServer(append(opts, server.WithReusePort(false))...)), nil
}

func TestDriverReplace(t *testing.T) {
	var d Driver = replaceDriver{}
	svr, err := d.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	assert.That(t, svr.Kitex()).NotNil()
}
