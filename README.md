# logs

基于 `log/slog` 的 Go 日志库，提供多路输出、彩色打印、文件轮转、远程传输等能力。

---

## 快速开始

```go
package main

import "github.com/injoyai/logs/v2"

func main() {
    // 开箱即用
    logs.Debug("调试信息")
    logs.Info("普通信息")
    logs.Error("错误信息")

    // 计时
    defer logs.Spend("操作耗时: ")()

    // 自定义实体，写入文件
    logs.New("业务日志").
        SetSelfLevel(logs.LevelInfo).
        WriteToFile("./output/{type}.log",
            logs.WithMaxSize(100),
            logs.WithMaxAge(30),
        ).
        Println("这是一条业务日志")
}
```

---

## 安装

```bash
go get github.com/injoyai/logs/v2
```

依赖：[`fatih/color`](https://github.com/fatih/color)、[`lumberjack`](https://github.com/natefinch/lumberjack)。

---

## 日志等级

从低到高，handler 只输出 **>= 设定等级** 的日志：

| 等级  | 常量         | 说明 |
| ----- | ------------ | ---- |
| ALL   | `LevelAll`   | 全部 |
| TRACE | `LevelTrace` | 追溯 |
| DEBUG | `LevelDebug` | 调试 |
| READ  | `LevelRead`  | 读取 |
| WRITE | `LevelWrite` | 写入 |
| INFO  | `LevelInfo`  | 信息 |
| WARN  | `LevelWarn`  | 警告 |
| ERROR | `LevelError` | 错误 |
| NONE  | `LevelNone`  | 无   |

```go
logs.SetLevel(logs.LevelDebug)       // 全局设置
entity.SetLevel(logs.LevelWarn)      // 单个实体设置
```

---

## 核心概念

### Entity  日志实体

`Entity` 是核心类型，包装 `slog.Logger`。每个 `Entity` 拥有独立的名称、标签、颜色、等级和输出目标。

```go
e := logs.New("模块A")                        // 同名返回同一实例

e.SetTag("v1.0", "生产").                      // 链式配置
  SetColor(color.FgCyan).
  SetShowColor(true).
  SetLevel(logs.LevelDebug)
```

### Formatter  输出格式

控制日志行的输出格式：

```go
e.SetFormatter(logs.DefaultFormatter)   // [名称] 日期 时间 文件:行 [标签] 内容
e.SetFormatter(logs.TimeFormatter)      // HH:MM:SS [名称] [标签] 内容
e.SetFormatter(logs.JsonFormatter)      // JSON 格式

// 自定义格式
e.SetFormatter(logs.FormatFunc(func(r *logs.FormatRecord) string {
    return r.Msg
}))
```

### Writer  输出目标

所有输出目标统一实现 `io.Writer`，通过 `SetWriter` / `AddWriter` 挂载。

---

## 预设日志函数

所有预设函数自带颜色和标签：

| 函数      | 颜色 | 级别    | 说明             |
| --------- | ---- | ------- | ---------------- |
| `Trace()` | 绿色 | TRACE   | 请求链路追溯     |
| `Debug()` | 黄色 | DEBUG   | 调试输出         |
| `Read()`  | 蓝色 | READ    | 数据读取         |
| `Write()` | 蓝色 | WRITE   | 数据写入         |
| `Info()`  | 青色 | INFO    | 一般信息         |
| `Warn()`  | 品红 | WARN    | 警告             |
| `Error()` | 红色 | ERROR   | 错误（不退出）   |
| `Fatal()` | 红色 | ERROR   | 错误后 `os.Exit` |
| `Panic()` | 红色 | ERROR   | 错误后 `panic`   |

每种函数都有 `Xxxf` 格式化版本，如 `Infof("value=%d", v)`。

---

## 输出目标

### 控制台

```go
e.WriteToConsole()                      // 默认已启用
logs.EnableStdoutFilter()               // 终端输入关键词实时过滤
logs.StopStdoutFilter()
```

### 文件（自动轮转）

```go
e.WriteToFile("./logs/{type}.log",
    logs.WithMaxSize(100),              // 单文件上限 100MB
    logs.WithMaxBackups(10),            // 保留 10 个旧文件
    logs.WithMaxAge(30),                // 保留 30 天
    logs.WithCompress(true),            // 压缩旧文件
)
// {type} 替换为实体名，如 "./logs/业务日志.log"
```

### TCP

```go
// 客户端  发送日志到远端
e.WriteToTCPClient("192.168.1.100:10086")

// 服务端  作为广播源
w, _ := logs.NewTCPServer(10086)
e.AddWriter(w)

// DialTCP  连接到远端并读取日志
logs.DialTCP("0.0.0.0:10086", func(p []byte) {
    fmt.Print(string(p))
})
```

### HTTP

```go
e.WriteToHTTPServer("POST", "http://log-collector:8080/ingest",
    logs.WithTimeout(5 * time.Second),
    logs.WithInsecureSkipVerify(false),
)
```

### 消息总线 (Trunk)

发布-订阅模式：

```go
e.WriteToTrunk()                        // 发布

key := logs.Trunk.Subscribe(1024, func(data []byte) {
    fmt.Print(string(data))
})
defer logs.Trunk.Unsubscribe(key)       // 取消订阅
```

### 自定义 Writer

```go
e.SetWriter(myWriter)                   // 覆盖
e.AddWriter(myWriter)                   // 追加

type MyOutput struct{}
func (m *MyOutput) Write(p []byte) (int, error) { ... }
```

---

## 全局批量设置

```go
logs.SetLevel(logs.LevelDebug)               // 等级
logs.SetShowColor(true)                      // 颜色
logs.SetFormatter(logs.TimeFormatter)        // 格式
logs.SetWriter(w)                            // 覆盖输出
logs.AddWriter(w)                            // 追加输出
logs.WriteToTCPClient("127.0.0.1:10086")    // 所有日志写入 TCP
```

---

## 结构化日志

```go
e.Log(logs.LevelInfo, "请求完成",
    "method", "GET",
    "url", "/api/users",
    "latency", 12*time.Millisecond,
)

sub := e.With("service", "gateway", "env", "prod")
sub.Log(logs.LevelWarn, "连接池即将耗尽", "active", 98)
```

---

## 颜色与 Carriage Return

```go
e.SetShowColor(true)                    // 默认已启用
e.SetColor(color.FgBlue)                // 选择颜色

// 原地刷新输出（适合进度条）
w := logs.NewCarriageReturnWriter(logs.Stdout)
e.AddWriter(w)
```

颜色仅对终端和标记 `ColorWriter` 的 writer 生效，文件/网络不会产生多余 ANSI 码。

---

## Logger 适配器

```go
var logger *logs.Logger                  // 用于依赖注入
logger.Debug("调试信息")
logger.Infof("格式化: %s", val)
```

---

## 输出格式示例

**DefaultFormatter：**

```
[模块A] 2026-07-24 15:04:05 entity.go:392 [v1.0] 这是一条日志 key=value
```

**TimeFormatter：**

```
15:04:05 [模块A] [v1.0] 这是一条日志 key=value
```

**JsonFormatter：**

```json
{"name":"模块A","time":"2026-07-24 15:04:05","tag":["v1.0"],"msg":"这是一条日志","key":"value"}
```
