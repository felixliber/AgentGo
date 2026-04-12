# 第二层：数据库 + 用户认证

> 目标：用户能注册（邮箱验证码）、登录（返回 JWT），后续接口能通过 JWT 中间件鉴权。

> 前置依赖：第一层（Gin 骨架 + 配置已就绪）

---

## 步骤 1：扩展配置文件

在 `config/config.toml` 中添加 MySQL、Redis、JWT、邮箱配置：

```toml
[emailConfig]
authcode = "your authcode"
email = "your qq email"

[redisConfig]
host = "127.0.0.1"
port = 6379
password = ""
db = 0

[mysqlConfig]
host = "127.0.0.1"
port = 3306
user = "root"
password = "123456"
databaseName = "GopherAI"
charset = "utf8mb4"

[jwtConfig]
expire_duration = 8760
issuer = "huanheart"
subject = "GopherAI"
key = "GopherAI-v1"
```

在 `config/config.go` 中为每段配置定义对应的结构体：

```go
type EmailConfig struct {
    Authcode string `toml:"authcode"`
    Email    string `toml:"email"`
}

type RedisConfig struct {
    RedisPort     int    `toml:"port"`
    RedisDb       int    `toml:"db"`
    RedisHost     string `toml:"host"`
    RedisPassword string `toml:"password"`
}

type MysqlConfig struct {
    MysqlPort         int    `toml:"port"`
    MysqlHost         string `toml:"host"`
    MysqlUser         string `toml:"user"`
    MysqlPassword     string `toml:"password"`
    MysqlDatabaseName string `toml:"databaseName"`
    MysqlCharset      string `toml:"charset"`
}

type JwtConfig struct {
    ExpireDuration int    `toml:"expire_duration"`
    Issuer         string `toml:"issuer"`
    Subject        string `toml:"subject"`
    Key            string `toml:"key"`
}

// 总配置嵌套所有子配置
type Config struct {
    EmailConfig `toml:"emailConfig"`
    RedisConfig `toml:"redisConfig"`
    MysqlConfig `toml:"mysqlConfig"`
    JwtConfig   `toml:"jwtConfig"`
    MainConfig  `toml:"mainConfig"`
}
```

**关键点：匿名字段（嵌入）**

`Config` 里的 `EmailConfig` 没有字段名，这叫**匿名嵌入**。效果是可以直接 `config.Email` 而不用 `config.EmailConfig.Email`。

> **对比 Python**：类似 `dataclass` 的继承，但 Go 用组合代替继承。Go 没有类继承，只有"把一个 struct 嵌到另一个里"。

---

## 步骤 2：初始化 MySQL + GORM

### 2.1 User 模型 `model/user.go`

```go
package model

import (
    "time"
    "gorm.io/gorm"
)

type User struct {
    ID        int64          `gorm:"primaryKey" json:"id"`
    Name      string         `gorm:"type:varchar(50)" json:"name"`
    Email     string         `gorm:"type:varchar(100);index" json:"email"`
    Username  string         `gorm:"type:varchar(50);uniqueIndex" json:"username"`
    Password  string         `gorm:"type:varchar(255)" json:"-"`
    CreatedAt time.Time      `json:"created_at"`
    UpdatedAt time.Time      `json:"updated_at"`
    DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}
```

**关键点解释：**

- `gorm:"primaryKey"` — GORM 的 tag，自动设为主键。
- `json:"-"` — JSON 序列化时**跳过此字段**，密码不返回给前端。
- `gorm.DeletedAt` — 软删除。删除记录时不真的 DELETE，而是填充 `deleted_at` 时间戳。查询时自动过滤已删除的。
- `uniqueIndex` — 数据库层面的唯一索引，防止用户名重复。

> **对比 Python**：SQLAlchemy 用 `Column(String, primary_key=True)` + `__tablename__`。GORM 通过 struct tag 一行搞定，更紧凑。

### 2.2 MySQL 初始化 `common/mysql/mysql.go`

