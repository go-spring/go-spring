# Go-Spring

<div>
   <img src="https://img.shields.io/github/license/go-spring/spring" alt="license"/>
   <img src="https://img.shields.io/github/go-mod/go-version/go-spring/spring" alt="go-version"/>
   <img src="https://img.shields.io/github/v/release/go-spring/spring?include_prereleases" alt="release"/>
   <a href="https://codecov.io/gh/go-spring/spring" >
      <img src="https://codecov.io/gh/go-spring/spring/branch/main/graph/badge.svg?token=SX7CV1T0O8" alt="test-coverage"/>
   </a>
   <a href="https://goreportcard.com/report/go-spring.org/spring">
      <img src="https://goreportcard.com/badge/go-spring.org/spring" alt="Go Report Card"/>
   </a>
   <a href="https://deepwiki.com/go-spring/spring">
      <img src="https://deepwiki.com/badge.svg" alt="Ask DeepWiki">
   </a>
</div>

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

**Go-Spring 是一个面向现代 Go 应用开发的高性能框架，灵感源自 Java 生态的 Spring / Spring Boot。**
其设计理念深度融合 Go 语言原生特性，既传承了 Spring 生态成熟的开发范式——依赖注入（DI）、自动配置与生命周期管理，
又规避了传统框架可能带来的复杂度与性能开销。
Go-Spring 让开发者在保持 Go 原生风格与执行效率的同时，尽享高层抽象与自动化开发带来的便利。

**无论你开发单体应用，还是构建微服务分布式系统，Go-Spring 都能提供统一而灵活的开发体验。**
框架以"开箱即用"的方式简化项目初始化，减少样板代码编写，且不强制侵入式架构，让开发者专注于业务逻辑的实现。
Go-Spring 致力于提升开发效率、增强可维护性、保障系统一致性，是 Go 语言生态中颇具里程碑意义的开发框架。

## 1. 🚀 特性一览

Go-Spring 融合了成熟的依赖注入与自动配置设计思想，秉持 Go 语言"大道至简"的哲学，
提供了丰富实用的特性，助力开发者高效构建现代 Go 应用：

1. ⚡ **极致启动性能，运行零反射**
   - 基于 Go 原生 `init()` 机制预注册 Bean，**无运行时扫描**，启动耗时仅毫秒级别；
   - 仅在**初始化阶段**使用反射完成依赖注入，初始化后**全程零反射运行**，性能媲美手写代码。

2. 🧩 **无侵入式 IoC 容器**
   - 不强制接口依赖或继承结构，业务逻辑保持原生 Go 风格，真正做到无侵入；
   - 支持单独使用依赖注入，亦可全栈框架开发，灵活不绑定，完全兼容 Go 标准库；
   - 提供完备的 Bean 生命周期管理，原生支持 `Init` 和 `Destroy` 钩子。

3. 💉 **灵活多样的 Bean 依赖注入**
   - 支持多种注入方式：结构体字段注入、构造函数注入、构造函数参数注入；
   - 支持按类型、名称、标签多种匹配策略，覆盖各类场景需求。

4. 🏷️ **便捷的 Value 配置绑定**
   - 配置值直接绑定到结构体字段，无需手动解析；
   - 支持默认值语法 `${key:=default}`，优雅兜底；
   - 内置字段校验功能，自动检查配置正确性。

5. 🎯 **强大的条件注入系统**
   - 支持根据配置、环境、上下文等条件动态决定 Bean 是否注册；
   - 提供多种常用条件类型，支持逻辑组合（与/或/非）；
   - 为模块化自动装配奠定坚实基础。

6. ⚙️ **分层配置体系**
   - 支持多来源（命令行、环境变量、配置文件、内存）、多格式（YAML、TOML、Properties、JSON）配置加载；
   - 清晰的配置优先级分层，自动覆盖，原生支持多环境隔离；
   - 支持配置导入，可集成远程配置中心，满足云原生部署需求。

7. 🔄 **配置热更新，实时生效**
   - 独创 `gs.Dync[T]` 泛型原生支持热更新，配置变更无需重启应用；
   - **完全兼容 Value 绑定语法**，使用方式一致，简单易上手；
   - 配置自动同步至字段，灰度发布、在线调参一气呵成。

8. 🏗️ **模块化自动装配**
   - 基于条件注入实现模块化自动装配；
   - 模块化设计，按需装配，真正开箱即用；
   - 生态提供丰富的 Starter 模块，快速集成各类功能。

9. 🔌 **清晰的应用运行模型**
   - 抽象 `Runner`（一次性任务）和 `Server`（长期服务）两种运行模型；
   - 内置 HTTP Server 启动器，支持多服务并发启动；
   - 完备的生命周期钩子，支持优雅启停、信号处理。

10. 🧪 **与 `go test` 原生集成的测试能力**
    - `gs.RunTest()` 一键启动容器，自动完成依赖注入；
    - 测试结束自动优雅关闭，无需额外脚手架代码。

11. 🪵 **生态开箱即用的日志系统**
    - Go-Spring 生态提供原生集成的结构化日志模块；
    - 统一日志接口，支持多输出，可适配各类日志实现。

## 2. 📦 安装方式

Go-Spring 使用 Go Modules 管理依赖，安装非常简单：

```bash
go get go-spring.org/spring
```

## 3. 🚀 快速开始

Go-Spring 主打"开箱即用"，下面通过两个示例，快速感受框架的强大能力：
- **示例一**展示 Go-Spring 如何与**标准库完美集成**，无需改变你的编码习惯
- **示例二**展示框架的一些核心特性，诸如依赖注入、配置绑定、动态刷新等

### 示例一：最小 API 服务（与标准库无缝集成）

这个示例展示了 Go-Spring 与标准库 `net/http` 的**完美兼容性**，你可以直接使用标准库写法，框架只负责生命周期管理：

```go
package main

import (
	"net/http"

	"go-spring.org/spring/gs"
)

func main() {
	// 完全使用 Go 标准库 http.Handler 定义路由
	// Go-Spring 不会强制你替换成框架自定义的路由写法
	http.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello world!"))
	})

	// 仅用一行代码启动应用，框架自动接管：
	// - 信号处理（Ctrl+C 优雅退出）
	// - 生命周期管理
	// - 自动等待所有服务退出
	gs.ListenAndServe(":9090", nil)
}
```

访问方式：

```bash
curl http://127.0.0.1:9090/echo
# 输出: hello world!
```

这个最小示例已经体现了 Go-Spring 的设计哲学：

