# 第一层：项目骨架 + 配置

> 目标：让项目能启动，Gin 能监听端口，访问任意接口能返回 JSON 响应。

---

## 步骤 1：初始化 Go Module

```bash
mkdir GopherAI && cd GopherAI
go mod init GopherAI
```

这一步生成 `go.mod`，相当于 Python 的 `requirements.txt` + 项目名声明。Go 用 module 路径作为所有 import 的前缀。

---

## 步骤 2：创建配置文件和配置加载

### 2.1 配置文件 `config/config.toml`

```toml
[mainConfig]
appName = "GopherAI"
host = "0.0.0.0"
port = 9090
```

TOML 是 Go 社区常用的配置格式，比 JSON 可读性强，比 YAML 不容易缩进出错。

> **对比 Python**：FastAPI 通常用 `.env` + `pydantic.BaseSettings`，Go 这边用 TOML + 结构体映射。

### 2.2 配置结构体 `config/config.go`

```go
package config

import (
    "log"
    "github.com/BurntSushi/toml"
)

// 每个 TOML 段对应一个结构体
type MainConfig struct {
    Port    int    `toml:"port"`
    AppName string `toml:"appName"`
    Host    string `toml:"host"`
}

// Config 是总配置，嵌套各子配置
type Config struct {
    MainConfig `toml:"mainConfig"`
}

var config *Config

func InitConfig() error {
    if _, err := toml.DecodeFile("config/config.toml", config); err != nil {
        log.Fatal(err.Error())
        return err
    }
    return nil
}

// GetConfig 懒加载单例
func GetConfig() *Config {
    if config == nil {
        config = new(Config)
        _ = InitConfig()
    }
    return config
}
```

**关键点解释：**

- `toml:"port"` 是 **struct tag**，告诉 TOML 解析器字段和配置文件的映射关系。类似 Python 的 `pydantic.Field(alias="port")`。
- `var config *Config` 是包级变量（全局单例），`GetConfig()` 第一次调用时初始化，后续复用。
- Go 没有 Python 的 `__init__` 或装饰器，单例靠"判空 + 初始化"实现。

> **设计决策**：为什么用懒加载而不是 `init()` 函数？因为 `init()` 的执行顺序依赖包导入顺序，不够可控。懒加载让调用者决定何时初始化。

---

## 步骤 3：定义统一响应结构体

### 3.1 业务状态码 `common/code/code.go`

```go
package code

type Code int64

const (
    CodeSuccess       Code = 1000
    CodeInvalidParams Code = 2001
    CodeServerBusy    Code = 4001
)

var msg = map[Code]string{
    CodeSuccess:       "success",
    CodeInvalidParams: "请求参数错误",
    CodeServerBusy:    "服务繁忙",
}

func (code Code) Msg() string {
    if m, ok := msg[code]; ok {
        return m
    }
    return msg[CodeServerBusy]
}
```

**关键点解释：**

- `type Code int64` 定义了自定义类型。Go 没有 enum，用 `const + iota` 或直接赋值常量来模拟。
- `func (code Code) Msg() string` 是给 `Code` 类型**绑定方法**。相当于 Python 里给类写 `def msg(self)`。
- `map[Code]string` 是 Go 的字典，等价于 Python 的 `dict[int, str]`。

> **对比 Python**：FastAPI 通常用 `HTTPException(status_code=400, detail="xxx")`，这里是自定义业务码，和 HTTP 状态码分离，HTTP 永远返回 200，业务成功失败看 `status_code` 字段。

### 3.2 统一响应 `controller/common.go`

```go
package controller

import "GopherAI/common/code"

type Response struct {
    StatusCode code.Code `json:"status_code"`
    StatusMsg  string    `json:"status_msg,omitempty"`
}

func (r *Response) CodeOf(code code.Code) Response {
    if nil == r {
        r = new(Response)
    }
    r.StatusCode = code
    r.StatusMsg = code.Msg()
    return *r
}

func (r *Response) Success() {
    r.CodeOf(code.CodeSuccess)
}
```

**关键点解释：**

- `json:"status_code"` 是 JSON 序列化的 tag，Gin 调用 `c.JSON()` 时自动按这个名字输出。
- `omitempty` 表示字段为零值时不输出到 JSON 中。
- `*Response` 是指针接收者，方法内修改会影响原对象。如果用 `Response`（值接收者），修改的是副本。

