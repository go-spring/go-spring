package StarterHertz

import (
	"context"
	"crypto/tls"
	"net/http"
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"go-spring.org/stdlib/testing/assert"
)

// TestDefaultDriver pins the standard assembly: TLS off yields an engine
// serving plaintext on the configured address.
func TestDefaultDriver(t *testing.T) {
	svr, err := DefaultDriver{}.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:8000"})
	assert.That(t, err).Nil()
	assert.That(t, svr.Hertz()).NotNil()
	assert.That(t, svr.Hertz().GetOptions().TLS).Nil()
}

// TestDriverAdd is the ADD shape: a driver embeds DefaultDriver and mounts its
// routes on the engine the standard assembly returned.
func TestDriverAdd(t *testing.T) {
	d := struct {
		DefaultDriver
	}{}
	svr, err := d.CreateServer(context.Background(), "api", Config{Addr: "127.0.0.1:0"})
	assert.That(t, err).Nil()
	svr.Hertz().GET("/ping", func(_ context.Context, c *app.RequestContext) {
		c.String(http.StatusOK, "pong")
	})
}

// TestDriverReplace is the REPLACE shape: a driver builds the engine with its
// own hertz options and returns it through NewServer.
type replaceDriver struct{}

func (replaceDriver) CreateServer(context.Context, string, Config) (*Server, error) {
	h := server.New(server.WithHostPorts("127.0.0.1:0"), server.WithTLS(&tls.Config{MinVersion: tls.VersionTLS12}))
	return NewServer(h), nil
}

func TestDriverReplace(t *testing.T) {
	var d Driver = replaceDriver{}
	svr, err := d.CreateServer(context.Background(), "api", Config{})
	assert.That(t, err).Nil()
	assert.Number(t, svr.Hertz().GetOptions().TLS.MinVersion).Equal(uint16(tls.VersionTLS12))
}