```go
package mysql

import (
    "GopherAI/config"
    "GopherAI/model"
    "fmt"
    "time"
    "gorm.io/driver/mysql"
    "gorm.io/gorm"
)

var DB *gorm.DB

func InitMysql() error {
    host := config.GetConfig().MysqlHost
    port := config.GetConfig().MysqlPort
    dbname := config.GetConfig().MysqlDatabaseName
    username := config.GetConfig().MysqlUser
    password := config.GetConfig().MysqlPassword
    charset := config.GetConfig().MysqlCharset

    dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=%s&parseTime=true&loc=Local",
        username, password, host, port, dbname, charset)

    db, err := gorm.Open(mysql.New(mysql.Config{
        DSN:               dsn,
        DefaultStringSize: 256,
    }), &gorm.Config{})
    if err != nil {
        return err
    }

    // 连接池配置
    sqlDB, _ := db.DB()
    sqlDB.SetMaxIdleConns(10)           // 空闲连接数
    sqlDB.SetMaxOpenConns(100)          // 最大连接数
    sqlDB.SetConnMaxLifetime(time.Hour) // 连接最大存活时间

    DB = db
    return migration()
}

// 自动建表
func migration() error {
    return DB.AutoMigrate(
        new(model.User),
    )
}
```

**关键点解释：**

- `var DB *gorm.DB` — 全局数据库实例，所有 DAO 通过它操作数据库。
- `AutoMigrate` — 根据 struct 定义自动创建/修改表结构。**只加不删**：新增字段会加列，但不会删除已有列。
- DSN 格式 `user:pass@tcp(host:port)/dbname` 是 MySQL 驱动的标准连接串。

> **对比 Python**：FastAPI + SQLAlchemy 用 `create_engine(url)` + `Base.metadata.create_all()`，思路完全一样。

### 2.3 用户 DAO `dao/user/user.go`

```go
package user

import (
    "GopherAI/common/mysql"
    "GopherAI/model"
    "GopherAI/utils"
    "gorm.io/gorm"
)

const (
    UserNameMsg = "GopherAI的账号如下，请保留好，后续可以用账号进行登录 "
)

// 通过账号查询用户是否存在
func IsExistUser(username string) (bool, *model.User) {
    user, err := mysql.GetUserByUsername(username)
    if err == gorm.ErrRecordNotFound || user == nil {
        return false, nil
    }
    return true, user
}

// 注册：插入用户到数据库
func Register(username, email, password string) (*model.User, bool) {
    if user, err := mysql.InsertUser(&model.User{
        Email:    email,
        Name:     username,
        Username: username,
        Password: utils.MD5(password), // 密码 MD5 加密后存储
    }); err != nil {
        return nil, false
    } else {
        return user, true
    }
}
```

**关键点解释：**

- `gorm.ErrRecordNotFound` — GORM 查不到记录时返回的特定错误，而不是返回 nil。需要显式判断。
- 密码用 MD5 存储。**注意**：生产环境应该用 bcrypt，MD5 不够安全，这里是简化处理。

---

## 步骤 3：Redis 验证码存取

### 3.1 Redis 初始化 + 验证码操作 `common/redis/redis.go`

```go
package redis

import (
    "GopherAI/config"
    "context"
    "strconv"
    "strings"
    "time"
    "github.com/go-redis/redis/v8"
)

var Rdb *redis.Client
var ctx = context.Background()

func Init() {
    conf := config.GetConfig()
    addr := conf.RedisHost + ":" + strconv.Itoa(conf.RedisPort)
    Rdb = redis.NewClient(&redis.Options{
        Addr:     addr,
        Password: conf.RedisPassword,
        DB:       conf.RedisDb,
    })
}

// 存验证码，2分钟过期
func SetCaptchaForEmail(email, captcha string) error {
    key := GenerateCaptcha(email)
    expire := 2 * time.Minute
    return Rdb.Set(ctx, key, captcha, expire).Err()
}

// 校验验证码
func CheckCaptchaForEmail(email, userInput string) (bool, error) {
    key := GenerateCaptcha(email)
    storedCaptcha, err := Rdb.Get(ctx, key).Result()
    if err != nil {
        if err == redis.Nil {
            return false, nil // key 不存在 = 过期或没发过
        }
        return false, err
    }

    if strings.EqualFold(storedCaptcha, userInput) {
        // 验证成功后删除 key（一次性使用）
        Rdb.Del(ctx, key)
        return true, nil
    }
    return false, nil
}
```

