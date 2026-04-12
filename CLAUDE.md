# CLAUDE.md

## 工作方式

**严格按步骤推进，每次只做一件事：**

1. 先说明你打算做什么、涉及哪些文件、有什么注意点
2. 等我确认后，再动手
3. 做完一步，停下来，说明下一步是什么，等我确认再继续
4. 不要一口气把所有相关代码全写完

如果我的需求不清楚，直接问，不要猜着写。

发现不符合规范的现有代码，指出来并告诉我，经我确认后再重构。

---

## 项目简介

AgentGo 是一个用 Go + Gin 开发的 AI 后端服务，功能包括：
- 用户登录注册（邮箱验证码 + JWT）
- AI 聊天对话（流式/同步输出，多会话管理，RabbitMQ 异步存储）
- 图像识别（MobileNetV2 ONNX 模型，ImageNet 1000 类）

---

## 技术栈

| 层级 | 技术 |
|------|------|
| 语言 | Go |
| HTTP 框架 | Gin |
| 数据库 | MySQL（GORM） |
| 缓存 | Redis |
| 消息队列 | RabbitMQ |
| 认证 | JWT |
| AI 推理 | ONNX Runtime（MobileNetV2） |
| 配置 | YAML（viper） |
| 日志 | zap |

---

## 项目结构

```
AgentGo/
├── main.go
├── config/
│   ├── config.go          # 配置加载（viper + sync.Once）
│   └── cfgtype/
│       └── cfgtype.go     # 配置结构体定义
├── common/
│   ├── code/
│   │   └── code.go        # 业务状态码定义
│   ├── email/
│   │   └── email.go       # 邮件发送（gomail）
│   ├── logger/
│   │   └── logger.go      # zap 日志初始化
│   ├── mysql/
│   │   └── mysql.go       # MySQL 连接，暴露 DB *gorm.DB
│   └── redis/
│       └── redis.go       # Redis 操作封装（Set/Get/Del/Exists）
├── dao/
│   └── user/
│       └── user.go        # 用户数据库操作（UserDAO struct）
├── handler/
│   └── common.go          # 公共响应结构（Success/Fail）
├── middleware/
│   └── jwt/
│       └── jwt.go         # JWT 验证中间件
├── model/
│   └── user.go            # User GORM 数据模型
├── router/
│   ├── router.go          # 路由初始化入口
│   └── User.go            # 用户相关路由注册
├── service/               # 业务逻辑层（待补充）
└── util/
    ├── crypto.go          # 密码加密（bcrypt）
    └── jwt.go             # JWT 生成/解析
```

---

## 分层职责与依赖方向

```
请求 → router → handler → service → dao → model
                                 ↘
                             common/（redis、email 等基础设施）
```

依赖注入链：`mysql.DB` → `DAO` → `Service` → `Handler`，在 `main.go` 完成组装。

### 各层职责

- **router**：注册路由，挂载中间件，接收注入好的 handler，不写业务逻辑
- **handler**：解析请求参数，调用 service，返回响应；不直接操作数据库
- **service**：业务逻辑层，依赖 dao 和 common 下的基础设施
- **dao**：数据库操作，只做 CRUD，不含业务判断
- **model**：GORM 数据模型，只定义结构体和 tag
- **common**：基础设施封装（redis、email、mysql 等），全局共享，不含业务逻辑
- **middleware**：横切关注点（JWT 验证等）
- **util**：纯函数工具（加密、JWT 生成解析），无副作用，无外部依赖

---

## 依赖注入规范

### 标准模式

**DAO 层**（依赖 DB）：
```go
type UserDAO struct {
    db *gorm.DB
}

func NewUserDAO(db *gorm.DB) *UserDAO {
    return &UserDAO{db: db}
}
```

**Service 层**（依赖 DAO + common 基础设施）：
```go
type UserService struct {
    dao *dao.UserDAO
}

func NewUserService(dao *dao.UserDAO) *UserService {
    return &UserService{dao: dao}
}
```

**Handler 层**（依赖 Service）：
```go
type UserHandler struct {
    userService *service.UserService
}

func NewUserHandler(s *service.UserService) *UserHandler {
    return &UserHandler{userService: s}
}
```

### main.go 组装顺序

```go
// 1. 基础设施初始化
logger.Init()
config.Init()
mysql.Init()
redis.Init(ctx)

// 2. 依赖注入组装
userDAO     := userDao.NewUserDAO(mysql.DB)
userService := service.NewUserService(userDAO)
userHandler := handler.NewUserHandler(userService)

// 3. 启动路由
r := router.InitRouter(userHandler)
```

### 禁止的模式（发现即指出，确认后重构）

- handler/service 直接使用 `mysql.DB` 操作数据库
- 用包级全局变量传递 service/dao 实例
- service 返回业务码（`code.Code`）而非 `error`

---

## 代码规范

### 错误处理
- 返回 `(value, error)`，**禁止用 `bool` 或业务码代替 `error`**
- 不吞掉错误，向上透传或用 `fmt.Errorf("context: %w", err)` 包装
- 找不到记录返回 `nil, nil`，调用方判断指针是否为 nil
- 其他数据库错误直接透传

### 代码风格
- Early return，减少嵌套
- 禁止 `if err != nil { ... } else { ... }` 写法

### 安全
- 密码使用 `bcrypt`（`util.HashPassword` / `util.CheckPassword`），**禁止 MD5**

### 命名
- handler 函数：动词开头，如 `SendCaptcha`、`Register`、`Login`
- 各层文件按模块命名，如 `user.go`、`chat.go`、`image.go`

### 响应格式
- 统一通过 `handler.Success()` / `handler.Fail(code)` 返回
- json tag 使用 `status_code`（不是 `statue_code`）

---

## 待实现功能

> 已完成功能及接口说明见 [`docs/api.md`](docs/api.md)

### 用户认证
- [x] 发送注册验证码 `POST /api/v1/captcha/send`
- [x] 用户注册 `POST /api/v1/user/register`
- [x] 用户登录 `POST /api/v1/user/login`
- [ ] ~~JWT 中间件补充 URL 参数方式传 Token~~ → 改用 SSE ticket 交换方案，随 SSE 聊天接口一并实现

### AI 聊天
- [ ] 创建会话 `POST /api/v1/chat/session`
- [ ] 发送消息（同步）`POST /api/v1/chat/message`
- [ ] 发送消息（流式 SSE）`GET /api/v1/chat/message/stream`
- [ ] 获取会话列表 `GET /api/v1/chat/sessions`
- [ ] 获取会话历史 `GET /api/v1/chat/session/:id/messages`
- [ ] RabbitMQ 异步存储消息

### 图像识别
- [ ] 上传图片识别 `POST /api/v1/image/recognize`（支持 JPEG/PNG/GIF）
- [ ] ONNX 推理（MobileNetV2，224x224 输入，ImageNet 1000 类输出）
