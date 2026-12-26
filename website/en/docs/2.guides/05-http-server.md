# HTTP Server

`starter-http/server` runs a standard-library `net/http` server as a Go-Spring
bean. Each `${spring.http.<name>}` entry becomes one `gs.Server`, built by an
application `Driver` bean and managed by the application lifecycle like every
other server starter (`starter-gin`, `starter-echo`, ...). There is no
built-in default HTTP server: a process that configures no entry opens no port.
For a stdlib server with no Driver and no properties, `gs.ListenAndServe(addr, h)`
is `gs.Run` plus one `net/http` server (a nil `h` serves `http.DefaultServeMux`);
TLS, middleware and several servers are this starter's.

- **Standard compatible**: fully compatible with `net/http`; routes and handlers keep the standard library style.
- **One seam, the Driver**: the application's `Driver` bean assembles the server — the routes, the middleware, the `http.Handler` served.
- **Flexible extension**: any router that implements `http.Handler` (gin, chi, gorilla/mux) can be set as the handler.
- **Graceful shutdown**: startup and shutdown are managed uniformly by the application lifecycle.

## Quick Start

```go
package main

import (
	"context"
	"net/http"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	// Standard library routing and handler style, on the server's own mux.
	s.ServeMux().HandleFunc("/hello", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("Hello, Go-Spring!"))
	})
	return s, nil
}

func init() {
	// The entry names this bean through spring.http.api.driver.
	gs.Provide(func() StarterHTTPServer.Driver { return apiDriver{} }).Name("api")
}

func main() {
	gs.Run()
}
```

```properties
spring.http.api.addr=127.0.0.1:9090
spring.http.api.driver=api
```

After the application starts, visit `http://localhost:9090/hello` in a browser to see the response.

## Configuration Items

One server per `${spring.http.<name>}` entry:

| Configuration item | Description | Default value |
| --- | --- | --- |
| `spring.http.<name>.addr` | Listen address | — (required) |
| `spring.http.<name>.driver` | Name of the `Driver` bean that assembles the server | the single one in the container |
| `spring.http.<name>.read-timeout` | Timeout for reading requests (headers included) | `5s` |
| `spring.http.<name>.write-timeout` | Timeout for writing responses | `5s` |
| `spring.http.<name>.idle-timeout` | Timeout for idle connections | `60s` |
| `spring.http.<name>.tls.enabled` / `cert-file` / `key-file` / `ca-file` | HTTPS; `ca-file` requires client certificates | off |

`spring.http.default-driver` names the `Driver` bean every entry with no `driver`
key of its own uses, so a baseline can set it once.

```properties
spring.http.api.addr=:8080
spring.http.api.driver=api
```

There is no `enabled` switch: a process without an `${spring.http.*}` entry
registers no server — the opt-in is either an entry or `gs.ListenAndServe`.

## Routing Mechanism

The starter's `DefaultDriver` builds the standard assembly — a `ServeMux` in an
`http.Server` configured from the entry — and the application's `Driver` bean
mounts routes on it. `Server.ServeMux()` is a plain `*http.ServeMux`, so routes
are registered with the usual `Handle`/`HandleFunc`; `Server.SetHandler`
replaces the handler the server serves, which is where middleware goes.

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Server, error)
}
```

The `Driver` is a bean, so it can use other beans through dependency injection,
and the entry's `driver` key names it.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

type UserController struct{}

func (c *UserController) Hello(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "Hello, %s!", r.FormValue("user"))
}

// logging is standard HTTP middleware used to record request logs.
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

type apiDriver struct {
	c *UserController // injected: the Driver is a bean
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	mux := s.ServeMux()
	mux.HandleFunc("/hello", d.c.Hello)
	// Middleware wraps the mux and becomes the handler the server serves.
	s.SetHandler(logging(mux))
	return s, nil
}

func init() {
	// UserController is registered as a regular Bean and can be injected into the Driver.
	gs.Provide(new(UserController))
	gs.Provide(func(c *UserController) StarterHTTPServer.Driver { return &apiDriver{c} }).Name("api")
}

func main() {
	gs.Run()
}
```

