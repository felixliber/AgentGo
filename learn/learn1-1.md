# [1-1] 项目总览

## 完整目录结构与职责

```
GopherAI-v1/
├── main.go                          # 入口文件：初始化 MySQL/Redis/RabbitMQ，加载历史消息，启动 HTTP 服务
├── config/
│   ├── config.go                    # 配置加载：用 TOML 解析 config.toml，全局单例
│   └── config.toml                  # 配置文件：端口、MySQL、Redis、RabbitMQ、JWT、邮箱
├── router/
│   ├── router.go                    # 路由总入口：注册路由分组，挂载 JWT 中间件
│   ├── user.go                      # 用户路由：注册/登录/验证码
│   ├── AI.go                        # AI 聊天路由：会话管理、同步/流式聊天、历史记录
│   └── Image.go                     # 图像识别路由
├── middleware/
│   └── jwt/jwt.go                   # JWT 鉴权中间件：从 Header 或 URL 参数提取 Token
├── controller/
│   ├── common.go                    # 统一响应结构体 Response
│   ├── user/user.go                 # 用户 Controller：参数解析，调用 service
│   ├── session/session.go           # 会话 Controller：同步/流式聊天，SSE 头设置
│   └── image/image.go               # 图像 Controller：接收上传文件
├── service/
│   ├── user/user.go                 # 用户业务逻辑：登录校验、注册流程、发送验证码
│   ├── session/session.go           # 会话业务逻辑：创建会话、调用 AI、流式输出
│   └── image/image.go               # 图像业务逻辑：调用 ONNX 推理
├── dao/
│   ├── user/user.go                 # 用户 DAO：查询/插入用户
│   ├── session/session.go           # 会话 DAO：创建/查询会话
│   └── message/message.go           # 消息 DAO：创建/查询消息
├── model/
│   ├── user.go                      # User 模型（GORM 自动建表）
│   ├── session.go                   # Session 模型 + SessionInfo DTO
│   └── message.go                   # Message 模型 + History DTO
├── common/
│   ├── aihelper/
│   │   ├── model.go                 # AI 模型接口 AIModel + OpenAI/Ollama 两种实现
│   │   ├── factory.go               # 工厂模式：根据 modelType 创建不同 AI 模型
│   │   ├── manager.go               # AIHelperManager：二级 map 管理 用户→会话→AIHelper
│   │   └── aihelper.go              # AIHelper：封装消息历史 + 同步/流式生成 + RabbitMQ 异步存储
│   ├── code/code.go                 # 业务状态码定义（类似 HTTP 状态码的业务版）
│   ├── email/email.go               # QQ 邮箱发送（验证码/账号通知）
│   ├── image/image_recognizer.go    # ONNX 图像识别：MobileNetV2 推理
│   ├── mysql/mysql.go               # MySQL/GORM 初始化 + 自动迁移
│   ├── rabbitmq/
│   │   ├── rabbitmq.go              # RabbitMQ 连接/发布/消费的通用封装
│   │   ├── init.go                  # 初始化 Message 队列，启动消费者 goroutine
│   │   └── meesage.go               # 消息队列消费逻辑：反序列化 → 写入数据库
│   └── redis/
│       ├── redis.go                 # Redis 初始化 + 验证码存取（2分钟过期）
│       └── key.go                   # Redis key 生成规则：captcha:{email}
├── utils/
│   ├── utils.go                     # 工具函数：随机数生成、MD5、UUID、消息格式转换
│   └── myjwt/jwt.go                 # JWT 生成与解析（HS256，有效期 8760 小时）
└── vue-frontend/                    # Vue 前端（登录/注册/聊天/图像识别页面）
```

---

## 启动流程（main.go）

`main()` 按严格顺序初始化：

1. **加载配置** — `config.GetConfig()` 懒加载解析 `config.toml`
2. **初始化 MySQL** — GORM 连接数据库，自动迁移 User/Session/Message 三张表
3. **加载历史消息** — `readDataFromDB()` 从数据库读取所有 Message，按 userName+sessionID 恢复内存中的 AIHelper 实例（服务重启后 AI 对话上下文不丢失）
4. **初始化 Redis** — 用于验证码存取
5. **初始化 RabbitMQ** — 创建 "Message" 队列，用 `go RMQMessage.Consume(MQMessage)` 启动后台消费者 goroutine
6. **启动 HTTP 服务** — Gin 监听 `0.0.0.0:9090`

---

## 模块依赖关系

```
main.go
  ├── config          ← 所有模块都依赖它读配置
  ├── mysql           ← dao 层通过 mysql.DB 操作数据库
  ├── redis           ← service/user 用它存取验证码
  ├── rabbitmq        ← aihelper 通过它异步持久化消息
  └── router
       └── controller → service → dao → mysql
                              ↘ aihelper → AI API (OpenAI/Ollama)
                              ↘ rabbitmq → 消费者 → dao/message
```

核心数据流：**请求 → Controller（参数校验）→ Service（业务编排）→ DAO（数据库操作）**，经典三层架构。AI 聊天额外引入 `aihelper` 管理内存中的对话上下文，消息通过 RabbitMQ 异步落库。

---

## 模块地图

| 模块 | 关键技术 | 重点文件 |
|------|----------|----------|
| 用户注册/登录 | JWT、Redis、邮件验证码、MD5 | `service/user/user.go`, `dao/user/user.go`, `common/redis/redis.go`, `common/email/email.go` |
| JWT 中间件 | Gin middleware, HS256 | `middleware/jwt/jwt.go`, `utils/myjwt/jwt.go` |
| AI 聊天（同步） | eino SDK (OpenAI/Ollama) | `common/aihelper/aihelper.go:66` GenerateResponse, `service/session/session.go:35` |
| AI 聊天（流式） | SSE, StreamCallback | `common/aihelper/aihelper.go:92` StreamResponse, `common/aihelper/model.go:54`, `controller/session/session.go:87` |
| 多会话管理 | sync.RWMutex, 二级 map | `common/aihelper/manager.go` |
| 消息异步存储 | RabbitMQ Work 模式 | `common/rabbitmq/rabbitmq.go`, `common/rabbitmq/meesage.go`, `common/rabbitmq/init.go` |
| 图像识别 | ONNX Runtime, MobileNetV2 | `common/image/image_recognizer.go`, `service/image/image.go` |

---

## 设计亮点 & Python/FastAPI 对比

- **三层分层** — Go 用 `controller → service → dao` 手动分层；FastAPI 通常用依赖注入 + Pydantic 做参数校验。Go 没有装饰器，路由注册是显式的函数调用。
- **AIHelperManager 的二级 map** — `map[用户]map[会话]*AIHelper` 配合 `sync.RWMutex`，相当于 Python 里用 `defaultdict(dict)` + `threading.Lock`，但 Go 的 map 本身不是并发安全的，所以必须加锁。
- **RabbitMQ 异步存储** — 消息先推到队列再落库，不阻塞 AI 回复的返回。FastAPI 中类似做法是用 Celery + Redis 做异步任务。
- **启动时恢复上下文** — `readDataFromDB()` 把数据库消息重放到内存，保证重启后 AI 仍然"记得"之前的对话。

---

## 思考题

1. 如果服务运行期间 RabbitMQ 挂了，用户发消息会怎样？AI 还能回复吗？消息会丢失吗？
2. `AIHelperManager` 的数据全部存在内存中，如果用户量很大（比如 10 万用户各有 10 个会话），会出现什么问题？FastAPI 项目中你会怎么解决？
