# AgentGo API 文档

本文档记录 AgentGo 已实现功能的接口说明与对应的开发记录。

---

## 一、通用约定

### BaseURL

```
http://{host}:{port}/api/v1
```

默认 `host=0.0.0.0`、`port=9090`，可在 `config/config.yaml` 的 `mainConfig` 修改。

### 响应结构

所有接口统一返回 JSON：

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "...业务字段"
}
```

- `status_code`：业务状态码（见下表）
- `status_msg`：状态码对应的提示文案
- HTTP 状态码恒为 200，业务是否成功看 `status_code`

### 业务码表

| Code | 含义 |
|------|------|
| 1000 | 成功 |
| 2001 | 请求参数错误 |
| 2002 | 邮箱格式错误 |
| 2003 | 验证码错误或已过期 |
| 2004 | 该邮箱已注册 |
| 2005 | 账号或密码错误 |
| 2006 | 未授权或 token 无效 |
| 2007 | 会话不存在 |
| 2008 | 无权访问该会话 |
| 4001 | 服务器繁忙 |
| 4002 | 验证码发送失败 |
| 4003 | 注册失败 |
| 4004 | 图片格式或大小不合法 |

---

## 二、已实现接口

### 1. 发送注册验证码

**`POST /api/v1/captcha/send`**

给指定邮箱发送 6 位数字验证码，2 分钟有效。

**请求体**

```json
{
  "email": "user@example.com"
}
```

**响应 · 成功**

```json
{ "status_code": 1000, "status_msg": "success" }
```

**可能的失败码**：`2002`（邮箱格式错误）、`4002`（发送失败）

---

### 2. 用户注册

**`POST /api/v1/user/register`**

用邮箱 + 密码 + 验证码注册，系统自动生成 11 位数字账号。

**请求体**

```json
{
  "email": "user@example.com",
  "password": "your-password",
  "captcha": "123456"
}
```

**字段约束**
- `email`：必填，合法邮箱
- `password`：必填，长度 6–72
- `captcha`：必填，6 位

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "username": "90193173119"
}
```

`username` 即后续登录用的账号。

**可能的失败码**：`2001`（参数错误）、`2003`（验证码错误或过期）、`2004`（邮箱已注册）、`4003`（注册失败）

---

### 3. 用户登录

**`POST /api/v1/user/login`**

用账号 + 密码登录，返回 JWT Token。

**请求体**

```json
{
  "username": "90193173119",
  "password": "your-password"
}
```

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "token": "eyJhbGciOiJIUzI1NiIs..."
}
```

Token 需在后续鉴权接口通过 `Authorization: Bearer {token}` 头传入。

**可能的失败码**：`2001`（参数错误）、`2005`（账号或密码错误，账号不存在与密码错返回相同码避免枚举）

---

### 4. 创建会话

**`POST /api/v1/chat/session`** · 需要 JWT

创建一个新的 AI 对话会话，标题在首条消息发送后自动更新。

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "session_id": 1,
  "title": "新会话",
  "created_at": "2026-04-12T15:24:21+08:00"
}
```

---

### 5. 发送消息（同步）

**`POST /api/v1/chat/message`** · 需要 JWT

向指定会话发送消息，等待 AI 回复后一次性返回。携带最近 20 条历史作为上下文。AI 回复通过 RabbitMQ 异步落库。

**请求体**

```json
{
  "session_id": 1,
  "content": "你好"
}
```

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "reply": "你好！有什么我可以帮你的吗？"
}
```

**可能的失败码**：`2007`（会话不存在）、`2008`（无权访问）、`4001`（服务器繁忙）

---

### 6. 换取 SSE Ticket

**`POST /api/v1/chat/ticket`** · 需要 JWT

换取一个 30 秒有效的一次性 ticket，用于建立 SSE 流式连接。ticket 使用后立即销毁，不可复用。

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "ticket": "9f46a9bb0e0aad094887502df8a21c8f"
}
```

---

### 7. 发送消息（流式 SSE）

**`GET /api/v1/chat/message/stream`** · 用 ticket 鉴权（不走 JWT 中间件）

建立 SSE 长连接，AI 回复逐 token 推送，结束后发送 `[DONE]` 信号。

