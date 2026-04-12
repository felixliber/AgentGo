# 第三层：AI 聊天（同步）

> 目标：用户登录后，能创建会话并与 AI 对话（同步等待完整回复），能查看聊天历史。

> 前置依赖：第二层（JWT 鉴权已就绪，MySQL 已连接）

---

## 步骤 1：定义 Session 和 Message 模型

### `model/session.go`

```go
type Session struct {
    ID        string         `gorm:"primaryKey;type:varchar(36)" json:"id"`
    UserName  string         `gorm:"index;not null" json:"username"`
    Title     string         `gorm:"type:varchar(100)" json:"title"`
    CreatedAt time.Time      `json:"created_at"`
    UpdatedAt time.Time      `json:"updated_at"`
    DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// 给前端用的轻量结构
type SessionInfo struct {
    SessionID string `json:"sessionId"`
    Title     string `json:"name"`
}
```

### `model/message.go`

```go
type Message struct {
    ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
    SessionID string    `gorm:"index;not null;type:varchar(36)" json:"session_id"`
    UserName  string    `gorm:"type:varchar(20)" json:"username"`
    Content   string    `gorm:"type:text" json:"content"`
    IsUser    bool      `gorm:"not null;" json:"is_user"`
    CreatedAt time.Time `json:"created_at"`
}

// 聊天历史的前端展示结构
type History struct {
    IsUser  bool   `json:"is_user"`
    Content string `json:"content"`
}
```

**关键点解释：**

- Session 的 ID 用 UUID 字符串（`varchar(36)`），不用自增数字。这样前端可以在创建会话时就拿到 ID，不用等数据库返回。
- `IsUser bool` 区分用户消息和 AI 回复。一个 Session 下交替存储用户和 AI 的消息。
- `SessionInfo` 和 `History` 是 **DTO（数据传输对象）**，不对应数据库表，只用于接口返回。

> **对比 Python**：FastAPI 通常定义 `schema.py`（Pydantic）和 `models.py`（SQLAlchemy）分开。Go 把 DTO 和 ORM 模型放在同一个 `model` 包里，结构更扁平。

别忘了更新 `mysql.go` 的 `migration()`：

```go
func migration() error {
    return DB.AutoMigrate(
        new(model.User),
        new(model.Session),  // 新增
        new(model.Message),  // 新增
    )
}
```

---

## 步骤 2：Session 和 Message 的 DAO

### `dao/session/session.go`

```go
package session

import (
    "GopherAI/common/mysql"
    "GopherAI/model"
)

func CreateSession(session *model.Session) (*model.Session, error) {
    err := mysql.DB.Create(session).Error
    return session, err
}

func GetSessionByID(sessionID string) (*model.Session, error) {
    var session model.Session
    err := mysql.DB.Where("id = ?", sessionID).First(&session).Error
    return &session, err
}
```

### `dao/message/message.go`

```go
package message

import (
    "GopherAI/common/mysql"
    "GopherAI/model"
)

func CreateMessage(message *model.Message) (*model.Message, error) {
    err := mysql.DB.Create(message).Error
    return message, err
}

func GetAllMessages() ([]model.Message, error) {
    var msgs []model.Message
    err := mysql.DB.Order("created_at asc").Find(&msgs).Error
    return msgs, err
}
```

**关键点解释：**

- `mysql.DB.Create(session).Error` — GORM 链式调用，`.Error` 取最终错误。如果没错就是 `nil`。
- `Order("created_at asc")` — 消息按创建时间升序，保证对话顺序正确。
- `Find(&msgs)` 查多条，`First(&session)` 查一条。`Find` 查不到返回空切片，`First` 查不到返回 `gorm.ErrRecordNotFound`。

---

## 步骤 3：AI 模型接口 + 实现

这是本层最核心的部分——如何抽象 AI 模型。

### 3.1 接口定义 `common/aihelper/model.go`

```go
// 流式回调函数类型
type StreamCallback func(msg string)

// AIModel 定义所有 AI 模型必须实现的接口
type AIModel interface {
    GenerateResponse(ctx context.Context, messages []*schema.Message) (*schema.Message, error)
    StreamResponse(ctx context.Context, messages []*schema.Message, cb StreamCallback) (string, error)
    GetModelType() string
}
```