- ✅ **无侵入兼容**：直接使用 Go 标准库 `http`，无需改写任何代码  
- ✅ **零配置启动**：没有繁杂的配置文件，一行 `gs.ListenAndServe(":9090", nil)` 即可运行  
- ✅ **生命周期增强**：框架自动处理信号捕获、优雅退出，省去手写模板代码  
- ✅ **渐进式融入**：你可以只使用生命周期管理，也可以逐步引入 DI 和配置能力  

### 示例二：核心特性展示（依赖注入 + 动态配置）

这个示例展示了 Go-Spring 多项核心特性协同工作，代码中展示了**依赖注入**、**配置绑定**、**动态配置热更新**、**启动时自定义配置**等能力：

```go
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"go-spring.org/spring/gs"
)

const timeLayout = "2006-01-02 15:04:05.999 -0700 MST"

// 在 init() 阶段注册 Bean，基于 Go 原生机制，无需运行时扫描
func init() {
	gs.Provide(&Service{})

	// 参数 s *Service 会被框架自动注入
	gs.Provide(func(s *Service) *gs.HttpServeMux {
		http.HandleFunc("/echo", s.Echo)
		http.HandleFunc("/refresh", s.Refresh)
		return &gs.HttpServeMux{Handler: http.DefaultServeMux}
	})
}

type Service struct {
	// 通过 value 标签将配置值绑定到字段
	StartTime time.Time          `value:"${start-time}"`
	// 使用 gs.Dync[T] 泛型支持热更新，配置变更后自动同步
	RefreshTime gs.Dync[time.Time] `value:"${refresh-time}"`
}

func (s *Service) Echo(w http.ResponseWriter, r *http.Request) {
	str := fmt.Sprintf("start-time: %s refresh-time: %s",
		s.StartTime.Format(timeLayout),
		s.RefreshTime.Value().Format(timeLayout))
	w.Write([]byte(str))
}

func (s *Service) Refresh(w http.ResponseWriter, r *http.Request) {
	// 模拟环境变量变更，触发配置刷新。根据配置优先级规则，环境变量优先级高于内存配置
	os.Setenv("GS_REFRESH-TIME", time.Now().Format(timeLayout))
	// 调用刷新接口，所有使用 Dync 包装的字段都会自动更新
	gs.RefreshProperties(r.Context())
	w.Write([]byte("OK!"))
}

func main() {
	// 在应用启动阶段通过代码设置配置，这属于内存配置层级
	gs.Configure(func(app gs.App) {
		app.Property("start-time", time.Now().Format(timeLayout))
		app.Property("refresh-time", time.Now().Format(timeLayout))
	}).Run()
}
```

访问方式：

```bash
curl http://127.0.0.1:9090/echo     # 查看当前时间（启动时间和刷新时间）
curl http://127.0.0.1:9090/refresh  # 触发热刷新，刷新时间会更新
```

这个示例涵盖了 Go-Spring 众多核心特性：

- ✅ **Bean 注册与依赖注入**：通过 `gs.Provide()` 注册 Bean，框架自动完成依赖注入  
- ✅ **启动自定义配置**：支持在应用启动阶段通过代码动态设置配置，灵活适应不同场景  
- ✅ **配置自动绑定**：`value` 标签直接将配置绑定到结构体字段，无需手动解析  
- ✅ **分层配置体系**：遵循优先级规则，环境变量 > 内存配置 > 默认值，天然支持多环境  
- ✅ **动态配置热更新**：通过 `gs.Dync[T]` 泛型原生支持，配置变更实时生效，无需重启应用  
- ✅ **配置刷新机制**：提供 `gs.RefreshProperties(ctx)` 手动触发配置重新加载，可配合配置中心使用  

## 4. 🧩 Bean 管理

在 Go-Spring 中，**Bean 是应用的核心构建单元**，概念类似于其他依赖注入框架中的"组件"。
整个系统围绕 Bean 的注册、初始化、依赖注入与生命周期管理进行组织。

Go-Spring 的设计哲学是 **"编译期准备就绪，运行极简"**：
- 不依赖运行时扫描，所有 Bean 都在 `init()` 阶段完成注册元信息收集
- 仅在**初始化阶段**使用反射完成依赖注入，初始化后**全程零反射运行**
- 类型安全由 Go 编译器保证，运行性能媲美手写代码

这种设计从根源上避免了传统 IoC 框架因运行时反射带来的性能开销和调试复杂性，
特别适合构建 **高性能、可维护性强的大型系统**。

框架采用"**显式注册 + 标签声明 + 条件装配**"的组合方式：
- **显式注册**：所有 Bean 必须显式注册，没有隐式扫描，依赖关系一目了然
- **标签声明**：通过标签简洁声明注入规则，无需冗余配置
- **条件装配**：支持根据环境动态决定是否注册，天然适配模块化设计

由于不依赖运行时容器扫描，也没有"魔法配置"，这种做法在保证开发体验的同时，
进一步提升了调试和运维的可控性，真正实现了**零侵入、（运行时）零反射**的目标。

### 1️⃣ 注册方式

Go-Spring 提供了两种注册 Bean 的方式：

- **`gs.Provide(objOrCtor, args...)`** - 在 `init()` 函数中注册**全局 Bean**
- **`app.Provide(objOrCtor, args...)`** - 在**应用配置阶段**注册 Bean

示例：

```go
// 在 init() 中注册全局 Bean
func init() {
	gs.Provide(&Service{})        // 注册结构体实例
	gs.Provide(NewService)        // 使用构造函数注册
	gs.Provide(NewRepo, gs.ValueArg("db")) // 构造函数带参数
}

// 在应用配置中注册 Bean
gs.Configure(func(app gs.App) {
	app.Provide(&MyService{})
	app.Provide(&Bootstrap{}).As[gs.Rooter]() // 导出为根 Bean
})
```

> **💡 关于根可达 Bean 与 `Rooter`**  
> Go-Spring 采用**按需实例化**策略——只有被依赖的 Bean、或者本身作为依赖图根的 Bean 才会被实例化。  
> 把 Bean 通过 `.As[gs.Rooter]()` 导出（与导出 `gs.Runner`、`gs.Server` 的方式相同）即可标记为应用的入口点：框架会实例化它，并完成它及其（传递）依赖的全部注入。  

### 2️⃣ 注入方式

Go-Spring 提供了多种灵活的依赖注入方式。

#### 1. 结构体字段注入

通过标签将配置项或 Bean 注入结构体字段，**适合绝大多数场景**，是最常用的注入方式。

