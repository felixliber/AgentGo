# 第四层：AI 聊天（流式 SSE）

> 目标：AI 回复不再等全部生成完才返回，而是像 ChatGPT 一样"逐字蹦出来"——用 SSE 实现流式输出。

> 前置依赖：第三层（同步聊天已跑通）

---

## 为什么需要流式输出？

同步接口的问题：AI 生成一段长回复可能需要 5-10 秒，用户全程看着加载动画，体验很差。

流式输出：AI 每生成几个 token（字/词）就立刻推送给前端，用户能看到文字逐渐出现。

> **对比 Python**：FastAPI 用 `StreamingResponse` + `async generator`。Go 这边用 SSE（Server-Sent Events）+ `http.Flusher`。

---

## SSE 协议速览

SSE 是 HTTP 的单向推送协议，服务端向客户端持续发送数据：

```
HTTP/1.1 200 OK
Content-Type: text/event-stream
Cache-Control: no-cache
Connection: keep-alive

data: 你好
\n
data: ，我是
\n
data: AI助手
\n
data: [DONE]
\n
```

每条消息格式：`data: 内容\n\n`（两个换行符结尾）。浏览器的 `EventSource` API 自动解析。

---

## 步骤 1：AI 模型层 — 流式生成

### `common/aihelper/model.go` — OpenAI 流式实现

```go
func (o *OpenAIModel) StreamResponse(ctx context.Context, messages []*schema.Message, cb StreamCallback) (string, error) {
    // 1. 调用 AI SDK 的 Stream 方法，返回一个流对象
    stream, err := o.llm.Stream(ctx, messages)
    if err != nil {
        return "", fmt.Errorf("openai stream failed: %v", err)
    }
    defer stream.Close() // 确保流关闭

    var fullResp strings.Builder // 高效字符串拼接

    for {
        // 2. 循环接收流中的每个 chunk
        msg, err := stream.Recv()
        if err == io.EOF {
            break // 流结束
        }
        if err != nil {
            return "", fmt.Errorf("openai stream recv failed: %v", err)
        }
        if len(msg.Content) > 0 {
            fullResp.WriteString(msg.Content) // 聚合完整内容
            cb(msg.Content)                   // 实时回调，推送给前端
        }
    }

    return fullResp.String(), nil // 返回完整内容用于后续存储
}
```

**关键点解释：**

- `stream.Recv()` — 阻塞等待下一个 chunk。AI 每生成一小段文字，这里就收到一次。
- `io.EOF` — 流的结束标志。Go 标准库统一用这个常量表示"数据读完了"。
- `cb(msg.Content)` — 回调函数。模型层不关心数据怎么发给前端，只负责调用回调。**谁创建 cb，谁决定推送方式**。
- `strings.Builder` — 高效拼接字符串，比 `+` 操作符好得多。相当于 Python 的 `io.StringIO`。

> **设计亮点**：流式生成返回两样东西——实时 chunk 通过 `cb` 推送，完整内容通过 `return` 返回。这样调用方既能实时推送，又能拿到完整内容存数据库。

---

## 步骤 2：AIHelper 层 — 流式封装

### `common/aihelper/aihelper.go`

```go
func (a *AIHelper) StreamResponse(userName string, ctx context.Context, cb StreamCallback, userQuestion string) (*model.Message, error) {
    // 1. 用户问题加入历史
    a.AddMessage(userQuestion, userName, true, true)

    // 2. 转换消息格式
    a.mu.RLock()
    messages := utils.ConvertToSchemaMessages(a.messages)
    a.mu.RUnlock()

    // 3. 调用模型的流式生成（cb 会被多次调用）
    content, err := a.model.StreamResponse(ctx, messages, cb)
    if err != nil {
        return nil, err
    }

    // 4. AI 完整回复加入历史
    modelMsg := &model.Message{
        SessionID: a.SessionID,
        UserName:  userName,
        Content:   content, // 完整内容
        IsUser:    false,
    }
    a.AddMessage(modelMsg.Content, userName, false, true)

    return modelMsg, nil
}
```

对比 `GenerateResponse`（同步），流程几乎一样，区别在于：
- 同步调用 `a.model.GenerateResponse` → 返回完整消息
- 流式调用 `a.model.StreamResponse(ctx, messages, cb)` → cb 实时推送 + 返回完整内容

---

## 步骤 3：Service 层 — 流式业务编排

### `service/session/session.go`

#### 创建流式会话（分两步）

**第一步：只创建会话**

