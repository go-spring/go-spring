# 组件与 Starter 机制

Starter 是 Go-Spring 推荐的组件模块化方式。
它可以把一组 Bean 的注册逻辑、配置绑定、启用条件和生命周期管理封装在独立包中，
让应用通过一次导入即可获得完整的组件能力。

对于业务应用来说，Starter 的价值在于降低集成成本：
数据库、Redis、HTTP Server、pprof 等基础设施不需要在每个项目里重复编写初始化代码。
对于组件作者来说，Starter 则提供了一套清晰的封装约定，便于发布、复用和维护。

## 核心机制

Starter 通常通过 Go 的 `init()` 函数完成注册。
应用只需要导入 starter 包，包内的注册逻辑就会在程序启动前执行：

```go
import _ "go-spring.org/starter-gorm-mysql"
```

空白导入适合只触发副作用注册的场景。只要 starter 包能够被 Go linker 看到，
Go-Spring 就可以在应用启动时发现并处理它注册的 Bean、Module 或 Group。

需要注意的是，引入 starter 并不等于立即创建实例。
Go-Spring 的 IoC 容器会**按需实例化** Bean：
只有被依赖、满足条件并进入容器创建流程的对象，才会真正完成初始化。

## 注册形式

Starter 常见的注册形式有两种：`gs.Provide` 和 `gs.Module`。
它们分别面向简单单实例、动态注册逻辑和多实例配置场景。

### Provide：注册单个 Bean

`gs.Provide` 用于直接注册一个 Bean，适合组件提供单个实例的场景。
通过链式调用可以同时声明配置注入、启用条件、Bean 名称和销毁函数。

```go
package starter

import (
	"go-spring.org/spring/gs"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func init() {
	// 基础用法
	gs.Provide(NewDB)

	// 完整用法：配置注入 + 条件启用 + 生命周期管理
	gs.Provide(NewDB, gs.TagArg("${spring.gorm}")).
		Condition(gs.OnProperty("spring.gorm.dsn")). // 属性存在时才创建
		Destroy(CloseDB)                             // 销毁时清理资源
}

type Config struct {
	DSN string `value:"${dsn}"`
}

func NewDB(config Config) (*gorm.DB, error) {
	return gorm.Open(mysql.Open(config.DSN), &gorm.Config{})
}

func CloseDB(db *gorm.DB) error {
	sqlDB, _ := db.DB()
	return sqlDB.Close()
}
```

在上面的示例中，`gs.TagArg("${spring.gorm}")` 表示将 `spring.gorm` 前缀下的配置绑定到构造函数参数；
`gs.OnProperty("spring.gorm.dsn")` 表示只有配置了该属性时才启用这个 Bean。

### Module：按条件动态注册

`gs.Module` 适合注册逻辑需要根据配置或环境动态展开的场景。
它可以在注册阶段读取配置，并据此决定注册哪些 Bean。

```go
package starter

import (
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// 注册 Module，支持前置 Condition
	gs.Module(
		// 仅当 enable-mysql 为 true 时才注册
		gs.OnProperty("enable-mysql").HavingValue("true"),
		func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
			// 根据配置动态决定注册逻辑
			if s, _ := p.Value("enable-readonly"); s == "true" {
				r.Provide(NewReadOnlyDB)
			} else {
				r.Provide(NewDB)
			}
			return nil
		})
}
```

当一个 starter 需要根据配置切换实现、注册一组相关 Bean，或者执行较复杂的条件判断时，
`gs.Module` 比单纯的 `gs.Provide` 更合适。

### Module（续）：每个配置条目注册一个 Bean

多个同类型的实例——多数据库、多 Redis、多客户端——同样用 `gs.Module` 注册。
Module 把组件前缀下的条目绑出来，为每个条目注册一个命名 Bean，条目的 key 就是 Bean 名称。

```go
package starter

import (
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// 仅当 spring.gorm 下有配置时才注册
	gs.Module(gs.OnProperty("spring.gorm"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// 每个条目一个命名 DB：条目的 key 就是 Bean 名称
		return conf.BindEach(p, "${spring.gorm}", func(name string, cfg DBConfig) error {
			r.Provide(NewDB, gs.IndexArg(0, gs.ValueArg(cfg))).Name(name).Destroy((*DB).Close)
			return nil
		})
	})
}
```

这类配置通常写成字典结构：key 作为 Bean 名称，value 作为对应实例的配置。

```yaml
spring:
  gorm:
    db1:
      dsn: "root:123456@tcp(localhost:3306)/gorm?charset=utf8mb4&parseTime=True&loc=Local"
    db2:
      dsn: "root:123456@tcp(localhost:3306)/gorm?charset=utf8mb4&parseTime=True&loc=Local"
```

一个条目要注册多个 Bean、或者要把 Bean 以接口类型导出时，也只有在 Module 里做得到，所以官方 Starter 的多实例注册都写成这种形式。

## 自定义 Starter

官方 Starter 在组件前缀下为每个条目注册一个命名客户端（仅多实例，无默认单实例）。
自定义 Starter 也建议遵循这一约定，这样应用侧的配置和使用方式会更加统一。
注册代码就是上一节那段 `gs.Module`。

建议遵循以下命名与配置规范：

- 配置前缀使用 `spring.xxx` 或 `spring.xxx.yyy` 格式，并与组件名称保持一致。
- 前缀下的每个条目是一个命名实例，字典 key 即为应用注入时使用的 Bean 名称。
- 资源型组件应提供 `Destroy` 函数，确保应用停止时可以优雅释放连接、文件句柄或后台任务。

## 官方 Starter

Go-Spring 开箱即用提供了一些常见基础组件的 Starter，可直接用于应用开发。

| Starter | 说明 |
|---------|------|
| `starter-gorm-mysql` | MySQL 集成，基于 GORM |
| `starter-redigo` | Redis 集成，基于 redigo |
| 内置 HTTP Server | 详见 [内置 HTTP Server](05-http-server.md) |
| `starter-pprof` | pprof 性能分析服务 |