```go
type App struct {
	Logger    *Logger      `autowire:""`           // 按类型自动注入 Bean
	Filters   []*Filter    `autowire:"access,*?"`  // 注入多个 Bean，允许不存在
	StartTime time.Time    `value:"${start-time}"` // 绑定配置值
}
```

语法说明：

- `value:"${key}"` 或 `value:"${key:=default}"`：绑定配置值到字段，支持默认值
- `autowire:""`：按**类型**自动注入，类型唯一时直接匹配
- `autowire:"?"`：按类型注入，允许不存在，不存在时字段为 nil
- `autowire:"name?"`：按类型和名称匹配，允许不存在，不存在时字段为 nil
- `autowire:"a,*?"`：先匹配名称为 a，再注入剩余同类型 Bean，注入顺序与注册顺序保持一致
- `autowire:"a,b,c"`：按指定名称精确匹配多个 Bean，顺序严格与声明顺序一致
- `autowire:"a,*?,b"`：精确匹配多个指定名称的 Bean，同时保留剩余其他 Bean，整体有序

#### 2. 构造函数注入

通过函数参数完成自动注入，Go-Spring 会自动推断并匹配依赖 Bean。

```go
func NewService(logger *Logger) *Service {
	return &Service{Logger: logger}
}

gs.Provide(NewService)
```

#### 3. 构造函数参数注入

可通过参数包装器**明确指定每个参数的注入行为**，更适用于复杂构造逻辑。

```go
gs.Provide(NewService,
	gs.TagArg("${log.level}"), // 从配置注入值
	gs.ValueArg(8080),         // 直接注入固定值
	gs.BindArg(connectDB),     // 通过函数处理后注入
)
```

可用的参数类型：

| 参数包装器 | 作用 | 使用场景 |
|-----------|------|---------|
| `gs.TagArg("${key}")` | 从配置中提取值并注入 | 需要把配置值直接作为构造参数 |
| `gs.ContextArg()` | 把应用启动上下文注入 `context.Context` 参数 | 构造函数需要在构造期使用启动上下文 |
| `gs.ValueArg(val)` | 注入固定值 | 明确知道参数值，不需要从容器获取 |
| `gs.IndexArg(i, arg)` | 按参数位置指定注入 | 需要跳过某些参数，或对特定参数自定义注入 |
| `gs.BindArg(fn, args...)` | 通过函数处理后注入 | 需要对注入值做转换或自定义处理 |

这种方式虽然略显繁琐，但给予了你**完全控制注入过程**的能力，在复杂场景下非常有用。

### 3️⃣ 生命周期与配置选项

Go-Spring 提供了丰富的 API 用于配置 Bean 的元信息、生命周期钩子和依赖关系。通过链式调用，你可以完整定义一个 Bean 的所有行为。

```go
gs.Provide(NewService).
	Name("myService").                           // 指定 Bean 名称
	Init(func(s *Service) { ... }).              // 初始化函数
	Destroy(func(s *Service) { ... }).           // 销毁函数
	Condition(gs.OnProperty("feature.enabled")). // 条件注册
	DependsOn(gs.BeanIDFor[*Repo]()).            // 声明显式依赖
	.As[ServiceInterface]().           // 作为接口导出
	.As[gs.Runner]()                   // 支持多接口导出
```

完整配置选项说明：

| 选项 | 作用 | 说明 |
|------|------|------|
| `Name(string)` | 指定 Bean 名称 | 同类型存在多个 Bean 时用于区分，配合 `autowire:"name"` 使用 |
| `Init(fn)` | 初始化函数 | Bean 依赖注入完成后调用，同时支持 `InitMethod("Init")` 按方法名指定 |
| `Destroy(fn)` | 销毁函数 | 应用关闭时调用，同时支持 `DestroyMethod("Close")` 按方法名指定 |
| `DependsOn(...)` | 声明依赖 | 指定 Bean 依赖的其他 Bean，保证正确的初始化顺序 |
| `Condition(...)` | 条件注册 | 只有满足条件才注册当前 Bean，不满足则跳过注册 |
| `.As[T]()` | 接口导出 | 将 Bean 作为接口 T 注册到容器，方便按接口注入；链式多次调用导出多个接口 |

### 4️⃣ 配置类与子 Bean

Go-Spring 支持类似 Spring Boot `@Configuration` 的能力——你可以将一个 Bean 标记为**配置类**，
框架会自动扫描配置类的方法，将方法返回值自动注册为子 Bean。这种方式非常适合模块化组织配置。

#### 使用方式

```go
// 定义配置类
type DataSourceConfig struct {}

// 方法返回值会自动注册为 Bean
func (c *DataSourceConfig) PrimaryDB() *sql.DB {
	// 在这里编写数据库连接创建逻辑
	return &sql.DB{ /* ... */ }
}

// 多个方法可以定义多个相关 Bean
func (c *DataSourceConfig) ReplicaDB() *sql.DB {
	return &sql.DB{ /* ... */ }
}

func init() {
	// 通过 .Configuration(gs.Configuration{}) 标记为配置类，框架会自动扫描并注册所有子 Bean
	gs.Provide(&DataSourceConfig{}).Configuration(gs.Configuration{})
}
```

#### 包含/排除规则

你可以通过正则表达式精确控制哪些方法需要被扫描注册：

```go
func init() {
	// 只包含匹配 New.* 模式的方法
	gs.Provide(&Config{}).Configuration(gs.Configuration{
		Includes: []string{"New.*"}, // 包含模式
		Excludes: []string{"Test.*"}, // 排除模式
	})
}
```

- 如果不指定 `Includes`，默认扫描所有公共方法
- 正则语法遵循 Go 标准 `regexp` 包规范，请避免使用 `*` 这类不完整的正则表达式
- 被扫描的方法必须**返回 Bean 实例**，支持两种签名：`(T)` 或 `(T, error)`

## 5. ⚙️ 配置管理

Go-Spring 的配置体系是**严格类型驱动**的：每次配置访问必须声明一个具体的 Go 类型——
简单类型、结构体、map、切片、或已注册的转换器类型。不存在 `any`/`interface{}` 绑定路径；
目标类型决定了 key 如何解析、分层数据如何合并、值如何转换。同样的约束延伸到 `gs.Dync[T]`：
动态刷新复用完全相同的类型检查管道，热加载时校验失败的值会被原子性地拒绝，不会部分更新应用状态。

Go-Spring 提供了**分层设计、灵活强大**的配置管理体系，支持从多种来源加载配置，原生满足多环境隔离、动态更新等企业级需求。
无论是本地开发、容器化部署，还是云原生架构，Go-Spring 都能提供一致、简洁的配置体验。