## Routing Integration

Common HTTP routing frameworks such as Gin, chi, and gorilla/mux all implement the `http.Handler` interface,
so they can all be integrated by setting them as the server's handler through `Server.SetHandler` inside the Driver.

This integration method does not change the usage of the third-party framework itself. Routing, middleware, parameter parsing, and other capabilities are still handled by the corresponding framework.
Go-Spring is only responsible for using the final `http.Handler` as the routing entry point of the HTTP server.

### Integrating Gin

```go
package main

import (
	"context"
	"log"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

// newRouter builds the router with its native API.
func newRouter() http.Handler {
	// Create a Gin engine; routes can be defined with Gin's native API.
	g := gin.Default()
	// Register Gin middleware.
	g.Use(func(c *gin.Context) {
		log.Printf("%s %s", c.Request.Method, c.Request.URL.Path)
		c.Next()
	})
	// Register Gin routes.
	g.GET("/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"message": "pong"})
	})
	// Gin Engine implements http.Handler, so it can be the server's handler.
	return g
}

// apiDriver is the net/http server's Driver: the standard assembly, with the
// router set as the handler the server serves.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	s.SetHandler(newRouter())
	return s, nil
}

func main() {
	gs.Provide(func() StarterHTTPServer.Driver { return apiDriver{} }).Name("api")
	gs.Run()
}
```

### Integrating gorilla/mux

```go
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/gorilla/mux"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

// logging is standard HTTP middleware used to record request logs.
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// newRouter builds the router with its native API.
func newRouter() http.Handler {
	// Create a gorilla/mux router; routes can be defined with the gorilla/mux native API.
	m := mux.NewRouter()
	// Register gorilla/mux middleware.
	m.Use(logging)
	// Register gorilla/mux routes.
	m.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pong"))
	})
	// gorilla/mux Router implements http.Handler, so it can be the server's handler.
	return m
}

// apiDriver is the net/http server's Driver: the standard assembly, with the
// router set as the handler the server serves.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	s.SetHandler(newRouter())
	return s, nil
}

func main() {
	gs.Provide(func() StarterHTTPServer.Driver { return apiDriver{} }).Name("api")
	gs.Run()
}
```

### Integrating chi

```go
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

// logging is standard HTTP middleware used to record request logs.
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// newRouter builds the router with its native API.
func newRouter() http.Handler {
	// Create a chi router; routes and middleware can be defined with chi's native API.
	c := chi.NewRouter()
	// Register chi middleware.
	c.Use(logging)
	// Register chi routes.
	c.Get("/ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pong"))
	})
	// chi Router implements http.Handler, so it can be the server's handler.
	return c
}

// apiDriver is the net/http server's Driver: the standard assembly, with the
// router set as the handler the server serves.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	s.SetHandler(newRouter())
	return s, nil
}

func main() {
	gs.Provide(func() StarterHTTPServer.Driver { return apiDriver{} }).Name("api")
	gs.Run()
}
```

## Lifecycle

The server is a plain `gs.Server`: `Run` binds the listener immediately, waits for the readiness signal, then serves; `Stop` calls `http.Server.Shutdown` so in-flight requests complete. The starter's own `Server` implements it:

```go
func (s *Server) Run(ctx context.Context, sig gs.ReadySignal) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return errutil.Explain(err, "http: listen on %s", s.addr)
	}
	<-sig.TriggerAndWait()
	err = s.svr.Serve(ln)
	if errutil.IsServerClosed(err) {
		return nil
	}
	return errutil.Explain(err, "http: serve server %q", s.name)
}
```

Binding the port early surfaces startup errors such as port conflicts as early as possible, while serving waits for every other server to be ready: the health check endpoint is not available before the rest of the application can serve traffic.

```go
// Stop gracefully shuts the HTTP server down and allows in-flight requests to complete.
func (s *Server) Stop(ctx context.Context) error {
	return s.svr.Shutdown(ctx)
}
```

When the application receives a stop signal (such as `SIGINT` or `SIGTERM`), Go-Spring automatically calls the `Stop` method of every `gs.Server`, including this one.