**Query 参数**

| 参数 | 类型 | 说明 |
|------|------|------|
| `ticket` | string | 必填，通过接口 6 换取，30s 有效一次性 |
| `session_id` | int | 必填 |
| `content` | string | 必填，消息内容 |

**示例**

```
GET /api/v1/chat/message/stream?ticket=9f46a9bb...&session_id=1&content=你好
```

**响应格式**（`Content-Type: text/event-stream`）

```
data: 你

data: 好

data: ！

data: [DONE]
```

**前端对接流程**：先调接口 6 拿 ticket → 用 `EventSource` 或 `fetch` 建立 SSE 连接 → 按行解析 `data:` 字段拼接内容 → 收到 `[DONE]` 结束。

**可能的失败码**：`2006`（ticket 无效或过期）、`2007`（会话不存在）、`2008`（无权访问）、`4001`（服务器繁忙）

---

### 8. 获取会话列表

**`GET /api/v1/chat/sessions`** · 需要 JWT

返回当前用户的所有会话，按最后更新时间倒序排列。

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "sessions": [
    {
      "id": 1,
      "user_id": 1,
      "title": "你好，用一句话介绍",
      "created_at": "2026-04-12T15:24:21+08:00",
      "updated_at": "2026-04-12T15:24:25+08:00"
    }
  ]
}
```

---

### 9. 获取会话历史消息

**`GET /api/v1/chat/session/:id/messages`** · 需要 JWT

返回指定会话的全部消息（最多 100 条），按时间正序排列。仅可访问自己的会话。

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "messages": [
    {
      "id": 1,
      "session_id": 1,
      "role": "user",
      "content": "你好",
      "created_at": "2026-04-12T15:24:25+08:00"
    },
    {
      "id": 2,
      "session_id": 1,
      "role": "assistant",
      "content": "你好！有什么我可以帮你的吗？",
      "created_at": "2026-04-12T15:24:26+08:00"
    }
  ]
}
```

**可能的失败码**：`2007`（会话不存在）、`2008`（无权访问）

---

---

### 10. 图像识别

**`POST /api/v1/image/recognize`** · 需要 JWT

上传图片，调用 GLM 多模态接口（glm-4v-flash）返回图片内容的自然语言描述。

**请求格式**：`multipart/form-data`

| 字段 | 类型 | 说明 |
|------|------|------|
| `image` | file | 必填，支持 JPEG / PNG / GIF，不超过 10MB |

**响应 · 成功**

```json
{
  "status_code": 1000,
  "status_msg": "success",
  "description": "这张图片展示了一只橘色的猫趴在木质地板上，阳光从窗户斜射进来..."
}
```

**可能的失败码**：`2001`（未上传文件）、`4004`（格式或大小不合法）、`4001`（识别失败）

---

## 三、开发记录

### 修复的已知问题

| 文件 | 问题 | 修复方式 |
|------|------|----------|
| `handler/common.go` | json tag 写成 `statue_code` | 改为 `status_code` |
| `config/config.go` | `v.ReadInConfig()` 在 `once.Do` 外，重复调用会重读 | 全部逻辑移入 `once.Do` |
| `dao/user/user.go` | 缺少 `NewUserDAO` 构造函数 | 补上 |
| `main.go` | Redis 未初始化 | 加上 `redis.Init(ctx)` 调用 |
| `common/service/captcha.go` | 位置不合适 + 只存 Redis 未发邮件 | 挪到 `service/captcha.go`，补 `email.SendCaptcha` |
| `router/User.go` | handler 未注入，只有 ping 占位 | 串联依赖注入链 |

### 新增能力

- `DAO → Service → Handler → Router` 依赖注入链在 `main.go` 完整组装
- `service/captcha.go`：`SendCaptcha` 用 `crypto/rand` 生成 6 位数字验证码，先存 Redis 再发邮件（避免邮件成功但 Redis 失败导致验证码不可用）
- `service/user.go`：
  - `Register`：校验验证码 → 查邮箱是否已存在 → bcrypt 加密密码 → 生成唯一 11 位账号（首位非 0，最多重试 3 次）→ 落库
  - `Login`：查用户 → `CheckPassword` → `GenerateToken`
  - sentinel errors：`ErrCaptchaInvalid`、`ErrUserExist`、`ErrLoginFailed`、`ErrUsernameConflict`