框架会在启动时自动合并不同来源的配置项，并按照**优先级规则**自动覆盖，让你无需手动处理配置合并逻辑。

Go-Spring 开箱支持四种主流配置格式：**YAML**（`.yaml`/`.yml`，推荐）、**Properties**（`.properties`）、
**TOML**（`.toml`）和 **JSON**（`.json`），框架会自动根据文件扩展名识别格式。

### 1️⃣ 🔖 配置绑定

Go-Spring 最便捷的配置方式是通过 `value` 标签将配置直接绑定到结构体字段，无需手动解析：

```go
type ServerConfig struct {
	Port    int    `value:"${server.port:=8080}"`      // 带默认值
	Host    string `value:"${server.host:=localhost}"` // 带默认值
	Enabled bool   `value:"${server.enabled:=true}"`   // 布尔类型
}
```

**语法说明：**
- `${key}`：绑定配置键 `key` 的值到字段
- `${key:=default}`：如果配置键不存在，使用 `default` 作为默认值
- 支持几乎所有 Go 基础类型：`int`/`int64`/`uint`/`float64`/`bool`/`string` 等，也支持 `time.Duration` 等自定义类型

### 2️⃣ 📌 配置优先级

Go-Spring 采用清晰的**优先级分层**设计，高优先级配置会自动覆盖低优先级同名配置。优先级从高到低排列如下：

| 优先级 | 配置来源           | 说明 | 使用场景 |
|:------:|----------------|------|---------|
| 1 ⬆️ | **命令行参数**      | `-Dkey=value` | 临时覆盖配置，调试快速验证 |
| 2 | **环境变量**       | 系统环境变量 | 容器化部署，十二要素应用 |
| 3 | **profile 配置** | `app-{profile}.ext` | 多环境隔离（开发/测试/生产） |
| 4 | **app 基础配置**   | `app.ext` | 默认基础配置 |
| 5 | **内存配置**       | `app.Property()` 程序化设置 | 单元测试，动态覆盖 |
| 6 ⬇️ | **标签默认值**      | `${key:=default}` | 最后兜底，缺省值 |

> **💡 优先级规则核心**  
> **后加载的配置优先级更高**，越靠近运行时的配置越优先，符合直觉。  

> **💡 配置导入规则**  
> 无论是基础配置还是 profile 配置，都支持通过 `spring.config.import` 导入外部配置，  
> **后导入的配置优先级高于文件自身原有配置**，按导入顺序依次覆盖。

### 3️⃣ 📝 各配置来源详细说明

#### 1. 命令行参数
使用 `-Dkey=value` 格式注入，优先级最高，适合快速覆盖运行时配置：
```bash
go run main.go -Dserver.port=9090 -Dapp.env=production
```

#### 2. 环境变量
直接读取操作系统环境变量，容器化部署的最佳实践：
```bash
export GS_SERVER_PORT=9090              # 映射到属性键 "server.port"
export GS_SPRING_PROFILES_ACTIVE=dev    # 映射到 "spring.profiles.active"
```

> 💡 带 `GS_` 前缀的环境变量会映射进属性命名空间：去掉前缀、下划线转点号、
> 键转小写——`GS_SERVER_PORT` 映射到 `server.port`。不带前缀的变量按原始
> 键名原样暴露。存在 `.env` 文件时，其中尚未在环境里设置的变量会补充进同
> 一配置层。

#### 3. profile 配置（多环境隔离）
通过激活不同的 profile 实现环境隔离，文件命名格式为 `app-{profile}.{ext}`：
```bash
# 激活 dev 环境
export GS_SPRING_PROFILES_ACTIVE=dev
```
框架会自动加载 `app-dev.yaml`（或其他格式），优先级高于基础配置。profile 配置中导入的配置也遵循后导入优先规则。

#### 4. 基础配置文件
默认加载 `conf/app` 加扩展名（如 `conf/app.yaml`），适合存放通用基础配置：
```
./conf/app.yaml
./conf/app.properties
```
基础配置中支持通过 `spring.config.import` 导入外部配置。

#### 配置导入（import）
无论是基础配置还是 profile 配置，都支持通过 `spring.config.import` 导入外部配置，方便拆分和复用：

```yaml
# app.yaml
spring:
  app:
    imports:
      - "database.yaml"       # 拆分出的数据库配置
      - "redis.yaml"          # 拆分出的 Redis 配置
      - "nacos://server.json" # 从远程配置中心导入（需扩展）
```

导入顺序按声明顺序执行，**后导入的配置会覆盖先导入和原有配置的同名键**。此机制非常适合配置拆分和集成远程配置中心（Nacos、etcd 等）。

#### 5. 应用内存配置
在应用启动阶段通过代码程序化设置配置，常用于测试或动态场景：
```go
gs.Configure(func(app gs.App) {
    app.Property("app.name", "test-app")
    app.Property("feature.enabled", "true")
})
```

#### 6. 结构体标签默认值
通过标签内嵌默认值，作为配置体系的最后兜底：
```go
type Config struct {
	Port int    `value:"${server.port:=8080}"`
	Env  string `value:"${app.env:=development}"`
}
```

## 6. 🔍 条件注入

Go-Spring 借鉴 Spring 的 `@Conditional` 思想，实现了灵活强大的条件注入系统。通过配置、环境、上下文等条件动态决定 Bean
是否注册，实现"按需装配"。这在多环境部署、插件化架构、功能开关、灰度发布等场景中尤为关键。

### 1️⃣ 🎯 常用条件类型

- **`gs.OnProperty("key")`**：当指定配置 key 存在时激活
- **`gs.OnBean[Type]("name")`**：当指定类型/名称的 Bean 存在时激活
- **`gs.OnMissingBean[Type]("name")`**：当指定类型/名称的 Bean 不存在时激活
- **`gs.OnSingleBean[Type]("name")`**：当指定类型/名称的 Bean 是唯一实例时激活
- **`gs.OnFunc(desc string, fn func(ctx context.Context, cc gs.ConditionContext) (bool, error))`**：使用自定义条件逻辑判断是否激活；`ctx` 是启动期的 context，`cc` 用来查询容器，`desc` 说明这条规则检查什么，条件关掉 Bean 时会原样打出

示例：

```go
gs.Provide(NewService).
	Condition(gs.OnProperty("service.enabled"))
```

只有当配置文件中存在 `service.enabled=true` 时，`NewService` 才会注册。

`OnProperty` 还支持表达式判断：在期望值前加上 `expr:` 前缀，配置值在表达式中以 `$` 表示，
通过 `gs.RegisterExpressFunc` 注册的函数也可以在表达式中调用。