**关键点解释：**

- `interface` 是 Go 最核心的抽象机制。**不需要显式声明"我实现了这个接口"**，只要结构体的方法签名匹配，就自动实现了接口。这叫**鸭子类型**。
- `[]*schema.Message` — 来自 `github.com/cloudwego/eino/schema`，是 AI SDK 定义的消息格式（包含 Role 和 Content）。

> **对比 Python**：Python 用 `ABC` 或 `Protocol` 定义接口。Go 的 interface 更像 Python 的 `Protocol`——结构化子类型，不需要显式继承。

### 3.2 OpenAI 实现

```go
type OpenAIModel struct {
    llm model.ToolCallingChatModel // eino SDK 的模型接口
}

func NewOpenAIModel(ctx context.Context) (*OpenAIModel, error) {
    key := os.Getenv("OPENAI_API_KEY")
    modelName := os.Getenv("OPENAI_MODEL_NAME")
    baseURL := os.Getenv("OPENAI_BASE_URL")

    llm, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
        BaseURL: baseURL,
        Model:   modelName,
        APIKey:  key,
    })
    if err != nil {
        return nil, fmt.Errorf("create openai model failed: %v", err)
    }
    return &OpenAIModel{llm: llm}, nil
}

// 同步生成：发送所有消息，等待完整回复
func (o *OpenAIModel) GenerateResponse(ctx context.Context, messages []*schema.Message) (*schema.Message, error) {
    resp, err := o.llm.Generate(ctx, messages)
    if err != nil {
        return nil, fmt.Errorf("openai generate failed: %v", err)
    }
    return resp, nil
}

func (o *OpenAIModel) GetModelType() string { return "openai" }
```

**关键点解释：**

- 项目用的是字节跳动的 `eino` SDK（不是 OpenAI 官方 Go SDK），它提供了统一的 `ChatModel` 接口，同时支持 OpenAI 和 Ollama。
- 配置从环境变量读取（`os.Getenv`），敏感信息不写进配置文件。
- `llm.Generate(ctx, messages)` — 发送完整对话历史，AI 根据上下文生成回复。这就是为什么需要把所有历史消息都传进去。

### 3.3 Ollama 实现

```go
type OllamaModel struct {
    llm model.ToolCallingChatModel
}

func NewOllamaModel(ctx context.Context, baseURL, modelName string) (*OllamaModel, error) {
    llm, err := ollama.NewChatModel(ctx, &ollama.ChatModelConfig{
        BaseURL: baseURL,
        Model:   modelName,
    })
    if err != nil {
        return nil, fmt.Errorf("create ollama model failed: %v", err)
    }
    return &OllamaModel{llm: llm}, nil
}
```

Ollama 是本地部署的 AI 推理服务，不需要 API Key，只需要 `baseURL`（如 `http://localhost:11434`）和模型名。

---

## 步骤 4：工厂模式创建 AI 模型

### `common/aihelper/factory.go`

```go
// 模型创建函数的类型定义
type ModelCreator func(ctx context.Context, config map[string]interface{}) (AIModel, error)

type AIModelFactory struct {
    creators map[string]ModelCreator // key: 模型类型编号
}

var (
    globalFactory *AIModelFactory
    factoryOnce   sync.Once
)

func GetGlobalFactory() *AIModelFactory {
    factoryOnce.Do(func() {
        globalFactory = &AIModelFactory{
            creators: make(map[string]ModelCreator),
        }
        globalFactory.registerCreators()
    })
    return globalFactory
}

// 注册已支持的模型
func (f *AIModelFactory) registerCreators() {
    // "1" = OpenAI
    f.creators["1"] = func(ctx context.Context, config map[string]interface{}) (AIModel, error) {
        return NewOpenAIModel(ctx)
    }
    // "2" = Ollama
    f.creators["2"] = func(ctx context.Context, config map[string]interface{}) (AIModel, error) {
        baseURL, _ := config["baseURL"].(string)
        modelName, ok := config["modelName"].(string)
        if !ok {
            return nil, fmt.Errorf("Ollama model requires modelName")
        }
        return NewOllamaModel(ctx, baseURL, modelName)
    }
}

// 根据类型创建模型
func (f *AIModelFactory) CreateAIModel(ctx context.Context, modelType string, config map[string]interface{}) (AIModel, error) {
    creator, ok := f.creators[modelType]
    if !ok {
        return nil, fmt.Errorf("unsupported model type: %s", modelType)
    }
    return creator(ctx, config)
}

// 一键创建 AIHelper（模型 + 会话封装）
func (f *AIModelFactory) CreateAIHelper(ctx context.Context, modelType string, SessionID string, config map[string]interface{}) (*AIHelper, error) {
    model, err := f.CreateAIModel(ctx, modelType, config)
    if err != nil {
        return nil, err
    }
    return NewAIHelper(model, SessionID), nil
}
```

