# Getting Started

This document helps you quickly get started with Go-Spring and create your first application.

## Requirements

- Go 1.26+ (using the latest Go version is always recommended)
- Go modules enabled

## Creation Methods

There are two ways to create a Go-Spring project:

1. **Create manually from scratch**
    * Suitable for beginners who want to understand how the framework works.

2. **Use `gs init` to create a template project**
    * Generates a complete project skeleton with directory structure, configuration files, and dependency management in one command. Suitable for starting development quickly.

## Create Manually from Scratch

### Installation

Install the Go-Spring core framework:

```bash
go get go-spring.org/spring@latest
```

### Initialize the Project

```bash
mkdir hello-go-spring
cd hello-go-spring
go mod init hello
```

### First Example: Compatible with Standard `net/http`

Go-Spring is fully compatible with Go's standard library. You do not need to change your existing coding habits.

Create `main.go`:

```go
package main

import (
	"context"
	"net/http"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// The Driver assembles the net/http server: the standard assembly from the
// starter, then the routes on its mux.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	s.ServeMux().HandleFunc("/echo", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("Hello Go-Spring!"))
	})
	return s, nil
}

func init() {
	// Register the Driver bean the ${spring.http.api} entry names.
	gs.Provide(func() StarterHTTPServer.Driver { return apiDriver{} }).Name("api")
}

func main() {
	// Start the Go-Spring application
	// Compared with `http.ListenAndServe(":8080", nil)`, `gs.Run()` additionally provides:
	//   ✅ automatic configuration file loading (YAML/properties/ENV)
	//   ✅ an out-of-the-box dependency injection container
	//   ✅ complete Bean lifecycle management
	//   ✅ graceful shutdown support
	gs.Run()
}
```

```properties
# conf/app.properties — one net/http server instance
spring.http.api.addr=127.0.0.1:9090
spring.http.api.driver=api
```

The `spring.http.api` entry becomes one HTTP server; its address and port are yours to set.

Run the application:

```bash
go run main.go
```

Test the endpoint:

```bash
curl http://127.0.0.1:9090/echo
# Output: Hello Go-Spring!
```

As you can see, with just one `gs.Run()`, you get a fully functional Go-Spring application.

### Second Example: Using Dependency Injection

Dependency injection is a core feature of Go-Spring. Let's see how to use it to organize code.

```go
package main

import (
	"net/http"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

func init() {
	// Register a HelloService object in the IoC container
	gs.Provide(&HelloService{})

	// Register a HelloHandler object in the IoC container
	gs.Provide(&HelloHandler{})

	// Register the HTTP server's Driver, while also receiving a HelloHandler object
	gs.Provide(func(h *HelloHandler) StarterHTTPServer.Driver {
		return &apiDriver{h: h}
	}).Name("api")
}

type HelloService struct{}

func (s *HelloService) SayHello(name string) string {
	return "Hello, " + name + "!"
}

type HelloHandler struct {
	HelloService *HelloService `autowire:""` // Inject the HelloService object through autowire
}

func (h *HelloHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	msg := h.HelloService.SayHello("Go-Spring")
	_, _ = w.Write([]byte(msg))
}

// apiDriver mounts the handler on the net/http server's mux.
type apiDriver struct{ h *HelloHandler }

func (d *apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	s.ServeMux().HandleFunc("/hello", d.h.ServeHTTP)
	return s, nil
}

func main() {
	gs.Run()
}
```

With `spring.http.api.addr=127.0.0.1:9090` and `spring.http.api.driver=api` in the configuration file, run it and visit:

```bash
curl http://127.0.0.1:9090/hello
# Output: Hello, Go-Spring!
```

## Use `gs init` to Create a Project

<!-- To be added -->