```go
gs.Provide(NewService).
	Condition(gs.OnProperty("server.port").HavingValue("expr: int($) > 8080"))
```

`gs.OnExpression` 用于对多个配置项写布尔表达式，配置项以 `${property-name}` 引用。
引用值是字符串，数值比较需使用 `int(${property-name})`；被引用配置项缺失或不是叶子节点时条件求值失败。

```go
gs.OnExpression("int(${server.port}) > 8080 && ${app.env} == 'prod'")
```

### 2️⃣ 🔁 支持组合条件

Go-Spring 支持组合多个条件，构建更复杂的判断逻辑：

- **`gs.Not(...)`** - 对条件取反
- **`gs.And(...)`** - 所有条件都满足时成立
- **`gs.Or(...)`** - 任一条件满足即成立
- **`gs.None(...)`** - 所有条件都不满足时成立

示例：

```go
gs.Provide(NewService).
  Condition(
      gs.And(
          gs.OnProperty("feature.enabled"),
          gs.Not(gs.OnBean[*DeprecatedService]()),
      ),
  )
```

该 Bean 会在 `feature.enabled` 开启且未注册 `*DeprecatedService` 时启用。

## 7. 📦 Module 与 Starter 机制

Go-Spring 借鉴了 Spring Boot 的 Starter 理念，提供了 **Module** 机制来实现自动配置和模块化装配。
通过 Module，你可以将相关的 Bean 组织在一起，实现"开箱即用"的功能模块。

### 1️⃣ 🎯 什么是 Module？

Module 是 Go-Spring 的**条件化配置模块**机制，它可以根据配置属性动态决定是否注册一组相关的 Bean。
这非常适合用于：

- 🧩 **开发各种功能的 Starter**（如 Redis、MySQL、gRPC 等）
- 🏗️ **按功能模块组织代码**，实现松耦合架构
- ⚡ **根据配置自动启用/禁用功能**，真正按需装配

Module 的核心接口非常简洁：

```go
gs.Module(condition gs.Condition, fn func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error)
```

- `condition`：属性条件，只有满足条件时才会执行模块内的 Bean 注册（通常使用 `gs.OnProperty("key")` 创建）
- `fn`：模块初始化函数，在函数内批量注册该模块的所有 Bean
- `r`：Bean 注册器，用法和全局的 `gs.Provide()` 完全一致
- `p`：配置存储，可从中读取配置进行动态绑定

### 2️⃣ 💡 典型场景：自定义 Starter

假设你要开发一个 Redis Starter，可以这样组织代码：

```go
package redis

import (
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/flatten"
)

// Cache 缓存接口
type Cache interface {
	Get(key string) (string, error)
	Set(key string, value string) error
}

func init() {
	// 当检测到 redis.host 配置存在时，自动启用 Redis 模块
	// 如果条件不满足，模块内的 Bean 不会被注册，不影响应用启动
	gs.Module(gs.OnProperty("redis.host"),
		func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
			// 1. 注册 Redis Client，指定名称、初始化方法和销毁方法
			r.Provide(NewRedisClient).
				Name("redisClient").
				InitMethod("Connect").   // 依赖注入完成后调用 Connect 建立连接
				DestroyMethod("Close")   // 应用关闭时调用 Close 释放连接资源

			// 2. 注册基于 Redis 的 Cache 实现，并导出为 Cache 接口
			// 这样其他组件可以按接口注入，与具体实现解耦
			r.Provide(NewRedisCache).
				As[Cache]()

			// 还可以继续注册其他相关的 Bean...
			return nil
		})
}
```

用户使用时非常简单，只需在配置文件中添加：

```yaml
redis:
  host: localhost
  port: 6379
  password: xxx
  db: 0
```

Go-Spring 会自动检测配置，满足条件时自动执行模块注册所有相关 Bean。用户**无需编写任何代码手动注册**，真正做到开箱即用！

### 3️⃣ ✨ 每个配置条目一个 Bean

一类常见场景是**从配置中的 map 批量创建多个同类型 Bean**。
Module 把某个前缀下的条目绑出来，为每个条目注册一个命名 Bean，map key 作为 Bean 名称。使用示例：

```go
// 从配置批量创建多个 HTTP 客户端
gs.Module(gs.OnProperty("http.clients"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
	return conf.BindEach(p, "${http.clients}", func(name string, cfg HTTPClientConfig) error {
		// 每个条目一个 Bean：map key 就是 Bean 名称
		r.Provide(NewHTTPClient, gs.IndexArg(0, gs.ValueArg(cfg))).
			Name(name).
			Destroy(func(c *HTTPClient) error { // 可选：销毁函数用于资源清理
				return c.Close()
			})
		return nil
	})
})
```

对应的 YAML 配置：

```yaml
http:
  clients:
    serviceA:  # map key "serviceA" 会成为这个 Bean 的名称
      baseURL: "http://a.example.com"
      timeout: 30s
    serviceB:  # map key "serviceB" 会成为这个 Bean 的名称
      baseURL: "http://b.example.com"
      timeout: 60s
```

这种方式非常适合**多数据源**、**多租户**、**动态插件**等需要根据配置批量创建 Bean 的场景。
Module 体就是普通代码，所以构造函数可以同时接收注入的 Bean，一个条目也可以注册多个 Bean——比如一个客户端加它的健康指示器。

### 装配与注入内部机制（贡献者向）

