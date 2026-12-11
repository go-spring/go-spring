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

package StarterThrift

import (
	"context"
	"testing"

	"github.com/apache/thrift/lib/go/thrift"
	"go-spring.org/stdlib/testing/assert"
)

// TestDriverAdd is the ADD shape: a driver embeds DefaultDriver and binds
// its processor on the server the standard assembly returned.
func TestDriverAdd(t *testing.T) {
	d := struct {
		DefaultDriver
	}{}
	svr, err := d.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	assert.That(t, svr.Processor()).Nil()
	svr.SetProcessor(echoProcessor{})
	assert.That(t, svr.Processor()).NotNil()
}

// TestDriverReplace is the REPLACE shape: a driver returns NewServer with the
// processor it built.
type replaceDriver struct{}

func (replaceDriver) CreateServer(context.Context, string, Config) (*Server, error) {
	return NewServer(Config{Addr: "127.0.0.1:0", Protocol: "compact"}, echoProcessor{}), nil
}

func TestDriverReplace(t *testing.T) {
	var d Driver = replaceDriver{}
	svr, err := d.CreateServer(context.Background(), "api", Config{})
	assert.That(t, err).Nil()
	assert.That(t, svr.Processor()).NotNil()
	_, err = svr.protocolFactory()
	assert.That(t, err).Nil()
}

// TestRunWithoutProcessor: a Driver that binds nothing fails at Run, naming
// the instance, instead of serving an empty server.
func TestRunWithoutProcessor(t *testing.T) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	err = svr.Run(context.Background(), firedSignal{})
	assert.Error(t, err).Matches("no processor")
}

var _ thrift.TProcessor = echoProcessor{}