> **这是 Go 和 Python 最大的区别之一**：Python 的 `self` 永远是引用，Go 要自己决定用值还是指针。

---

## 步骤 4：搭建 Gin 路由框架

### 4.1 路由入口 `router/router.go`

```go
package router

import "github.com/gin-gonic/gin"

func InitRouter() *gin.Engine {
    r := gin.Default()

    // 第一个路由分组：/api/v1
    enterRouter := r.Group("/api/v1")
    {
        // 用户相关路由（不需要鉴权）
        RegisterUserRouter(enterRouter.Group("/user"))
    }

    return r
}
```

**关键点解释：**

- `gin.Default()` 创建带 Logger 和 Recovery 中间件的引擎。`Recovery` 会捕获 panic，防止整个服务挂掉。
- `r.Group("/api/v1")` 创建路由分组，所有子路由都带 `/api/v1` 前缀。
- 花括号 `{}` 在这里**纯粹是代码可读性**，Go 不像 Python 用缩进分块，花括号让分组视觉上更清晰。它不创建作用域。

> **对比 FastAPI**：FastAPI 用 `APIRouter(prefix="/api/v1")`，然后 `app.include_router(router)`。Gin 是直接在 Group 上注册。思路一样，语法不同。

### 4.2 用户路由（先占位）`router/user.go`

```go
package router

import "github.com/gin-gonic/gin"

func RegisterUserRouter(r *gin.RouterGroup) {
    // 后面第二层再填充具体 handler
    r.GET("/ping", func(c *gin.Context) {
        c.JSON(200, gin.H{"message": "pong"})
    })
}
```

先写一个 `/api/v1/user/ping` 测试路由，确认框架能跑。

---

## 步骤 5：编写入口文件 `main.go`

```go
package main

import (
    "GopherAI/config"
    "GopherAI/router"
    "fmt"
)

func StartServer(addr string, port int) error {
    r := router.InitRouter()
    return r.Run(fmt.Sprintf("%s:%d", addr, port))
}

func main() {
    conf := config.GetConfig()
    host := conf.MainConfig.Host
    port := conf.MainConfig.Port

    err := StartServer(host, port)
    if err != nil {
        panic(err)
    }
}
```

**关键点解释：**

- `r.Run(":9090")` 启动 HTTP 服务，这是阻塞调用，服务会一直运行直到进程被杀。
- `fmt.Sprintf("%s:%d", addr, port)` 是格式化字符串，`%s` 字符串、`%d` 整数。类似 Python 的 `f"{addr}:{port}"`。
- `panic(err)` 是 Go 的"程序崩溃"，相当于 Python 的 `raise SystemExit`。启动失败就直接崩，合理。

> **Go 的错误处理**：没有 try/catch，用 `if err != nil` 逐层传递。这是从 Python 转 Go 最需要适应的地方。

---

## 步骤 6：安装依赖并运行

```bash
go get github.com/gin-gonic/gin
go get github.com/BurntSushi/toml

go run main.go
```

访问 `http://localhost:9090/api/v1/user/ping`，应返回：

```json
{"message": "pong"}
```

---

## 本层完成后的项目结构

```
GopherAI-v1/
├── main.go
├── go.mod
├── config/
│   ├── config.go
│   └── config.toml
├── router/
│   ├── router.go
│   └── user.go
├── controller/
│   └── common.go
└── common/
    └── code/code.go
```

---

## 本层核心知识点回顾

| 知识点 | Go 写法 | Python 对比 |
|--------|---------|-------------|
| 配置加载 | TOML + struct tag | `.env` + `pydantic.BaseSettings` |
| 单例模式 | 包级变量 + 懒加载 | 模块级变量（Python 模块天然单例） |
| 路由注册 | `r.Group()` + `r.GET()` | `APIRouter(prefix=...)` |
| 响应封装 | 自定义 struct + `c.JSON()` | Pydantic model + `JSONResponse` |
| 错误处理 | `if err != nil` | `try/except` |
| 指针 vs 值 | `*Response` 指针接收者 | Python 不需要关心，一切都是引用 |

---

## 思考题

1. `gin.Default()` 和 `gin.New()` 有什么区别？如果不想要默认的日志输出，应该用哪个？
2. 为什么 `GetConfig()` 返回的是 `*Config`（指针）而不是 `Config`（值）？如果返回值会有什么问题？