### 3.2 Key 生成规则 `common/redis/key.go`

```go
package redis

import (
    "GopherAI/config"
    "fmt"
)

// key 格式：captcha:xxx@qq.com
func GenerateCaptcha(email string) string {
    return fmt.Sprintf(config.DefaultRedisKeyConfig.CaptchaPrefix, email)
}
```

`config.go` 中定义的前缀：

```go
type RedisKeyConfig struct {
    CaptchaPrefix string
}

var DefaultRedisKeyConfig = RedisKeyConfig{
    CaptchaPrefix: "captcha:%s",
}
```

**关键点解释：**

- Redis key 设计为 `captcha:邮箱`，简单直观。
- `2 * time.Minute` 设置过期时间，Redis 自动删除过期 key。
- `strings.EqualFold` 忽略大小写比较。
- 验证成功后立即 `Del` 删除 key，防止验证码被重复使用。

> **对比 Python**：`redis-py` 的 `r.setex(key, 120, captcha)` 做同样的事。Go 的 `time.Duration` 更类型安全。

---

## 步骤 4：邮件发送

### `common/email/email.go`

```go
package email

import (
    "GopherAI/config"
    "fmt"
    "gopkg.in/gomail.v2"
)

const (
    CodeMsg     = "GopherAI验证码如下(验证码仅限于2分钟有效): "
    UserNameMsg = "GopherAI的账号如下，请保留好，后续可以用账号/邮箱登录 "
)

func SendCaptcha(email, code, msg string) error {
    m := gomail.NewMessage()
    m.SetHeader("From", config.GetConfig().EmailConfig.Email)
    m.SetHeader("To", email)
    m.SetHeader("Subject", "来自GopherAI的信息")
    m.SetBody("text/plain", msg+" "+code)

    // QQ 邮箱 SMTP，587 端口用 STARTTLS
    d := gomail.NewDialer("smtp.qq.com", 587,
        config.GetConfig().EmailConfig.Email,
        config.GetConfig().EmailConfig.Authcode)

    if err := d.DialAndSend(m); err != nil {
        fmt.Printf("DialAndSend err %v:\n", err)
        return err
    }
    return nil
}
```

**关键点解释：**

- `gomail` 库封装了 SMTP 协议，`NewDialer` 创建发送器，`DialAndSend` 连接+发送一步完成。
- QQ 邮箱的 `authcode` 不是邮箱密码，是 QQ 邮箱设置里生成的**授权码**。
- 同一个函数通过 `msg` 参数复用：发验证码传 `CodeMsg`，发账号传 `UserNameMsg`。

---

## 步骤 5：工具函数

### `utils/utils.go`

```go
package utils

import (
    "crypto/md5"
    "encoding/hex"
    "math/rand"
    "strconv"
    "time"
)

// 生成 N 位随机数字字符串
func GetRandomNumbers(num int) string {
    r := rand.New(rand.NewSource(time.Now().UnixNano()))
    code := ""
    for i := 0; i < num; i++ {
        digit := r.Intn(10) // 0~9
        code += strconv.Itoa(digit)
    }
    return code
}

// MD5 哈希
func MD5(str string) string {
    m := md5.New()
    m.Write([]byte(str))
    return hex.EncodeToString(m.Sum(nil))
}
```

**关键点解释：**

- `rand.NewSource(time.Now().UnixNano())` — 用纳秒时间戳做随机种子。不设种子的话，每次运行生成的"随机数"是一样的。
- `strconv.Itoa` — int 转 string。Go 不能像 Python 一样 `str(digit)` 隐式转换。
- `GetRandomNumbers(11)` 用于生成 11 位数字账号，`GetRandomNumbers(6)` 用于生成验证码。

