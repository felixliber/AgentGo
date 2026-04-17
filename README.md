# AgentGo

基于 Go + Gin 开发的 AI 后端服务，提供用户认证、AI 多轮对话（同步 & 流式 SSE）、图像识别等功能。

---

## 功能

- **用户认证**：邮箱验证码注册 + 账号密码登录，JWT 鉴权
- **AI 聊天**：多会话管理，支持同步回复与流式 SSE 推送，携带最近 20 条上下文，RabbitMQ 异步落库
- **图像识别**：上传图片（JPEG / PNG / GIF，≤10MB），调用 GLM 多模态接口返回自然语言描述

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
| AI 接入 | 智谱 GLM（go-openai 兼容） |
| 配置 | YAML（viper） |
| 日志 | zap |

---

## 项目结构

```
AgentGo/
├── main.go                    # 依赖注入组装 & 服务启动
├── config/                    # 配置加载（viper + sync.Once）
├── common/
│   ├── code/                  # 业务状态码
│   ├── email/                 # 邮件发送（gomail）
│   ├── llm/                   # AI 客户端（同步 & 流式）
│   ├── logger/                # zap 日志初始化
│   ├── mq/                    # RabbitMQ 封装
│   ├── mysql/                 # MySQL 连接
│   └── redis/                 # Redis 操作封装
├── dao/                       # 数据库操作层
│   ├── user/
│   └── chat/
├── service/                   # 业务逻辑层
├── handler/                   # HTTP 请求处理层
├── router/                    # 路由注册
├── middleware/jwt/            # JWT 验证中间件
├── model/                     # GORM 数据模型
├── util/                      # 工具函数（bcrypt、JWT 生成解析）
└── docs/api.md                # 完整接口文档
```

---

## 快速启动

### 前置依赖

- Go 1.21+
- MySQL 8.0+
- Redis 6+
- RabbitMQ 3.x

### 1. 克隆项目

```bash
git clone https://github.com/your-username/AgentGo.git
cd AgentGo
```

### 2. 配置文件

在 `config/` 目录下创建 `config.yaml`，参考以下模板：

```yaml
mainConfig:
  host: "0.0.0.0"
  port: 9090
  appName: "AgentGo"

email:
  email: "your-email@example.com"
  authcode: "your-smtp-authcode"

redis:
  host: "127.0.0.1"
  port: 6379
  db: 0
  password: ""

mysql:
  host: "127.0.0.1"
  port: 3306
  user: "root"
  password: "your-password"
  databaseName: "agentgo"
  charset: "utf8mb4"

jwt:
  secret: "your-jwt-secret"
  expire_hours: 72

glm:
  base_url: "https://open.bigmodel.cn/api/paas/v4/"
  api_key: "your-glm-api-key"
  model: "glm-4-flash"
  vision_model: "glm-4v-flash"

rabbitmq:
  host: "127.0.0.1"
  port: 5672
  user: "guest"
  password: "guest"
  vhost: "/"
```

### 3. 安装依赖 & 启动

```bash
go mod tidy
go run main.go
```

服务默认监听 `0.0.0.0:9090`，启动时自动执行 MySQL 建表迁移。

---

## API 概览

所有接口 BaseURL：`http://{host}:{port}/api/v1`

响应结构统一为：

```json
{
  "status_code": 1000,
  "status_msg": "success"
}
```

HTTP 状态码恒为 200，业务成功与否以 `status_code` 为准（1000 = 成功）。

### 用户认证

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/captcha/send` | 发送邮箱验证码（2 分钟有效） |
| POST | `/user/register` | 注册（邮箱 + 密码 + 验证码） |
| POST | `/user/login` | 登录，返回 JWT Token |

### AI 聊天（需要 JWT）

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/chat/session` | 创建会话 |
| GET  | `/chat/sessions` | 获取会话列表 |
| GET  | `/chat/session/:id/messages` | 获取会话历史消息 |
| POST | `/chat/message` | 发送消息（同步） |
| POST | `/chat/ticket` | 换取 SSE ticket（30s 有效，一次性） |
| GET  | `/chat/message/stream` | 发送消息（流式 SSE，用 ticket 鉴权） |

### 图像识别（需要 JWT）

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/image/recognize` | 上传图片，返回内容描述 |

完整接口说明（请求/响应示例、业务码表）见 [docs/api.md](docs/api.md)。

---

## 架构说明

```
请求 → Router → Handler → Service → DAO → MySQL
                              ↓
                    Redis / RabbitMQ / LLM
```

依赖注入在 `main.go` 完成组装，各层通过构造函数接收依赖，不使用全局变量传递业务对象。

SSE 流式接口采用 **ticket 交换方案**：客户端先用 JWT 换取短期一次性 ticket，再通过 `EventSource` 建立 SSE 连接，避免将 JWT 暴露在 URL 中。
