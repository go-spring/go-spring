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

package StarterEcho

import (
	"context"
	"crypto/tls"
	"net/http"

	"github.com/labstack/echo/v4"
	"go-spring.org/log"
	"go-spring.org/stdlib/errutil"
)

// Driver interface defines how to assemble one Echo server instance — THE
// extension point, and the only place routes, middleware and engine tuning live:
// the starter mounts nothing. It is a CONTAINER BEAN: the starter registers the
// bundled [DefaultDriver] unconditionally, and an application may contribute its
// own Driver bean — the entry's ${driver} key decides which one an instance
// uses. Because a custom driver is a bean, it may inject the handlers and beans
// it needs at wiring time.
//
// Every instance under ${spring.echo} is built through a Driver. When several
// Driver beans coexist, each instance selects one by name via its ${driver} key
// (spring.echo.<name>.driver = <bean-name>); the key may stay empty only while
// the bundled [DefaultDriver] is the sole Driver bean — once the application
// contributes its own, leaving it empty is an ambiguity error that names the
// candidates — and naming a missing bean fails startup. name is the instance's
// own name, so one driver serving several instances can tell them apart.
//
// The driver owns the FULL assembly and returns the [Server] complete — the
// engine with its routes mounted, the http.Server, the TLS config. The bundled
// [DefaultDriver] is the standard assembly: a bare engine (echo.New, no
// middleware) wrapped in an http.Server configured from [Config]. Two
// customization shapes:
//
//   - ADD to the default: call [DefaultDriver.CreateServer] (or embed
//     DefaultDriver), then mount routes and middleware on [Server.Echo].
//
//   - REPLACE: build the engine and the http.Server entirely your own way and
//     return them through [NewServer].
//
// It returns an error when assembly fails (a misconfigured TLS block fails
// here, at construction, instead of on the first request).
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}

// DefaultDriver is the default implementation of the Driver interface: the
// standard assembly with no routes and no middleware.
type DefaultDriver struct{}

// CreateServer builds a bare *echo.Echo and wraps it in an HTTP server
// configured from c.
func (DefaultDriver) CreateServer(ctx context.Context, name string, c Config) (*Server, error) {
	e := echo.New()
	e.HideBanner = true
	var tlsConf *tls.Config
	if c.TLS.Enabled {
		var err error
		tlsConf, err = c.TLS.BuildServer()
		if err != nil {
			return nil, errutil.Explain(err, "echo: build TLS")
		}
	}
	// No separate header-timeout config: read-header time reuses ReadTimeout
	// (also bounds slowloris-style slow-header attacks).
	svr := &http.Server{
		Addr:              c.Addr,
		Handler:           e,
		ReadTimeout:       c.ReadTimeout,
		ReadHeaderTimeout: c.ReadTimeout,
		WriteTimeout:      c.WriteTimeout,
		IdleTimeout:       c.IdleTimeout,
	}
	log.Debug(ctx, log.TagAppDef, "create echo server success", func() []log.Field {
		return []log.Field{log.String("name", name), log.String("addr", c.Addr)}
	})
	return NewServer(e, svr, tlsConf), nil
}