- `gs.Provide(objOrCtor, args...)` 收构造函数 `func(...)bean` 或 `func(...)(bean, error)`。**interface 是合法 bean 类型**（`typeutil.IsBeanType` 对 `chan`/`func`/`interface`/pointer-to-struct 为真），尽管 `gs.Provide` doc 注释说「必须是引用类型」。
- ctor 参数用 Arg 助手：`gs.TagArg("name")` 按名、`gs.TagArg("")` 按类型、`gs.TagArg("?")` 可空、`gs.ValueArg(v)` 固定值、`gs.ContextArg()` 应用启动上下文、`gs.IndexArg(n, arg)` 按位置（也是注入可变参数的方式）、`gs.BindArg(fn)` 动态。
- **ctor 首参为 `context.Context` 时，用 `gs.ContextArg()` 标记（或 `gs.ValueArg(ctx)` 传调用方自己的 context），其后每个参数必须显式 `gs.IndexArg(1, ...)`。** 裸 `TagArg`/`ValueArg` 会绑到 index 0 的 ctx 而启动炸；单参裸 `ValueArg` 也炸（`gs_arg.NewArgList` 按位置绑、不跳过 ctx）；没有标记的 `context.Context` 参数不会被注入。凡 `gs.Module` 循环里 `newClient(ctx, name, c)` 都按此写。
- `gs.Module(c gs.Condition, fn)` 接受任意条件——`gs.OnProperty`、`gs.And(...)`、`gs.Not(...)`，`nil` 表示总是运行——和 `.Condition(...)` 同一个类型。条件在 module 体之前评估，module 体里不需要再手工判属性。
- func 类型 arg 注入：`gs.TagArg("?")` → 单个可空 bean（无 bean 时 nil，零值保留，两个 bean 报歧义）；`[]SomeFuncType` → 集合（空切片 / 按名排序）；map 集合 `map[string]Iface` 的 `?` 给**空非 nil map**，判别码须同时容忍空 map 与 nil。`gs.IndexArg(n, gs.TagArg("?"))` 可单独出现，不会被「indexed 与 non-indexed 混用」拒绝。
- ctor 返回值上带 tag 的结构体字段会被 gs autowire（不止直接 `gs.Provide(&Struct{})`）；未带 tag 的 ctor 参数按类型绑，带 tag 的字段随后填。
- gs 只实例化 **root 可达**的 bean（唯一 root = `*gs_app.App`，按类型收 `[]Rooter`/`[]Runner`/`[]Server`）。无 `.As[Rooter/Runner/Server]()` 且不被任何可达 bean 注入的 bean，ctor/Init 都**不执行**（prod 死，单测因手动构造照过）。Init 顺序 **Rooter 先于 Runner**；排序用 `.DependsOn(gs.BeanIDFor[T]())`。排查信号：grep 不到 `.As[T]()` 也搜不到注入者。
- `gs.Provide` / `gs.Module` 必须在应用创建之前调用——即第一次 `gs.Configure`、`gs.Run`、`gs.RunTest` 或 `gs.ListenAndServe` 之前（通常在 `init()` 里，`main()` 里也可以）。创建应用会翻转 `inited`：一旦调了 `gs.Configure(...)`，全局注册就关闭，之后要注册只能走配置回调里的 `app.Provide`。
- `gs.Provide` 返回 `*gs_bean.BeanDefinition`（`spring/gs/internal/`）：外部包能接收并链式调 `.Condition()`/`.Name()`/`.As[T]()`/`.SetFileLine()`，但**不能在签名里命名该类型**；封装 helper 无法返回它。`gs.Provide` 记 `Caller(2)` 作 debug file:line，封装 helper 会指向 helper，要用 `b.SetFileLine(file, line)` + `runtime.Caller(1)` 指回 app。
- `autowire` tag 可以是 `${...}` 配置表达式（wiring 时解析成 bean 名，`:=` 默认值支持）。`autowire:""` 按类型；`autowire:"<name>"` 按名。
- 条件（`OnMissingBean`）在**所有 module 注册完之后**求值：跨 starter 的"默认实现让位"可靠、不依赖 init 顺序；但让位方若**不导出**那个接口类型则看不见别家，默认会静默顶替。
- struct-bean 的**具名结构体字段**（`Cfg Config`）里的 value 标签**不会被绑定**；要拆 Config 必须走构造函数 + `gs.TagArg("${prefix}")`（Config 字段用相对键）。嵌入字段是否绑定未验证（用户否掉嵌入，勿用）。
- `gs.OnOnce` = `gs_cond.And` + 进程级只求值一次并缓存：同进程跑多套配置的测试第二次用首次缓存结果、全部误判。组合条件一律用 **`gs.And`**（无缓存）。
- gs **无 auto-close**：bean 的 Destroy 仅在显式注册时运行。注册形式两种、grep 别只搜单行 `Destroy(`：`.Destroy(fn)` 链式（常跨行）、`.DestroyMethod("name")`。
- `RunTest` 强制 `spring.force-autowire-is-nullable=true`：容器测试里可空/必填**无法区分**，`?` 漏写也全绿；"零 bean 不报错"这类只能靠读码/裸 `gs.Run()` 验证。这是有意为之——生产里必须要求某个依赖的结构体，单测没有别的办法把它放宽——构造函数失败在那里也只是一条 Warn。后果和单个测试怎么关，见 `gs.RunTest` 文档的 "Lenient wiring" 一节。

## 8. 🔁 动态配置

Go-Spring 原生支持**轻量级配置热更新**机制。通过泛型类型 `gs.Dync[T]` 和 `RefreshProperties(ctx)`，
应用可以在运行时实时感知配置变更，无需重启应用。 
这一特性在微服务架构的**灰度发布**、**动态调参**、**配置中心集成**等场景中非常实用。

### 1️⃣ 🌡 使用方式

分为两步：**声明动态字段**和**触发刷新**。

#### 1. 使用 `gs.Dync[T]` 声明动态字段

通过泛型类型 `gs.Dync[T]` 包装字段，框架会自动监听配置变化并实时更新：

```go
type Config struct {
	Version gs.Dync[string] `value:"${app.version}"` // 声明为动态配置
}
```

使用时，通过 `.Value()` 方法获取当前最新值：

```go
version := config.Version.Value() // 总是获取最新值
```

框架会在配置变更时**自动更新**内部值，无需你手动处理。

#### 2. 调用 `RefreshProperties(ctx)` 触发刷新

当外部配置发生变化后，直接调用包级函数 `gs.RefreshProperties(ctx)` 触发刷新
（它作用于最近一次启动的 app，供容器外的组件——如配置中心的 watch 回调——使用）：

```go
func RefreshHandler(w http.ResponseWriter, r *http.Request) {
	// 模拟配置变更（实际场景中通常由配置中心推送变更）
	// 带 GS_ 前缀的环境变量映射进属性命名空间：GS_APP_VERSION -> app.version
	os.Setenv("GS_APP_VERSION", "v2.0.1")
	// 触发刷新，所有 gs.Dync[T] 字段会自动更新。
	// context 承载触发点的字段；把触发点在它上面命名，刷新这一轮的日志才知道自己在讲什么。
	_ = gs.RefreshProperties(r.Context())
	fmt.Fprintln(w, "Version updated!")
}
```

## 9. ⏳ 应用生命周期与服务模型

Go-Spring 将应用运行阶段的组件抽象为两个核心角色：`Runner` 和 `Server`，职责划分清晰：

| 角色 | 执行方式 | 典型场景 |
|:----:|:--------:|---------|
| **Runner** | 一次性执行 | 数据库初始化、缓存预热、数据迁移等启动任务 |
| **Server** | 长期运行 | HTTP 服务、gRPC 服务、WebSocket 服务等 |

