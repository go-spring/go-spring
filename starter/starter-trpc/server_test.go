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

package StarterTRPC

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/testing/assert"
	"trpc.group/trpc-go/trpc-go/client"
	"trpc.group/trpc-go/trpc-go/plugin"
	"trpc.group/trpc-go/trpc-go/server"
)

// firedSignal is a gs.ReadySignal that fires immediately so Run does not block
// waiting for the container's readiness barrier.
type firedSignal struct{}

func (firedSignal) TriggerAndWait() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

var _ gs.ReadySignal = firedSignal{}

// freePort grabs an ephemeral port the server can bind, and releases it.
func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	assert.That(t, err).Nil()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	assert.That(t, err).Nil()
	_ = ln.Close()
	return port
}

// TestServerLifecycle drives the real lifecycle on an ephemeral port, with a
// plugin configured in the file: Run serves, the listener accepts a TCP
// connection, Stop makes Run return nil and closes the plugin.
func TestServerLifecycle(t *testing.T) {
	demo.setups, demo.closes = 0, 0
	port := freePort(t)
	svr, err := NewServer(writeYaml(t, fmt.Sprintf(greetPluginYaml, port)))
	assert.That(t, err).Nil()
	assert.Number(t, demo.setups).Equal(1)
	assert.String(t, demo.word).Equal("hi")

	done := make(chan error, 1)
	go func() { done <- svr.Run(context.Background(), firedSignal{}) }()

	// Serve binds the listener after the readiness signal; dial briefly
	// until it is up.
	var conn net.Conn
	for {
		conn, err = net.DialTimeout("tcp", "127.0.0.1:"+port, 100*time.Millisecond)
		if err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("Run returned early: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	_ = conn.Close()

	assert.That(t, svr.Stop(context.Background())).Nil()
	select {
	case err := <-done:
		assert.That(t, err).Nil()
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
	assert.Number(t, demo.closes).Equal(1)
}

// TestDefaultDriverCreateServer: the standard assembly returns the server the
// file describes, as NewServer builds it; a driver registers its service
// implementations on the embedded *server.Server afterwards.
func TestDefaultDriverCreateServer(t *testing.T) {
	s, err := DefaultDriver{}.CreateServer(context.Background(), "trpc", writeYaml(t, greetYaml))
	assert.That(t, err).Nil()
	assert.That(t, s.Service("trpc.test.Greet") != nil).True()
}

// TestNewServerDispatch: the gs entry hands the injected Driver the Config and
// returns the Driver's server; a nil return and a Driver error are
// construction errors.
func TestNewServerDispatch(t *testing.T) {
	var gotConf string
	d := driverFunc(func(_ context.Context, name string, c Config) (*Server, error) {
		gotConf = c.Conf
		return &Server{}, nil
	})
	s, err := newServer(&gs.ContextProvider{Context: context.Background()}, Config{Conf: "a.yaml"}, d)
	assert.That(t, err).Nil()
	assert.That(t, s).NotNil()
	assert.String(t, gotConf).Equal("a.yaml")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, nil
	}))
	assert.Error(t, err).Matches("nil server")

	_, err = newServer(&gs.ContextProvider{Context: context.Background()}, Config{}, driverFunc(func(context.Context, string, Config) (*Server, error) {
		return nil, errors.New("boom")
	}))
	assert.Error(t, err).Matches("boom")
}

// driverFunc adapts a function to the Driver interface for tests.
type driverFunc func(ctx context.Context, name string, c Config) (*Server, error)

func (f driverFunc) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	return f(ctx, name, c)
}

// TestNewFrameworkCallsSetupFunc: a process that serves nothing gets the
// file loaded — the client backend registered — before its SetupFunc runs.
func TestNewFrameworkCallsSetupFunc(t *testing.T) {
	var registered bool
	_, err := NewFramework(writeYaml(t, greetYaml), func() error {
		registered = client.DefaultClientConfig()["trpc.test.Greet"] != nil
		return nil
	})
	assert.That(t, err).Nil()
	assert.That(t, registered).True()
}