> **对比 Python**：`''.join(random.choices('0123456789', k=11))` 一行搞定。Go 的字符串拼接用 `+` 在循环里效率不高（每次创建新字符串），但对于 6-11 位长度来说无所谓。

---

## 步骤 6：JWT 生成与解析

### `utils/myjwt/jwt.go`

```go
package myjwt

import (
    "GopherAI/config"
    "time"
    "github.com/golang-jwt/jwt/v4"
)

// 自定义 Claims，嵌入标准 Claims
type Claims struct {
    ID       int64  `json:"id"`
    Username string `json:"username"`
    jwt.RegisteredClaims
}

func GenerateToken(id int64, username string) (string, error) {
    claims := Claims{
        ID:       id,
        Username: username,
        RegisteredClaims: jwt.RegisteredClaims{
            ExpiresAt: jwt.NewNumericDate(time.Now().Add(
                time.Duration(config.GetConfig().ExpireDuration) * time.Hour)),
            Issuer:   config.GetConfig().Issuer,
            Subject:  config.GetConfig().Subject,
            IssuedAt: jwt.NewNumericDate(time.Now()),
        },
    }
    token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
    return token.SignedString([]byte(config.GetConfig().Key))
}

func ParseToken(token string) (string, bool) {
    claims := new(Claims)
    t, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (interface{}, error) {
        return []byte(config.GetConfig().Key), nil
    })
    if !t.Valid || err != nil || claims == nil {
        return "", false
    }
    return claims.Username, true
}
```

**关键点解释：**

- **JWT 三段结构**：Header（算法）.Payload（数据）.Signature（签名）。
- `Claims` 嵌入 `jwt.RegisteredClaims`，自动获得 `exp`、`iss`、`sub` 等标准字段，再加上自定义的 `ID` 和 `Username`。
- `SigningMethodHS256` — 对称加密，服务端用同一个 `key` 签名和验证。
- `ExpireDuration = 8760 小时 = 365 天`，Token 一年有效。
- `ParseWithClaims` 的第三个参数是回调函数，返回验证用的密钥。这个设计允许根据不同 Token 使用不同密钥（本项目用的是固定密钥）。

> **对比 Python**：`python-jose` 的 `jwt.encode(payload, key, algorithm="HS256")` 和 `jwt.decode(token, key)`。Go 的 API 更啰嗦但更灵活。

---

## 步骤 7：JWT 中间件

### `middleware/jwt/jwt.go`

```go
package jwt

import (
    "GopherAI/common/code"
    "GopherAI/controller"
    "GopherAI/utils/myjwt"
    "net/http"
    "strings"
    "github.com/gin-gonic/gin"
)

func Auth() gin.HandlerFunc {
    return func(c *gin.Context) {
        res := new(controller.Response)

        // 优先从 Header 取 Token
        var token string
        authHeader := c.GetHeader("Authorization")
        if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
            token = strings.TrimPrefix(authHeader, "Bearer ")
        } else {
            // 兼容 URL 参数（用于 SSE 等无法设 Header 的场景）
            token = c.Query("token")
        }

        if token == "" {
            c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidToken))
            c.Abort() // 终止后续 handler
            return
        }

        userName, ok := myjwt.ParseToken(token)
        if !ok {
            c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidToken))
            c.Abort()
            return
        }

        // 把用户名存入 Context，后续 handler 通过 c.GetString("userName") 获取
        c.Set("userName", userName)
        c.Next() // 继续执行后续 handler
    }
}
```

**关键点解释：**

