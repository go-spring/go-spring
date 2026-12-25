# HTTP Server

`starter-http-server` 把标准库 `net/http` server 作为 Go-Spring bean 运行。每个 `${spring.http.<name>}` 条目
是一个 `gs.Server`，由应用的 `Driver` bean 装配，并像其他 server starter（`starter-gin`、`starter-echo`……）
一样由应用生命周期统一管理。没有内置的默认 HTTP server：没有配置条目的进程不开端口。
不需要 Driver 也不需要配置的 stdlib server 用 `gs.ListenAndServe(addr, h)`——`gs.Run` 加一个 `net/http`
server（`h` 为 nil 时服务 `http.DefaultServeMux`）；TLS、中间件和多个 server 归本 starter。

- **标准兼容**：完全兼容 `net/http`，路由与 handler 保持标准库写法。
- **唯一接缝是 Driver**：应用的 `Driver` bean 负责装配 server——路由、中间件、最终服务的 `http.Handler`。
- **灵活扩展**：任何实现 `http.Handler` 的路由框架（gin、chi、gorilla/mux）都可以设为 handler。
- **优雅关闭**：启动与关闭由应用生命周期统一管理，适合生产环境。

## 快速开始

```go
package main

import (
	"context"
	"net/http"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	// 标准库的路由与 handler 写法，挂在 server 自己的 mux 上。
	s.ServeMux().HandleFunc("/hello", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("Hello, Go-Spring!"))
	})
	return s, nil
}

func init() {
	// 条目通过 spring.http.api.driver 指名这个 bean。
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

应用启动后，在浏览器访问 `http://localhost:9090/hello` 即可看到响应。

## 配置项

每个 `${spring.http.<name>}` 条目一个 server：

| 配置项 | 说明 | 默认值 |
| --- | --- | --- |
| `spring.http.<name>.addr` | 监听地址 | —（必填） |
| `spring.http.<name>.driver` | 装配 server 的 `Driver` bean 名 | 容器中唯一的那一个 |
| `spring.http.<name>.read-timeout` | 读取请求的超时时间（含 header） | `5s` |
| `spring.http.<name>.write-timeout` | 写入响应的超时时间 | `5s` |
| `spring.http.<name>.idle-timeout` | 空闲连接的超时时间 | `60s` |
| `spring.http.<name>.tls.enabled` / `cert-file` / `key-file` / `ca-file` | HTTPS；`ca-file` 要求客户端证书 | 关闭 |

`spring.http.default-driver` 指定所有没写 `driver` 的条目共用的 `Driver` bean，基线里写一次即可。

```properties
spring.http.api.addr=:8080
spring.http.api.driver=api
```

没有 `enabled` 开关：没有 `${spring.http.*}` 条目的进程不注册 server——要开就写条目，或者用 `gs.ListenAndServe`。

## 路由机制

starter 的 `DefaultDriver` 构建标准装配——一个按条目配置好的 `http.Server`，里面是 `ServeMux`——
应用的 `Driver` bean 在其上挂路由。`Server.ServeMux()` 就是一个普通的 `*http.ServeMux`，
用惯用的 `Handle`/`HandleFunc` 注册路由；`Server.SetHandler` 替换 server 服务的 handler，中间件放在这里。

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Server, error)
}
```

`Driver` 是 bean，构造时可以注入其他 bean；条目用 `driver` 键指名它。

```go
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

type UserController struct{}

func (c *UserController) Hello(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "Hello, %s!", r.FormValue("user"))
}

// logging 是记录请求日志的标准 HTTP 中间件。
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

type apiDriver struct {
	c *UserController // 注入：Driver 是 bean
}

func (d *apiDriver) CreateServer(ctx context.Context, name string, config StarterHTTPServer.Config, runtime *inbound.Runtime) (*StarterHTTPServer.Server, error) {
	s, err := StarterHTTPServer.DefaultDriver{}.CreateServer(ctx, name, config, runtime)
	if err != nil {
		return nil, err
	}
	mux := s.ServeMux()
	mux.HandleFunc("/hello", d.c.Hello)
	// 中间件包住 mux，成为 server 服务的 handler。
	s.SetHandler(logging(mux))
	return s, nil
}

func init() {
	// UserController 作为普通 Bean 注册，可以注入到 Driver 里。
	gs.Provide(new(UserController))
	gs.Provide(func(c *UserController) StarterHTTPServer.Driver { return &apiDriver{c} }).Name("api")
}

func main() {
	gs.Run()
}
```

## 路由集成

Gin、chi、gorilla/mux 等常见 HTTP 路由框架都实现了 `http.Handler` 接口，
因此在 Driver 里通过 `Server.SetHandler` 把它们设为 server 的 handler 即可集成。

这种集成方式不改变第三方框架本身的用法。路由、中间件、参数解析等能力仍由对应框架处理，
Go-Spring 只负责把最终的 `http.Handler` 作为 HTTP server 的路由入口。

### 集成 Gin

```go
package main

import (
	"context"
	"log"

	"github.com/gin-gonic/gin"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// newRouter 用原生 API 构建路由器。
func newRouter() http.Handler {
	// 创建 Gin 引擎，路由可以用 Gin 原生 API 定义。
	g := gin.Default()
	// 注册 Gin 中间件。
	g.Use(func(c *gin.Context) {
		log.Printf("%s %s", c.Request.Method, c.Request.URL.Path)
		c.Next()
	})
	// 注册 Gin 路由。
	g.GET("/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"message": "pong"})
	})
	// Gin Engine 实现了 http.Handler，可以作为 server 的 handler。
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

### 集成 gorilla/mux

```go
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/gorilla/mux"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// logging 是记录请求日志的标准 HTTP 中间件。
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// newRouter 用原生 API 构建路由器。
func newRouter() http.Handler {
	// 创建 gorilla/mux 路由器，路由可以用 gorilla/mux 原生 API 定义。
	m := mux.NewRouter()
	// 注册 gorilla/mux 中间件。
	m.Use(logging)
	// 注册 gorilla/mux 路由。
	m.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pong"))
	})
	// gorilla/mux Router 实现了 http.Handler，可以作为 server 的 handler。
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

### 集成 chi

```go
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http-server"
)

// logging 是记录请求日志的标准 HTTP 中间件。
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// newRouter 用原生 API 构建路由器。
func newRouter() http.Handler {
	// 创建 chi 路由器，路由与中间件可以用 chi 原生 API 定义。
	c := chi.NewRouter()
	// 注册 chi 中间件。
	c.Use(logging)
	// 注册 chi 路由。
	c.Get("/ping", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pong"))
	})
	// chi Router 实现了 http.Handler，可以作为 server 的 handler。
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

## 生命周期

server 是一个普通的 `gs.Server`：`Run` 立即绑定监听器，等待就绪信号后开始服务；`Stop` 调用 `http.Server.Shutdown`，
让在途请求完成。starter 自己的 `Server` 是这样实现的：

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

尽早绑定端口可以让端口冲突这类启动错误尽早暴露，而服务会等到其他所有 server 就绪才开始：
健康检查接口不会在应用其余部分能够处理流量之前就可用了。

```go
// Stop 优雅地关闭 HTTP server，允许在途请求完成。
func (s *Server) Stop(ctx context.Context) error {
	return s.svr.Shutdown(ctx)
}
```

当应用收到停止信号（如 `SIGINT` 或 `SIGTERM`）时，Go-Spring 会自动调用每个 `gs.Server` 的 `Stop` 方法，包括这一个。