**关键点解释：**

- **工厂模式**：前端传 `modelType: "1"` 或 `"2"`，工厂根据编号创建对应的模型实例。新增模型只需注册一个新的 creator。
- `sync.Once` — 保证 `registerCreators` 只执行一次，即使多个 goroutine 同时调用 `GetGlobalFactory()`。这是 Go 标准库提供的线程安全初始化工具。
- `map[string]interface{}` — Go 1.18 之前的"万能类型"（类似 Python 的 `dict[str, Any]`），用于传递不同模型的不同配置。
- `config["baseURL"].(string)` 是**类型断言**，把 `interface{}` 转换成具体类型。如果类型不匹配，ok 为 false。

> **对比 Python**：Python 的工厂通常用字典映射类名，或者用 `match/case`。Go 这里用"函数作为值"存进 map，本质是**策略模式 + 工厂模式的结合**。

---

## 步骤 5：AIHelper — 对话核心

### `common/aihelper/aihelper.go`

```go
type AIHelper struct {
    model    AIModel           // AI 模型实例
    messages []*model.Message  // 内存中的消息历史
    mu       sync.RWMutex      // 读写锁
    SessionID string           // 会话 ID
    saveFunc  func(*model.Message) (*model.Message, error) // 消息持久化回调
}

func NewAIHelper(model_ AIModel, SessionID string) *AIHelper {
    return &AIHelper{
        model:    model_,
        messages: make([]*model.Message, 0),
        saveFunc: func(msg *model.Message) (*model.Message, error) {
            // 默认：推送到 RabbitMQ（第五层再接入，这里先理解结构）
            return msg, nil
        },
        SessionID: SessionID,
    }
}
```

**这是整个 AI 聊天的核心结构体**，每个用户的每个会话对应一个 AIHelper 实例。

### 添加消息到内存

```go
func (a *AIHelper) AddMessage(Content string, UserName string, IsUser bool, Save bool) {
    userMsg := model.Message{
        SessionID: a.SessionID,
        Content:   Content,
        UserName:  UserName,
        IsUser:    IsUser,
    }
    a.messages = append(a.messages, &userMsg)
    if Save {
        a.saveFunc(&userMsg) // 调用持久化回调
    }
}
```

`Save` 参数控制是否持久化。启动时从数据库恢复消息传 `false`（已经在库里了），用户新发消息传 `true`。

### 同步生成回复

```go
func (a *AIHelper) GenerateResponse(userName string, ctx context.Context, userQuestion string) (*model.Message, error) {
    // 1. 把用户问题加入历史
    a.AddMessage(userQuestion, userName, true, true)

    // 2. 把内存中的 model.Message 转成 AI SDK 需要的 schema.Message
    a.mu.RLock()
    messages := utils.ConvertToSchemaMessages(a.messages)
    a.mu.RUnlock()

    // 3. 调用 AI 模型生成回复（传入完整对话历史）
    schemaMsg, err := a.model.GenerateResponse(ctx, messages)
    if err != nil {
        return nil, err
    }

    // 4. 转换回 model.Message 并加入历史
    modelMsg := utils.ConvertToModelMessage(a.SessionID, userName, schemaMsg)
    a.AddMessage(modelMsg.Content, userName, false, true)

    return modelMsg, nil
}
```

**关键流程：**

```
用户问题 → 加入内存历史 → 转成 AI 格式 → 调用模型 → AI 回复加入历史 → 返回
```