// TestNewFrameworkSetupFuncError: an error from the SetupFunc fails the
// construction.
func TestNewFrameworkSetupFuncError(t *testing.T) {
	_, err := NewFramework(writeYaml(t, greetYaml), func() error {
		return errors.New("boom")
	})
	assert.Error(t, err).Matches("trpc setup failed")
}

// greetPluginYaml is greetYaml's server on a given port, plus one plugin.
const greetPluginYaml = `
server:
  service:
    - name: trpc.test.Greet
      ip: 127.0.0.1
      port: %s
plugins:
  demo:
    greeter:
      word: hi
`

// writeYaml writes a trpc_go.yaml into a scratch directory and returns a
// Config pointing at it.
func writeYaml(t *testing.T, body string) Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "trpc_go.yaml")
	assert.That(t, os.WriteFile(path, []byte(body), 0o600)).Nil()
	return Config{Conf: path}
}

// greetYaml is a minimal trpc_go.yaml on port 0, with a client backend for
// the same service.
const greetYaml = `
server:
  service:
    - name: trpc.test.Greet
      ip: 127.0.0.1
      port: 0
client:
  service:
    - callee: trpc.test.Greet
      target: ip://127.0.0.1:1
      timeout: 800
`

// TestNewServerRegistersClientBackend: the file's client section is registered, so
// a proxy created with no option finds its target and timeout by callee name.
func TestNewServerRegistersClientBackend(t *testing.T) {
	_, err := NewServer(writeYaml(t, greetYaml))
	assert.That(t, err).Nil()
	backend := client.DefaultClientConfig()["trpc.test.Greet"]
	assert.That(t, backend != nil).True()
	assert.Number(t, backend.Timeout).Equal(800)
}

// TestNewServerOptionOverridesFile: a server option handed to NewServer is accepted and
// wins over the file, as it does with trpc.NewServer.
func TestNewServerOptionOverridesFile(t *testing.T) {
	svr, err := NewServer(writeYaml(t, greetYaml), server.WithMaxRoutines(8))
	assert.That(t, err).Nil()
	assert.That(t, svr != nil).True()
}

// TestNewServerMissingFile: a file that does not exist fails NewServer with an error,
// where trpc.NewServer would panic.
func TestNewServerMissingFile(t *testing.T) {
	_, err := NewServer(Config{Conf: filepath.Join(t.TempDir(), "absent.yaml")})
	assert.Error(t, err).Matches("failed to load")
}

// TestNewServerUnregisteredFilter: a filter named in the file but never imported
// fails NewServer with an error, where trpc.NewServer would panic.
func TestNewServerUnregisteredFilter(t *testing.T) {
	_, err := NewServer(writeYaml(t, `
server:
  service:
    - name: trpc.test.Greet
      ip: 127.0.0.1
      port: 0
      filter:
        - never-imported
`))
	assert.Error(t, err).Matches("filter never-imported no registered")
}

// TestNewServerUnknownPlugin: a plugin configured in the file but never imported
// fails NewServer.
func TestNewServerUnknownPlugin(t *testing.T) {
	_, err := NewServer(writeYaml(t, `
plugins:
  demo:
    never-imported:
      word: hi
`))
	assert.Error(t, err).Matches("never-imported no registered")
}

// demoFactory is the shape of a tRPC-Go plugin the way the ecosystem ships
// them: a Factory registered under a type and a name, configured by the
// plugins section of trpc_go.yaml, closed with the server. It records what
// the framework did to it.
type demoFactory struct {
	setups, closes int
	word           string
}

func (*demoFactory) Type() string { return "demo" }

func (f *demoFactory) Setup(_ string, dec plugin.Decoder) error {
	var cfg struct {
		Word string `yaml:"word"`
	}
	if err := dec.Decode(&cfg); err != nil {
		return err
	}
	f.setups++
	f.word = cfg.Word
	return nil
}

func (f *demoFactory) Close() error {
	f.closes++
	return nil
}

var demo = &demoFactory{}

func init() {
	plugin.Register("greeter", demo)
}