所有角色都通过 `.As[Interface]()` 方式注册。

> **设计说明**：早期版本曾包含 `Job` 类型用于后台定时任务，但为了简化模型、降低认知负担，最新版本已将其移除。
> 对于需要持续运行的后台任务，建议直接使用 `Server` 接口实现，在 `Run` 方法中用循环处理即可。

### 1️⃣ 示例：Runner

```go
package main

import (
	"context"
	"fmt"
	"go-spring.org/spring/gs"
)

func init() {
	// 注册 Bootstrap 并导出为 Runner 接口
	gs.Provide(&Bootstrap{}).As[gs.Runner]()
}

type Bootstrap struct{}

func (b *Bootstrap) Run(ctx context.Context) error {
	fmt.Println("Bootstrap: 完成初始化...")
	return nil // 如果返回错误，应用启动会被终止
}

func main() {
	gs.Run()
}
```

### 2️⃣ 📌 自定义 Server

Go-Spring 提供了通用的 `Server` 接口，让你可以方便地集成各种服务组件。
所有注册的 `Server` 都会自动接入应用生命周期，框架会处理**并发启动**、**优雅关闭**、**信号处理**等通用逻辑。

**Server 接口定义：**

```go
type Server interface {
	Run(ctx context.Context, sig ReadySignal) error
	Stop() error
}
```

- `Run(ctx context.Context, sig ReadySignal)`：启动服务，等待启动信号后正式对外提供服务
- `Stop() error`：优雅关闭服务，释放资源

**ReadySignal 接口：**

```go
type ReadySignal interface {
	TriggerAndWait() <-chan struct{}
}
```

`ReadySignal` 的作用是**等待所有 Server 完成监听绑定后，再统一对外提供服务**，避免启动未完成就接受请求导致报错。

### 3️⃣ 示例：HTTP Server 接入

```go
package main

import (
	"context"
	"net"
	"net/http"
	"go-spring.org/spring/gs"
)

func init() {
	gs.Provide(NewServer).As[gs.Server]()
}

type MyServer struct {
	svr *http.Server
}

// NewServer 创建 HTTP 服务实例
func NewServer() *MyServer {
	return &MyServer{
		svr: &http.Server{Addr: ":8080"},
	}
}

func (s *MyServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	// 先完成端口监听绑定
	ln, err := net.Listen("tcp", s.svr.Addr)
	if err != nil {
		return err // 绑定失败直接返回，终止启动
	}
	// 等待所有 Server 完成启动，然后开始接受连接
	<-sig.TriggerAndWait()
	// 正式开始服务
	return s.svr.Serve(ln)
}

func (s *MyServer) Stop() error {
	// 优雅关闭 HTTP 服务
	return s.svr.Shutdown(context.Background())
}
```

### 4️⃣ 示例：gRPC Server 接入

```go
package main

import (
	"context"
	"net"
	"go-spring.org/spring/gs"
	"google.golang.org/grpc"
)

type GRPCServer struct {
	svr *grpc.Server
}

func (s *GRPCServer) Run(ctx context.Context, sig gs.ReadySignal) error {
	lis, err := net.Listen("tcp", ":9595")
	if err != nil {
		return err
	}
	<-sig.TriggerAndWait() // 等待所有服务启动完成
	return s.svr.Serve(lis)
}

func (s *GRPCServer) Stop() error {
	s.svr.GracefulStop() // 优雅停止
	return nil
}
```

### 5️⃣ 💡 多 Server 并发运行

所有通过 `.As[gs.Server]()` 注册的服务，框架会在 `gs.Run()` 时**并发启动**，并统一处理退出信号：

```go
func init() {
	// HTTP 和 gRPC 服务并发运行
	gs.Provide(&HTTPServer{}).As[gs.Server]()
	gs.Provide(&GRPCServer{}).As[gs.Server]()
}
```

收到退出信号（如 Ctrl+C）后，框架会统一调用所有 Server 的 `Stop()` 方法实现优雅关闭。

### 生命周期陷阱（贡献者向）

- **`Run` 绝不能阻塞。** 阻塞的 Runner 让应用永远到不了 "application started successfully"（日志只到 "application starting"），且信号处理器始终没装上，任何 SIGTERM 都被直接杀死（exit 143）。正确写法：`go func(){ ... }()` 后立即 `return nil`；等待 server 副作用的 Runner 同理。
- **就绪信号在所有 Runner 返回之后才触发**，server 的 `TriggerAndWait()` 等它。"等 server 副作用的 Runner"会死锁（注册等就绪、就绪等 Runner）。同步等待 server 副作用的代码一律放后台 goroutine。
- **`gs.Server` 接口已是 `Stop(ctx context.Context) error` 单一路径**，可选 `Stopper`/`StopContext` 已删（2026-09-07）。框架传的 ctx 无取消无 deadline、只带 values，排水时限是各 server 自己的责任（可在 `Stop` 内自建 timeout）。`spring/gs/stopper.go` 的进程级 `type Stopper func(context.Context) error`（带返回值）是另一概念。另有一个**现行**的可选停机接口 `PreStopper`（`PreStop(ctx)`，用于优雅排水）——别把它和已删的 `Stopper`/`StopContext` 混为一谈。它和其它接口一样要显式导出（`.As[gs.PreStopper]()`，2026-12-25 起）才算数：只带 `PreStop` 方法、没导出的 bean，停机时不会被通知。

## 10. 🧪 单元测试

得益于 Go-Spring 的**非侵入式设计**，你完全可以按照 Go 原生方式编写单元测试，并不强制要求使用框架特殊的测试能力。

对于简单的单元测试，直接手动实例化被测试对象，手动传入依赖即可：

```go
func TestMyService(t *testing.T) {
	// 手动创建依赖（可以用 Mock）
	mockRepo := NewMockRepo()
	// 手动实例化被测试服务
	service := NewMyService(mockRepo)

	// 直接测试，不需要启动容器
	result := service.DoSomething()
	assert.Equal(t, "ok", result)
}
```

### 1️⃣ 什么时候用 `gs.RunTest()`

当你需要编写**集成测试**，需要完整启动容器、自动完成依赖注入时，Go-Spring 提供了 `gs.RunTest()` 与 `go test` 原生集成，非常方便：