### 消息格式转换 `utils/utils.go`

```go
// model.Message → schema.Message（给 AI 用）
func ConvertToSchemaMessages(msgs []*model.Message) []*schema.Message {
    schemaMsgs := make([]*schema.Message, 0, len(msgs))
    for _, m := range msgs {
        role := schema.Assistant  // 默认是 AI 回复
        if m.IsUser {
            role = schema.User    // 用户消息
        }
        schemaMsgs = append(schemaMsgs, &schema.Message{
            Role:    role,
            Content: m.Content,
        })
    }
    return schemaMsgs
}

// schema.Message → model.Message（存数据库用）
func ConvertToModelMessage(sessionID string, userName string, msg *schema.Message) *model.Message {
    return &model.Message{
        SessionID: sessionID,
        UserName:  userName,
        Content:   msg.Content,
    }
}
```

**为什么需要两种消息格式？**

- `model.Message`：业务层的消息，包含 SessionID、UserName、IsUser 等业务字段，用于数据库存储。
- `schema.Message`：AI SDK 层的消息，只有 Role（user/assistant）和 Content，是 AI 模型的输入格式。

> **对比 Python**：OpenAI Python SDK 用 `{"role": "user", "content": "..."}` 字典，不需要额外的转换。Go 因为强类型，需要显式转换。

---

## 步骤 6：Service 层 — 编排业务

### `service/session/session.go`

#### 创建会话并发送消息

```go
func CreateSessionAndSendMessage(userName string, userQuestion string, modelType string) (string, string, code.Code) {
    // 1. 创建新会话（UUID 作为 ID）
    newSession := &model.Session{
        ID:       uuid.New().String(),
        UserName: userName,
        Title:    userQuestion, // 用第一个问题作为会话标题
    }
    createdSession, err := session.CreateSession(newSession)
    if err != nil {
        return "", "", code.CodeServerBusy
    }

    // 2. 获取或创建 AIHelper
    manager := aihelper.GetGlobalManager()
    config := map[string]interface{}{}
    helper, err := manager.GetOrCreateAIHelper(userName, createdSession.ID, modelType, config)
    if err != nil {
        return "", "", code.AIModelFail
    }

    // 3. 调用 AI 生成回复
    aiResponse, err := helper.GenerateResponse(userName, ctx, userQuestion)
    if err != nil {
        return "", "", code.AIModelFail
    }

    return createdSession.ID, aiResponse.Content, code.CodeSuccess
}
```

#### 在已有会话中发送消息

```go
func ChatSend(userName string, sessionID string, userQuestion string, modelType string) (string, code.Code) {
    manager := aihelper.GetGlobalManager()
    config := map[string]interface{}{}
    helper, err := manager.GetOrCreateAIHelper(userName, sessionID, modelType, config)
    if err != nil {
        return "", code.AIModelFail
    }

    aiResponse, err := helper.GenerateResponse(userName, ctx, userQuestion)
    if err != nil {
        return "", code.AIModelFail
    }
    return aiResponse.Content, code.CodeSuccess
}
```

#### 获取聊天历史

```go
func GetChatHistory(userName string, sessionID string) ([]model.History, code.Code) {
    manager := aihelper.GetGlobalManager()
    helper, exists := manager.GetAIHelper(userName, sessionID)
    if !exists {
        return nil, code.CodeServerBusy
    }

    messages := helper.GetMessages()
    history := make([]model.History, 0, len(messages))
    for i, msg := range messages {
        isUser := i%2 == 0 // 偶数索引是用户，奇数索引是 AI
        history = append(history, model.History{
            IsUser:  isUser,
            Content: msg.Content,
        })
    }
    return history, code.CodeSuccess
}
```

**注意**：历史记录是从**内存**中读取的（`helper.GetMessages()`），不是从数据库查。这样速度快，但消息只在内存中。

---

## 步骤 7：Controller 层

### `controller/session/session.go`（关键片段）