```go
func CreateStreamSessionOnly(userName string, userQuestion string) (string, code.Code) {
    newSession := &model.Session{
        ID:       uuid.New().String(),
        UserName: userName,
        Title:    userQuestion,
    }
    createdSession, err := session.CreateSession(newSession)
    if err != nil {
        return "", code.CodeServerBusy
    }
    return createdSession.ID, code.CodeSuccess
}
```

**第二步：在已有会话上流式发送**

```go
func StreamMessageToExistingSession(userName string, sessionID string, userQuestion string, modelType string, writer http.ResponseWriter) code.Code {
    // 确保 writer 支持 Flush
    flusher, ok := writer.(http.Flusher)
    if !ok {
        return code.CodeServerBusy
    }

    // 获取或创建 AIHelper
    manager := aihelper.GetGlobalManager()
    config := map[string]interface{}{}
    helper, err := manager.GetOrCreateAIHelper(userName, sessionID, modelType, config)
    if err != nil {
        return code.AIModelFail
    }

    // 定义回调：每收到一个 chunk，就通过 SSE 推送给前端
    cb := func(msg string) {
        _, err := writer.Write([]byte("data: " + msg + "\n\n"))
        if err != nil {
            return
        }
        flusher.Flush() // 每次必须 flush！否则数据会攒在缓冲区
    }

    // 调用流式生成
    _, err = helper.StreamResponse(userName, ctx, cb, userQuestion)
    if err != nil {
        return code.AIModelFail
    }

    // 发送结束标志
    writer.Write([]byte("data: [DONE]\n\n"))
    flusher.Flush()

    return code.CodeSuccess
}
```

**关键点解释：**

- `writer.(http.Flusher)` — **类型断言**。Go 的 `http.ResponseWriter` 接口默认不保证支持 `Flush()`。通过断言检查底层实现是否支持，不支持就直接返回错误。
- `flusher.Flush()` — **核心操作**。HTTP 响应默认有缓冲区，数据攒够一定量才发。`Flush()` 强制立即发送。不调用的话，前端什么都收不到，直到响应结束才一股脑全收到。
- `"data: " + msg + "\n\n"` — SSE 格式，每条消息以 `data: ` 开头，`\n\n` 结尾。
- `"data: [DONE]\n\n"` — 自定义的结束标志，告诉前端流式输出完成了。这不是 SSE 标准，是项目自定义的约定（OpenAI 的 API 也用 `[DONE]`）。

> **对比 FastAPI 的 StreamingResponse：**
>
> ```python
> async def generate():
>     async for chunk in ai_stream():
>         yield f"data: {chunk}\n\n"
>     yield "data: [DONE]\n\n"
>
> return StreamingResponse(generate(), media_type="text/event-stream")
> ```
>
> Python 用 `async generator` + `yield`，更优雅。Go 没有 yield，用回调函数 `cb` 实现同样效果。

**为什么分两步？**

分成 `CreateStreamSessionOnly` + `StreamMessageToExistingSession` 两步，是因为前端需要在流式输出开始**之前**就拿到 `sessionID`（用于在侧边栏显示新会话标签）。

---

## 步骤 4：Controller 层 — SSE 头设置

### `controller/session/session.go` — 新建流式会话

```go
func CreateStreamSessionAndSendMessage(c *gin.Context) {
    req := new(CreateSessionAndSendMessageRequest)
    userName := c.GetString("userName")
    if err := c.ShouldBindJSON(req); err != nil {
        c.JSON(http.StatusOK, gin.H{"error": "Invalid parameters"})
        return
    }

    // 设置 SSE 响应头
    c.Header("Content-Type", "text/event-stream")
    c.Header("Cache-Control", "no-cache")
    c.Header("Connection", "keep-alive")
    c.Header("Access-Control-Allow-Origin", "*")
    c.Header("X-Accel-Buffering", "no") // 禁止 Nginx 代理缓存

    // 先创建会话，把 sessionId 发给前端
    sessionID, code_ := session.CreateStreamSessionOnly(userName, req.UserQuestion)
    if code_ != code.CodeSuccess {
        c.SSEvent("error", gin.H{"message": "Failed to create session"})
        return
    }

    // 第一条 SSE 消息：sessionId
    c.Writer.WriteString(fmt.Sprintf("data: {\"sessionId\": \"%s\"}\n\n", sessionID))
    c.Writer.Flush()

    // 后续 SSE 消息：AI 回复的每个 chunk + [DONE]
    code_ = session.StreamMessageToExistingSession(
        userName, sessionID, req.UserQuestion, req.ModelType, http.ResponseWriter(c.Writer))
    if code_ != code.CodeSuccess {
        c.SSEvent("error", gin.H{"message": "Failed to send message"})
        return
    }
}
```

### 已有会话的流式发送