- `gin.HandlerFunc` 签名是 `func(*gin.Context)`。中间件本质就是一个 handler，在业务 handler 之前执行。
- `c.Abort()` — 终止请求链，后续的 handler 不会执行。不调用的话，即使返回了错误 JSON，后续 handler 仍会执行。
- `c.Set("userName", userName)` + `c.GetString("userName")` — Gin 的 Context 存取，相当于 FastAPI 的 `request.state.user`。
- `c.Next()` — 显式调用下一个 handler。Gin 的中间件是洋葱模型：请求进来先走中间件，`c.Next()` 之后的代码在响应返回时执行。

> **为什么支持 URL 参数传 Token？** SSE（Server-Sent Events）用的是 `EventSource` API，浏览器的 `EventSource` **不支持自定义 Header**，只能把 Token 放在 URL 里。这是流式聊天的需要。

---

## 步骤 8：注册 + 登录业务逻辑

### `service/user/user.go` — 注册流程

```go
func Register(email, password, captcha string) (string, code.Code) {
    // 1. 判断邮箱是否已注册
    if ok, _ := user.IsExistUser(email); ok {
        return "", code.CodeUserExist
    }

    // 2. 从 Redis 校验验证码
    if ok, _ := myredis.CheckCaptchaForEmail(email, captcha); !ok {
        return "", code.CodeInvalidCaptcha
    }

    // 3. 生成 11 位随机数字账号
    username := utils.GetRandomNumbers(11)

    // 4. 写入数据库
    userInfo, ok := user.Register(username, email, password)
    if !ok {
        return "", code.CodeServerBusy
    }

    // 5. 把账号发送到用户邮箱（用户需要用账号登录）
    myemail.SendCaptcha(email, username, user.UserNameMsg)

    // 6. 生成 JWT Token（注册完直接登录态）
    token, err := myjwt.GenerateToken(userInfo.ID, userInfo.Username)
    if err != nil {
        return "", code.CodeServerBusy
    }
    return token, code.CodeSuccess
}
```

**注册流程图：**

```
前端 POST /api/v1/user/captcha { email }
  → 后端生成6位验证码 → 存Redis(captcha:email, 2min) → 发邮件

前端 POST /api/v1/user/register { email, captcha, password }
  → 查Redis验证码 → 生成11位账号 → MD5密码 → 写MySQL → 邮件发账号 → 返回JWT
```

### `service/user/user.go` — 发送验证码

```go
func SendCaptcha(email_ string) code.Code {
    send_code := utils.GetRandomNumbers(6)
    // 先存 Redis
    if err := myredis.SetCaptchaForEmail(email_, send_code); err != nil {
        return code.CodeServerBusy
    }
    // 再发邮件
    if err := myemail.SendCaptcha(email_, send_code, myemail.CodeMsg); err != nil {
        return code.CodeServerBusy
    }
    return code.CodeSuccess
}
```

### `service/user/user.go` — 登录流程

```go
func Login(username, password string) (string, code.Code) {
    // 1. 查用户是否存在
    ok, userInfo := user.IsExistUser(username)
    if !ok {
        return "", code.CodeUserNotExist
    }
    // 2. 校验密码（MD5 比较）
    if userInfo.Password != utils.MD5(password) {
        return "", code.CodeInvalidPassword
    }
    // 3. 生成 Token
    token, err := myjwt.GenerateToken(userInfo.ID, userInfo.Username)
    if err != nil {
        return "", code.CodeServerBusy
    }
    return token, code.CodeSuccess
}
```

---

## 步骤 9：Controller 层 — 参数绑定

### `controller/user/user.go`

```go
type LoginRequest struct {
    Username string `json:"username"`
    Password string `json:"password"`
}

type LoginResponse struct {
    controller.Response
    Token string `json:"token,omitempty"`
}

func Login(c *gin.Context) {
    req := new(LoginRequest)
    res := new(LoginResponse)

    // ShouldBindJSON 自动解析 JSON body 到 struct
    if err := c.ShouldBindJSON(req); err != nil {
        c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
        return
    }

    token, code_ := user.Login(req.Username, req.Password)
    if code_ != code.CodeSuccess {
        c.JSON(http.StatusOK, res.CodeOf(code_))
        return
    }

    res.Success()
    res.Token = token
    c.JSON(http.StatusOK, res)
}
```