```go
type CreateSessionAndSendMessageRequest struct {
    UserQuestion string `json:"question" binding:"required"`
    ModelType    string `json:"modelType" binding:"required"`
}

type CreateSessionAndSendMessageResponse struct {
    AiInformation string `json:"Information,omitempty"`
    SessionID     string `json:"sessionId,omitempty"`
    controller.Response
}

func CreateSessionAndSendMessage(c *gin.Context) {
    req := new(CreateSessionAndSendMessageRequest)
    res := new(CreateSessionAndSendMessageResponse)
    userName := c.GetString("userName") // 从 JWT 中间件获取

    if err := c.ShouldBindJSON(req); err != nil {
        c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
        return
    }

    session_id, aiInfo, code_ := session.CreateSessionAndSendMessage(
        userName, req.UserQuestion, req.ModelType)
    if code_ != code.CodeSuccess {
        c.JSON(http.StatusOK, res.CodeOf(code_))
        return
    }

    res.Success()
    res.AiInformation = aiInfo
    res.SessionID = session_id
    c.JSON(http.StatusOK, res)
}
```

**关键点**：`c.GetString("userName")` 读取的是 JWT 中间件通过 `c.Set("userName", ...)` 存入的值。整个链路：Token → 中间件解析 → Context 存储 → Handler 读取。

---

## 步骤 8：注册路由

### `router/AI.go`

```go
func AIRouter(r *gin.RouterGroup) {
    r.GET("/chat/sessions", session.GetUserSessionsByUserName)
    r.POST("/chat/send-new-session", session.CreateSessionAndSendMessage)
    r.POST("/chat/send", session.ChatSend)
    r.POST("/chat/history", session.ChatHistory)
}
```

### `router/router.go` 中挂载（带 JWT 中间件）

```go
{
    AIGroup := enterRouter.Group("/AI")
    AIGroup.Use(jwt.Auth()) // 这个分组下的所有路由都需要 JWT
    AIRouter(AIGroup)
}
```

最终路由：

| Method | Path | Handler | 说明 |
|--------|------|---------|------|
| GET | `/api/v1/AI/chat/sessions` | 获取用户所有会话 | 需要 JWT |
| POST | `/api/v1/AI/chat/send-new-session` | 创建新会话并发消息 | 需要 JWT |
| POST | `/api/v1/AI/chat/send` | 在已有会话中发消息 | 需要 JWT |
| POST | `/api/v1/AI/chat/history` | 获取某会话的聊天历史 | 需要 JWT |

---

## 本层完整数据流

```
用户发消息（首次）
  → POST /chat/send-new-session { question, modelType }
  → JWT 中间件验证 → 提取 userName
  → Controller 解析参数
  → Service: 创建 Session(UUID) → 写 MySQL
  → Service: GetOrCreateAIHelper → 工厂创建 OpenAI/Ollama 模型
  → AIHelper.GenerateResponse:
      → 用户消息加入内存历史
      → 转换格式 → 调用 AI API
      → AI 回复加入内存历史
  → 返回 { sessionId, Information }

用户继续对话
  → POST /chat/send { question, modelType, sessionId }
  → 同上，但复用已有的 AIHelper（内存中已有历史上下文）
```

---

## 本层核心知识点回顾

| 知识点 | Go 写法 | Python 对比 |
|--------|---------|-------------|
| 接口定义 | `type AIModel interface { ... }` | `class AIModel(Protocol)` 或 `ABC` |
| 鸭子类型 | 方法匹配即实现，无需声明 | Protocol 的 structural subtyping |
| 工厂模式 | `map[string]func() → interface` | `dict[str, Callable]` |
| sync.Once | 并发安全的一次性初始化 | `threading.Lock` + flag |
| 类型断言 | `config["key"].(string)` | `isinstance(config["key"], str)` |
| 读写锁 | `sync.RWMutex` RLock/Lock | `threading.RWLock`（需第三方库） |
| UUID | `uuid.New().String()` | `uuid.uuid4()` |

---

## 思考题

1. `AIHelper.GenerateResponse` 里为什么要用 `RLock`（读锁）而不是 `Lock`（写锁）来读取 messages？如果用写锁会怎样？
2. 如果两个用户同时创建会话，`GetOrCreateAIHelper` 会不会出现并发问题？看看 Manager 的锁是怎么保护的。
3. 历史消息从内存读取而不是数据库，这有什么优缺点？
