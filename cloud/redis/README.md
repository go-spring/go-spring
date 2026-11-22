# redis 命令面：流式风格原则

`Cmdable` 的类型化命令方法模拟官方 Redis 命令的数据流：**调用链从左到右就是
argv 从左到右。**

```go
// SET key value EX 10 NX
c.Set(ctx, "k", "v").Ex(10).Nx()

// ZADD key NX CH score member
c.ZAdd(ctx, "k").Nx().Ch().Add(1, "a")

// HEXPIRE key seconds GT FIELDS numfields field
c.HExpire(ctx, "k", 60).Gt().Fields("a")
```

命令入口只承载**必填前缀**——从命令字开始，到第一个可选项为止；其后的每个词
（包括被可选词隔开的必填载荷）都是链式节点，按调用顺序追加。因此像 `ZADD`、
`GEOADD`、`HEXPIRE` 这类"可选词在必填载荷之前"的命令，载荷也是节点
（`Add`/`Fields`）；漏写载荷等价于发出一句不完整的命令，由服务端报语法错。

### 取舍标准是可读性，不是"是否必填"

- 必填但不在开头的词，一律做成节点；
- 即使在开头，如果裸参数的含义/顺序不够直观（多个同类型位置参数、`min/max`、
  `dst/src`、`source/destination` 之类），也可以提升为节点，让调用处自解释：

```go
// 参数名在调用点消失，读不出谁是谁：
//   ZRangeByScore(ctx, "k", "0", "10")     // 0 是 min 还是 max？
//   ZRangeStore(ctx, "dst", "src", 0, -1)  // 写目标是 dst 还是 src？

// 改成节点后自解释：
c.ZRangeByScore(ctx, "k").Min("0").Max("10")
c.ZRangeStore(ctx).To("dst").From("src").Index(0, -1)
```

min/max 边界与 dst/src 目标已按此迁移。其余按"是否容易读错"逐个判断，不做一刀切：
类型可区分（`string` vs slice）、通用约定（`key`/`member`、`start`/`stop`）、对称操作
（`GeoDist` 两个成员）以及 `key`、`bit`、`offset` 这类单参数，照旧放入口。

## 三条细则

### 1. 会改变回复形状的可选项，必须独立入口

Go 的返回类型不能随链式调用变化，所以凡是改变回复形状的可选项，都不能做成链式
节点，只能拆成独立方法（必要时再加新类型）：

| 官方命令 | 入口拆分 |
|---|---|
| `LPOP key [count]` | `LPop`（bulk）/ `LPopN`（array） |
| `ZRANDMEMBER key [count [WITHSCORES]]` | `ZRandMember` / `ZRandMemberN` / `ZRandMemberWithScores` |
| `ZRANK key member [WITHSCORE]` | `ZRank` / `ZRankWithScore` |
| `ZADD ... INCR score member` | `ZAdd` / `ZAddIncr` |
| `ZPOPMAX/ZPOPMIN [count]` | 回复形状相同，**不应**拆成 `N` 变体，用可选参数或链式 `Count` |

**判断顺序：先看回复形状决定入口，再看可选性决定是否成链式节点。**

### 2. 成组出现的可选参数，做一个节点

官方语法里必须成对/成组出现的词，用一个链式节点表达，不要拆成多个独立节点，
否则类型系统会允许写出发不出去的 argv：

- `LIMIT offset count` → `Limit(offset, count)`
- `BITCOUNT key [start end [BYTE|BIT]]` → `Range(start, end)` + `Byte()`/`Bit()`
- `BITPOS key bit [start [end [BYTE|BIT]]]` 的 start 可单独出现，保留 `Start(start)`；
  end 只能与 start 成对，并进 `Range(start, end)`

### 3. `args ...any` 只做逃生口

可选词只要可穷举（`REV`、`LIMIT`、`WEIGHTS`、`AGGREGATE`、`NX`、`XX`、`GT`、`LT`、
`CH`…），就必须有具名链式节点；`args ...any` 只留给无法穷举的命令或未来新增词，
不作为可选参数的默认通道。必填的成对数据（`HSET` 的 field/value、`MSET` 的 k/v、
`HSETEX` 的 `Fields(pairs...)`）按原样透传，由服务端校验。

## 类型约定

- 整数参数与回复统一用 `int64`。
- 0/1 型回复（`HEXISTS`、`SISMEMBER`、`SETNX`…）返回 `int64`，调用方对 0 判断。
- TTL/时间保持裸 `int64`，单位由方法名表达（`Expire` 秒、`PExpire` 毫秒），
  不使用 `time.Duration`（避免静默取整或为精度切换命令字）。
- batch（pipeline）里的 nil 回复扫成 `T` 的零值，不产生 `ErrNil`；需要区分
  nil 与零值时走单命令路径。