**关键点解释：**

- `c.ShouldBindJSON(req)` — 从请求 body 解析 JSON 并填充 struct。如果字段带 `binding:"required"` tag 但缺失，会返回错误。
- `LoginResponse` 嵌入了 `controller.Response`，所以 JSON 输出同时包含 `status_code`、`status_msg` 和 `token`。
- `new(LoginRequest)` 创建指针，等价于 `&LoginRequest{}`。

> **对比 FastAPI**：FastAPI 用 Pydantic model 做参数验证，`@app.post` 装饰器自动绑定。Gin 需要手动调用 `ShouldBindJSON`，但思路一样——声明式定义请求体结构。

---

## 步骤 10：注册路由

### `router/user.go`

```go
func RegisterUserRouter(r *gin.RouterGroup) {
    r.POST("/register", user.Register)
    r.POST("/login", user.Login)
    r.POST("/captcha", user.HandleCaptcha)
}
```

### `router/router.go` 中挂载（已在第一层完成）

```go
enterRouter := r.Group("/api/v1")
{
    RegisterUserRouter(enterRouter.Group("/user"))
}
```

最终路由：

| Method | Path | Handler | 是否需要 JWT |
|--------|------|---------|-------------|
| POST | `/api/v1/user/register` | `user.Register` | 否 |
| POST | `/api/v1/user/login` | `user.Login` | 否 |
| POST | `/api/v1/user/captcha` | `user.HandleCaptcha` | 否 |

---

## 步骤 11：更新 main.go 初始化顺序

```go
func main() {
    conf := config.GetConfig()

    // 初始化 MySQL（必须最先，后续 DAO 依赖它）
    if err := mysql.InitMysql(); err != nil {
        log.Println("InitMysql error, " + err.Error())
        return
    }

    // 初始化 Redis（注册流程依赖它）
    redis.Init()

    // 启动 HTTP 服务
    err := StartServer(conf.Host, conf.Port)
    if err != nil {
        panic(err)
    }
}
```

---

## 本层完成后可以测试的接口

```bash
# 1. 发送验证码
curl -X POST http://localhost:9090/api/v1/user/captcha \
  -H "Content-Type: application/json" \
  -d '{"email": "your@qq.com"}'

# 2. 注册（用收到的验证码）
curl -X POST http://localhost:9090/api/v1/user/register \
  -H "Content-Type: application/json" \
  -d '{"email": "your@qq.com", "captcha": "123456", "password": "mypass"}'

# 3. 登录（用返回的11位账号）
curl -X POST http://localhost:9090/api/v1/user/login \
  -H "Content-Type: application/json" \
  -d '{"username": "12345678901", "password": "mypass"}'
```

---

## 本层核心知识点回顾

| 知识点 | Go 写法 | Python 对比 |
|--------|---------|-------------|
| ORM | GORM struct tag + AutoMigrate | SQLAlchemy Column + create_all |
| 密码存储 | `md5.Sum` → hex 字符串 | `hashlib.md5()` |
| Redis 操作 | `go-redis` Set/Get/Del | `redis-py` setex/get/delete |
| JWT | `golang-jwt` Claims + HS256 | `python-jose` encode/decode |
| 中间件 | `func() gin.HandlerFunc` + `c.Abort/Next` | FastAPI `Depends()` 依赖注入 |
| 参数绑定 | `c.ShouldBindJSON` + struct tag | Pydantic BaseModel 自动校验 |
| 邮件发送 | `gomail` SMTP | `smtplib` 或 `fastapi-mail` |

---

## 思考题

1. 注册时先查 Redis 验证码再写数据库，如果验证码校验通过后、写数据库前服务崩了，用户需要重新获取验证码吗？为什么？
2. JWT 中间件里 `c.Abort()` 如果不调用会怎样？Token 无效时后续 handler 还会执行吗？
3. 为什么 URL 参数传 Token 是给 SSE 用的？普通 POST 请求为什么不需要？