```go
func ChatStreamSend(c *gin.Context) {
    req := new(ChatSendRequest)
    userName := c.GetString("userName")
    if err := c.ShouldBindJSON(req); err != nil {
        c.JSON(http.StatusOK, gin.H{"error": "Invalid parameters"})
        return
    }

    // 设置 SSE 头
    c.Header("Content-Type", "text/event-stream")
    c.Header("Cache-Control", "no-cache")
    c.Header("Connection", "keep-alive")
    c.Header("Access-Control-Allow-Origin", "*")
    c.Header("X-Accel-Buffering", "no")

    code_ := session.ChatStreamSend(
        userName, req.SessionID, req.UserQuestion, req.ModelType, http.ResponseWriter(c.Writer))
    if code_ != code.CodeSuccess {
        c.SSEvent("error", gin.H{"message": "Failed to send message"})
        return
    }
}
```

**SSE 头各字段含义：**

| Header | 值 | 作用 |
|--------|-----|------|
| Content-Type | `text/event-stream` | 告诉浏览器这是 SSE 流 |
| Cache-Control | `no-cache` | 禁止缓存，每次都是实时数据 |
| Connection | `keep-alive` | 保持连接不断开 |
| Access-Control-Allow-Origin | `*` | 允许跨域（前端和后端不同端口） |
| X-Accel-Buffering | `no` | Nginx 反向代理时禁止缓冲，否则 Nginx 会攒数据 |

---

## 步骤 5：注册流式路由

### `router/AI.go`

```go
func AIRouter(r *gin.RouterGroup) {
    // ... 同步路由（第三层已有）
    r.POST("/chat/send-stream-new-session", session.CreateStreamSessionAndSendMessage)
    r.POST("/chat/send-stream", session.ChatStreamSend)
}
```

最终新增路由：

| Method | Path | 说明 |
|--------|------|------|
| POST | `/api/v1/AI/chat/send-stream-new-session` | 创建会话 + 流式回复 |
| POST | `/api/v1/AI/chat/send-stream` | 已有会话 + 流式回复 |

---

## 同步 vs 流式对比总结

| 维度 | 同步 | 流式 |
|------|------|------|
| AI 调用 | `model.GenerateResponse` | `model.StreamResponse` |
| 返回方式 | JSON 一次性返回 | SSE 逐 chunk 推送 |
| 前端体验 | 等待 → 整段出现 | 逐字蹦出 |
| 实现复杂度 | 简单 | 需要 Flusher + 回调 + SSE 头 |
| Controller | `c.JSON(200, res)` | `c.Writer.Write` + `Flush` |
| 结束标志 | HTTP 响应结束 | `data: [DONE]\n\n` |

---

## 完整数据流图

```
前端 POST /chat/send-stream-new-session
  → JWT 中间件验证
  → Controller 设置 SSE 头
  → Service: 创建 Session → 写 MySQL
  → SSE 推送: data: {"sessionId": "xxx"}
  → Service: GetOrCreateAIHelper
  → AIHelper.StreamResponse:
      → 用户消息加入内存
      → 调用 model.StreamResponse(ctx, messages, cb):
          → AI SDK stream.Recv() 循环:
              → 收到 chunk → cb(chunk):
                  → writer.Write("data: chunk\n\n")
                  → flusher.Flush()  ← 每次都推送
          → 返回完整内容
      → AI 回复加入内存
  → SSE 推送: data: [DONE]
```

---

## 本层核心知识点回顾

| 知识点 | Go 写法 | Python 对比 |
|--------|---------|-------------|
| 流式读取 | `stream.Recv()` + `io.EOF` | `async for chunk in stream` |
| 实时推送 | `writer.Write` + `flusher.Flush` | `yield` in `StreamingResponse` |
| 回调函数 | `type StreamCallback func(string)` | `Callable[[str], None]` |
| 类型断言 | `writer.(http.Flusher)` | `isinstance(writer, Flusher)` |
| 字符串拼接 | `strings.Builder` | `io.StringIO` 或 `"".join()` |
| SSE 协议 | 手动拼 `data: xxx\n\n` | 同上，都是手动拼 |

---

## 思考题

1. 如果用户在流式输出过程中断开了连接（关闭浏览器），服务端的 `stream.Recv()` 循环会怎样？会一直跑下去吗？有没有 goroutine 泄漏风险？
2. 为什么 `Flush()` 必须每次 Write 之后都调用？如果只在最后调用一次会怎样？
3. 前端用 `EventSource` API 还是 `fetch` + `ReadableStream` 来接收 SSE？各有什么优缺点？（提示：本项目用的是 POST 请求，`EventSource` 只支持 GET）
