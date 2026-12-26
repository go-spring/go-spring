# 快速开始

本文档帮助你快速上手 Go-Spring，创建第一个应用。

## 环境要求

- Go 1.26+（始终推荐使用最新 Go 版本）
- Go modules 启用

## 创建方式

创建 Go-Spring 项目有两种方式：

1. **手动从零创建**
    * 适合想要理解框架工作原理的初学者。

2. **使用 `gs init` 创建模板项目**
    * 一键生成包含目录结构、配置文件、依赖管理的完整项目骨架，适合快速开始开发。

## 手动从零创建

### 安装

安装 Go-Spring 核心框架：

```bash
go get go-spring.org/spring@latest
```

### 初始化项目

```bash
mkdir hello-go-spring
cd hello-go-spring
go mod init hello
```

### 第一个示例：兼容标准 `net/http`

Go-Spring 可以完美兼容 Go 标准库，你不需要改变现有的编码习惯。

创建 `main.go`:

```go
package main

import (
	"context"
	"net/http"

	"go-spring.org/spring/gs"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

// Driver 负责装配 net/http server：starter 的标准装配，再在它的 mux 上挂路由。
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
	// 注册 ${spring.http.api} 条目指名的 Driver bean。
	gs.Provide(func() StarterHTTPServer.Driver { return apiDriver{} }).Name("api")
}

func main() {

	// 启动 Go-Spring 应用
	// 对比 `http.ListenAndServe(":8080", nil)`，`gs.Run()` 额外提供：
	//   ✅ 自动加载配置文件（YAML/properties/ENV）
	//   ✅ 开箱即用的依赖注入容器
	//   ✅ 完整的 Bean 生命周期管理
	//   ✅ 优雅关闭支持
	gs.Run()
}
```

`spring.http.api` 条目对应一个 HTTP server，地址和端口由你配置：

```properties
# conf/app.properties — 一个 net/http server 实例
spring.http.api.addr=127.0.0.1:9090
spring.http.api.driver=api
```

运行应用：

```bash
go run main.go
```

测试接口：

```bash
curl http://127.0.0.1:9090/echo
# Output: Hello Go-Spring!
```

你看，只需要一句 `gs.Run()`，你就得到了一个功能完整的 Go-Spring 应用。

### 第二个示例：使用依赖注入

这是 Go-Spring 的核心特性，让我们看看如何使用依赖注入组织代码。

```go
package main

import (
	"net/http"

	"go-spring.org/spring/gs"
	"context"
	StarterHTTPServer "go-spring.org/starter-http/server"
)

func init() {
	// 注册一个 HelloService 对象到 IoC 容器
	gs.Provide(&HelloService{})

	// 注册一个 HelloHandler 对象到 IoC 容器
	gs.Provide(&HelloHandler{})

	// 注册 HTTP server 的 Driver，同时也接收一个 HelloHandler 对象
	gs.Provide(func(h *HelloHandler) StarterHTTPServer.Driver {
		return &apiDriver{h: h}
	}).Name("api")
}

type HelloService struct{}

func (s *HelloService) SayHello(name string) string {
	return "Hello, " + name + "!"
}

type HelloHandler struct {
	HelloService *HelloService `autowire:""` // 通过 autowire 注入 HelloService 对象
}

func (h *HelloHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	msg := h.HelloService.SayHello("Go-Spring")
	_, _ = w.Write([]byte(msg))
}

// apiDriver 把 handler 挂在 net/http server 的 mux 上。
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

运行后访问：

```bash
curl http://127.0.0.1:9090/hello
# Output: Hello, Go-Spring!
```

## 使用 `gs init` 创建项目

<!-- 待补充 -->