- `handler/user.go` / `handler/captcha.go`：用 `errors.Is` 把 service 层 error 映射为业务码
- `model/user.go` email 字段 `index` → `uniqueIndex`，数据库层面兜底并发冲突

### 设计决定

- **登录接口统一返回 "账号或密码错误"**，账号不存在与密码错返回同一业务码（2005），避免接口被滥用枚举账号
- **注册请求不暴露 `Name` / `Username` 字段**：邮箱 + 密码 + 验证码即可，`Username` 由系统生成，`Name` 初始等于 `Username`，避免语义歧义
- **JWT 中间件保持 header-only**，不做 URL 参数传 token。SSE 接口采用 **ticket 交换方案**：SSE 连接前先用 JWT 换一个短期一次性 ticket（存 Redis，30s TTL，用后即删），用 ticket 建立 SSE。相比直接把 JWT 放 URL，泄漏半衰期短、一次性、作用域受限

---

### AI 聊天功能（本次新增）

#### 修复的已知问题

| 文件 | 问题 | 修复方式 |
|------|------|----------|
| `util/jwt.go` | 类型断言失败时返回 `nil, nil`，调用方无法感知错误 | 改为返回明确的 `fmt.Errorf("token无效")` |
| `middleware/jwt/jwt.go` | 鉴权失败响应格式用 `gin.H{"msg":...}`，与全局不统一 | 改为 `handler.Fail(code.CodeUnauthorized)` |
| `service/captcha.go` | 用 `strings.EqualFold` 比较纯数字验证码，语义误导 | 改为 `!=` 直接比较 |

#### 新增能力

**基础设施**
- `common/mq/mq.go`：RabbitMQ 连接封装，声明持久化队列 `chat.message`，暴露 `Publish` / `Consume` / `Close`
- `common/llm/llm.go`：基于 `go-openai` 的 AI 客户端，支持同步 `Chat()` 和流式 `ChatStream()`，通过配置切换 base URL 和 model，当前接入智谱 GLM（`glm-4-flash`）

**数据层**
- `model/chat.go`：`Session`（软删除）、`Message` 两张表，`AutoMigrate` 自动建表
- `dao/chat/chat.go`：`CreateSession`、`GetSessionsByUserID`、`GetSessionByID`、`UpdateSessionTitle`、`CreateMessage`、`GetMessagesBySessionID`（取最近 N 条，内存反转为正序）

**业务层 `service/chat.go`**
- `CreateSession`：创建会话，标题初始为"新会话"
- `SendMessage`（同步）：校验会话归属 → 保存用户消息 → 自动更新首条消息为标题 → 拼装最近 20 条上下文 → 调 LLM → AI 回复投 MQ（失败降级直接写库）
- `SendMessageStream`（流式）：同上流程，返回 stream 交由 handler 推送 SSE，handler 读完后调 `SaveAssistantMessage` 落库
- `IssueTicket` / `ValidateAndConsumeTicket`：ticket 存 Redis，30s TTL，验证后立即删除
- `StartMessageConsumer`：从 MQ 消费消息写 MySQL，手动 ack，写库失败重入队，解析失败丢弃

**接口层**
- `handler/chat.go`：6 个 handler，SSE handler 直接操作 `http.Flusher` 逐 chunk 推送，流结束写 `data: [DONE]`
- `router/chat.go`：JWT 鉴权接口挂 `jwt.Middleware()`，SSE 接口单独注册不挂中间件

#### 设计决定

- **MQ 降级策略**：`Publish` 失败时不让请求报错，打 `Warn` 日志后降级直接写库，保证消息不丢
- **会话标题自动生成**：首条用户消息入库后，取前 20 个字符更新会话标题，无需前端传标题
- **AI 对话上下文**：每次调 LLM 携带最近 20 条消息 + 固定系统提示词，超出截断最旧的，平衡效果与 token 消耗
- **SSE ticket 设计**：ticket = 16 字节随机 hex，key = `sseticket:{ticket}`，value = userID，TTL 30s，验证后立即 `DEL`，作用域仅限 SSE 建连，不可复用
