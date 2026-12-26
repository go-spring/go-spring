# Components and the Starter Mechanism

Starter is the component modularization approach recommended by Go-Spring.
It can encapsulate the registration logic, configuration binding, enablement conditions, and lifecycle management for a group of Beans in an independent package,
allowing an application to obtain complete component capabilities with a single import.

For business applications, the value of Starter is that it reduces integration costs:
infrastructure such as databases, Redis, HTTP Server, and pprof does not need repeated initialization code in every project.
For component authors, Starter provides a clear set of encapsulation conventions, making publishing, reuse, and maintenance easier.

## Core Mechanism

A Starter usually completes registration through Go's `init()` function.
An application only needs to import the starter package, and the registration logic in the package will execute before the program starts:

```go
import _ "go-spring.org/starter-gorm-mysql"
```

Blank imports are suitable for scenarios where only side-effect registration is triggered. As long as the starter package can be seen by the Go linker,
Go-Spring can discover and process the Beans, Modules, or Groups it registered when the application starts.

It is important to note that importing a starter does not mean instances are created immediately.
Go-Spring's IoC container **instantiates Beans on demand**:
only objects that are depended on, satisfy conditions, and enter the container creation process will actually be initialized.

## Registration Forms

There are two common registration forms for Starters: `gs.Provide` and `gs.Module`.
They are intended for simple single instances, dynamic registration logic, and multi-instance configuration scenarios respectively.

### Provide: Register a Single Bean

`gs.Provide` is used to directly register a Bean and is suitable when a component provides a single instance.
Through chained calls, you can declare configuration injection, enablement conditions, Bean names, and destroy functions at the same time.

```go
package starter

import (
	"go-spring.org/spring/gs"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func init() {
	// Basic usage
	gs.Provide(NewDB)

	// Complete usage: configuration injection + conditional enablement + lifecycle management
	gs.Provide(NewDB, gs.TagArg("${spring.gorm}")).
		Condition(gs.OnProperty("spring.gorm.dsn")). // Create only when the property exists
		Destroy(CloseDB)                             // Clean up resources on destroy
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

In the example above, `gs.TagArg("${spring.gorm}")` means binding the configuration under the `spring.gorm` prefix to the constructor argument;
`gs.OnProperty("spring.gorm.dsn")` means this Bean is enabled only when that property is configured.

### Module: Dynamically Register by Condition

`gs.Module` is suitable when registration logic needs to expand dynamically based on configuration or environment.
It can read configuration during the registration phase and decide which Beans to register accordingly.

```go
package starter

import (
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Register a Module, supporting a preceding Condition
	gs.Module(
		// Register only when enable-mysql is true
		gs.OnProperty("enable-mysql").HavingValue("true"),
		func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
			// Dynamically determine registration logic based on configuration
			if s, _ := p.Value("enable-readonly"); s == "true" {
				r.Provide(NewReadOnlyDB)
			} else {
				r.Provide(NewDB)
			}
			return nil
		})
}
```

When a starter needs to switch implementations based on configuration, register a group of related Beans, or perform more complex conditional checks,
`gs.Module` is more suitable than using only `gs.Provide`.

### Module Again: One Bean per Configuration Entry

Several instances of the same type — multiple databases, Redis instances or clients — are registered with `gs.Module` as well.
The module binds the entries under the component prefix and registers one named bean for each; the entry key becomes the bean name.

```go
package starter

import (
	"go-spring.org/spring/conf"
	"go-spring.org/spring/gs"
	"go-spring.org/stdlib/flatten"
)

func init() {
	// Register only when something is configured under spring.gorm
	gs.Module(gs.OnProperty("spring.gorm"), func(ctx context.Context, r gs.BeanProvider, p flatten.Storage) error {
		// One named DB per entry: the entry key is the bean name
		return conf.BindEach(p, "${spring.gorm}", func(name string, cfg DBConfig) error {
			r.Provide(NewDB, gs.IndexArg(0, gs.ValueArg(cfg))).Name(name).Destroy((*DB).Close)
			return nil
		})
	})
}
```

This type of configuration is usually written as a dictionary: the key is the Bean name, and the value is the configuration for the corresponding instance.

```yaml
spring:
  gorm:
    db1:
      dsn: "root:123456@tcp(localhost:3306)/gorm?charset=utf8mb4&parseTime=True&loc=Local"
    db2:
      dsn: "root:123456@tcp(localhost:3306)/gorm?charset=utf8mb4&parseTime=True&loc=Local"
```

A module can also register more than one bean per entry, or export a bean under an interface; that is why every official Starter writes its multi-instance registration this way.

## Custom Starter

Official Starters register one named client per entry under the component prefix (multi-instance only, with no default singleton).
Custom Starters are also recommended to follow this convention so that application-side configuration and usage remain more consistent.
The registration is the `gs.Module` shown in the previous section.

It is recommended to follow these naming and configuration conventions:

- Use `spring.xxx` or `spring.xxx.yyy` as the configuration prefix, and keep it consistent with the component name.
- Each entry under the prefix is one named instance; the dictionary key is the Bean name the application injects.
- Resource components should provide a `Destroy` function to ensure that connections, file handles, or background tasks can be gracefully released when the application stops.

## Official Starters

Go-Spring provides some common infrastructure component Starters out of the box, which can be used directly for application development.

| Starter | Description |
|---------|------|
| `starter-gorm-mysql` | MySQL integration, based on GORM |
| `starter-redigo` | Redis integration, based on redigo |
| Built-in HTTP Server | See [Built-in HTTP Server](/en/docs/2.guides/05-http-server.md) |
| `starter-pprof` | pprof performance profiling service |