```go
package main

import (
	"testing"
	"go-spring.org/spring/gs"
	"github.com/stretchr/testify/assert"
)

func TestExample(t *testing.T) {
	// gs.RunTest 自动创建容器、完成依赖注入，测试结束自动关闭
	gs.RunTest(t, func(ts *struct {
		DB    *MyDB    `autowire:""`
		Cache *Cache  `autowire:""`
	}) {
		// 所有依赖已经自动注入，可以直接使用
		result := ts.DB.Query("SELECT ...")
		assert.NotNil(t, result)
	})
}
```

### 2️⃣ ✨ 核心特点

- ✅ **完全原生兼容**：与标准 `go test` 无缝集成，无需特殊测试运行器
- ✅ **自动依赖注入**：在测试参数结构体中声明需要的 Bean，框架自动注入
- ✅ **自动资源清理**：测试结束自动调用销毁方法，优雅关闭

## 11. 📚 与其他框架的对比

下表是 Go-Spring 和其他主流 Go 依赖注入框架的功能对比：

| 功能点 | Go-Spring | Wire | fx | dig |
|:-------|:---------:|:----:|:--:|:---:|
| 运行时 IoC 容器 | ✓ | ✗ | ✓ | ✓ |
| 无运行时扫描（基于 init() 预注册） | ✓ | ✓ | ✗ | ✗ |
| 零反射运行（初始化后无反射） | ✓ | ✓ | ✗ | ✗ |
| 编译期类型校验 | 部分 | ✓ | ✗ | ✗ |
| 条件 Bean 支持 | ✓ | ✗ | ✗ | ✗ |
| 模块化自动装配（Starter 机制） | ✓ | ✗ | ✗ | ✗ |
| 动态配置热更新 | ✓ | ✗ | ✗ | ✗ |
| 生命周期管理 | ✓ | ✗ | ✓ | ✗ |
| 配置属性自动绑定 | ✓ | ✗ | ✗ | ✗ |
| 零侵入设计（无需修改原结构体） | ✓ | ✓ | ✗ | ✓ |

## 12. 🤝 与其他 Go 生态的关系

Go-Spring **并不打算替代任何现有的 Go 框架**，而是扮演"粘合剂"的角色，帮你整合整个 Go 生态。

### 1️⃣ 分层模块栈

整个生态按严格的分层模块组织——依赖单向向下：

| 层 | 模块 | 职责 |
|:---:|---|---|
| 1 | `stdlib` | 零依赖工具 + 纯语义件（HTTP client/server 等） |
| 2 | `log` | 结构化日志引擎 |
| 3 | `spring` | **本模块**：IoC 容器（`gs`）+ 配置引擎（`conf`），仅此而已 |
| 4 | `cloud` | 生态抽象（治理、服务发现、缓存等）——**容器无关**，不 import 任何 spring 包 |
| 5 | `starter` | 70+ 集成模块：三方 SDK + gs 接线 |

全仓口径：**抽象进 cloud，接线与三方 SDK 进 starter**——核心保持极小，生态保持可插拔。

### 2️⃣ 设计理念

Go-Spring 深度尊重 Go 原生生态，框架本身完全兼容标准库和各类第三方框架：

- ✅ **可以配合 Gin/Echo/Chi 等任何 Web 框架使用**，框架不强制替换你的路由写法
- ✅ **可以配合 gRPC/protobuf 生态使用**，自动装配服务
- ✅ **可以通过 starter 配合 dubbo-go/Kitex/tRPC 等 RPC 框架使用**，含集中式超时/重试治理
- ✅ **可以配合 sql/database 或 ORM 框架使用**，配置驱动多数据源
- ✅ **完全兼容 Go 标准库 `net/http`、`context` 等**，无任何侵入改造

### 3️⃣ 定位与分工

| 组件 | Go-Spring 做什么 | 你可以选择 |
|:---:|----------|---------|
| **依赖注入** | ✅ 全权负责 | - |
| **配置管理** | ✅ 全权负责（多来源、热更新） | - |
| **服务治理** | ✅ 集中治理中心（超时/重试/熔断/限流 + 放火演练） | 后端中立 |
| **Web 路由** | 可选择集成 | Gin、Echo、Chi、标准库 `net/http` |
| **RPC 框架** | 可选择集成 | dubbo-go、Kitex、gRPC、tRPC、Thrift |
| **ORM/数据库** | 可选择集成 | GORM、XORM、sqlx、标准库 `database/sql` |
| **日志** | 提供统一接口 | Zap、Logrus、slog 等 |
| **服务发现/注册** | 可通过 Starter 集成 | etcd、Consul、Nacos |

一句话总结：**Go-Spring 帮你管好依赖、配置和治理，其他的交给你熟悉的工具**。

## 13. 📖 进一步学习

想要快速上手？可以看看这些资源：

- 📖 **完整文档**：[go-spring/go-spring](https://github.com/go-spring/go-spring)
- 💡 **示例项目**：[go-spring/examples](https://github.com/go-spring/go-spring/blob/master/website/cn/docs/3.examples/examples.md)
- 📦 **生态 Starter**：[Go-Spring 组织](https://github.com/go-spring) 维护了许多开箱即用的模块

## 14. 🏢 谁在使用 Go-Spring？

多家公司的生产环境正在使用 Go-Spring 构建微服务应用：

- ...

> 如果你的公司或项目也在使用 Go-Spring，欢迎提交 PR 将你的项目展示在这里！

## 15. 💬 问题反馈与交流

- 🐛 **Bug 反馈**：[GitHub Issues](https://go-spring.org/spring/issues)
- 💡 **功能建议**：欢迎提 Issue 参与讨论
- ⭐ **Star 支持**：如果你喜欢这个项目，欢迎给个 star 鼓励我们！

## 16. 🤝 参与贡献

Go-Spring 是一个开源社区驱动的项目，我们欢迎**所有形式的贡献**：

- 修正文档错误
- 修复 Bug
- 提交功能建议
- 贡献新功能
- 分享你的使用经验

请查阅 [CONTRIBUTING_CN.md](../CONTRIBUTING_CN.md) 获取参与方式。

### 💬 QQ 交流群

欢迎加入 QQ 群交流讨论：

<img src="https://raw.githubusercontent.com/go-spring/go-spring-website/master/qq(1).jpeg" width="140" alt="qq-group"/>

### 📱 微信公众号

关注微信公众号获取最新动态：

<img src="https://raw.githubusercontent.com/go-spring/go-spring-website/master/go-spring-action.jpg" width="140" alt="wechat-public"/>

### 🎉 特别鸣谢

感谢 JetBrains 公司提供的 [IntelliJ IDEA](https://www.jetbrains.com/idea/) 开源许可，为项目开发提供了极大便利。

### 🛡️ License

Apache License 2.0，详见 [LICENSE](../LICENSE)。
