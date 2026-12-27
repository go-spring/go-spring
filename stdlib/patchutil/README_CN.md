# patchutil

[English](README.md) | [中文](README_CN.md)

`patchutil` 提供一个反射工具，用于清掉 `reflect.Value` 内部的 read-only
标记，从而给未导出字段赋值。容器用它对带 `autowire`/`inject`/`value` 标签或
匿名嵌入的未导出字段做装配——这属于支持能力，但不推荐，优先把字段导出。它依赖
`reflect.Value` 的内部布局，因此具有 Go 版本敏感性。

## 使用方式

```go
import (
    "reflect"
    "go-spring.org/stdlib/patchutil"
)

f := patchutil.PatchValue(reflect.ValueOf(&obj).Elem().FieldByName("secret"))
f.SetString("new value")
```

### API 列表

- `PatchValue(v reflect.Value) reflect.Value` —— 返回同一个 `Value`，
  但已清掉 `flagRO` 位，之后 `Set` 即便原本指向未导出字段也能成功。

## 许可证

Apache License 2.0，详见 [LICENSE](../../LICENSE)。
