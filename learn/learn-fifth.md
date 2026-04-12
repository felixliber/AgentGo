# 第五层：RabbitMQ 异步消息存储

> 目标：聊天消息不再同步写数据库，而是推送到 RabbitMQ 消息队列，由后台消费者异步落库。

> 前置依赖：第四层（同步/流式聊天已跑通）

---

## 为什么要异步存储？

同步写库的问题：

```
用户发消息 → AI 生成回复 → 写用户消息到 MySQL → 写 AI 回复到 MySQL → 返回前端
                                    ↑ 每次多等 10-50ms
```

异步方案：

```
用户发消息 → AI 生成回复 → 推 MQ（<1ms）→ 返回前端
                              ↓
                     后台消费者 → 写 MySQL（用户无感知）
```

AI 生成回复本身就要好几秒，消息存储不应该再拖慢响应速度。推到队列几乎零延迟，让消费者慢慢写库。

> **对比 Python**：FastAPI 中做同样的事通常用 Celery + Redis/RabbitMQ。Go 这边直接用 RabbitMQ 客户端库，不需要额外的任务框架。

---

## RabbitMQ 基础概念

```
Producer（生产者）→ Exchange（交换机）→ Queue（队列）→ Consumer（消费者）
```

本项目用的是最简单的 **Work 模式**：不指定 Exchange（用默认交换机），消息直接进队列。

- **Producer**：AIHelper 的 `saveFunc`，每次用户/AI 发消息就推一条。
- **Queue**：名为 `"Message"` 的队列。
- **Consumer**：后台 goroutine，从队列取消息写入 MySQL。

---

## 步骤 1：扩展配置

`config/config.toml` 中已有：

```toml
[rabbitmqConfig]
host = "127.0.0.1"
port = 5672
username = "root"
password = "123456"
vhost = "/"
```

`config/config.go` 中对应的结构体：

```go
type Rabbitmq struct {
    RabbitmqPort     int    `toml:"port"`
    RabbitmqHost     string `toml:"host"`
    RabbitmqUsername string `toml:"username"`
    RabbitmqPassword string `toml:"password"`
    RabbitmqVhost    string `toml:"vhost"`
}

type Config struct {
    // ... 其他配置
    Rabbitmq `toml:"rabbitmqConfig"`
}
```

---

## 步骤 2：RabbitMQ 通用封装

### `common/rabbitmq/rabbitmq.go`

```go
package rabbitmq

import (
    "GopherAI/config"
    "fmt"
    "log"
    "github.com/streadway/amqp"
)

// 全局连接对象，所有队列复用
var conn *amqp.Connection

// 初始化连接
func initConn() {
    c := config.GetConfig()
    mqUrl := fmt.Sprintf(
        "amqp://%s:%s@%s:%d/%s",
        c.RabbitmqUsername, c.RabbitmqPassword,
        c.RabbitmqHost, c.RabbitmqPort, c.RabbitmqVhost,
    )
    var err error
    conn, err = amqp.Dial(mqUrl)
    if err != nil {
        log.Fatalf("RabbitMQ connection failed: %v", err)
    }
}

// RabbitMQ 结构体
type RabbitMQ struct {
    conn     *amqp.Connection
    channel  *amqp.Channel
    Exchange string
    Key      string // Work 模式下 Key 就是队列名
}

func NewRabbitMQ(exchange string, key string) *RabbitMQ {
    return &RabbitMQ{Exchange: exchange, Key: key}
}

func (r *RabbitMQ) Destroy() {
    _ = r.channel.Close()
    _ = r.conn.Close()
}
```

**关键点解释：**

- `amqp.Dial(url)` — 建立 TCP 连接到 RabbitMQ 服务器。AMQP 协议连接串格式：`amqp://user:pass@host:port/vhost`。
- `log.Fatalf` — 打印日志后**直接退出程序**。连不上 MQ 就不启动，这是合理的——消息存储是核心功能。
- `conn` 是全局变量，所有队列共用一个 TCP 连接，但各自有独立的 `channel`。

> **连接 vs Channel**：一个 TCP 连接上可以开多个 Channel（轻量级虚拟连接）。类似 HTTP/2 的多路复用。

### 创建 Work 模式实例

```go
func NewWorkRabbitMQ(queue string) *RabbitMQ {
    rabbitmq := NewRabbitMQ("", queue) // 空 Exchange = 使用默认交换机

    if conn == nil {
        initConn() // 懒初始化连接
    }
    rabbitmq.conn = conn

    var err error
    rabbitmq.channel, err = rabbitmq.conn.Channel()
    if err != nil {
        panic(err.Error())
    }
    return rabbitmq
}
```

**关键点**：`Exchange: ""` 表示使用 RabbitMQ 的默认交换机。默认交换机的规则：把消息路由到与 routing key **同名**的队列。所以 `Key = "Message"` 意味着消息会进入名为 `"Message"` 的队列。

### 发布消息

```go
func (r *RabbitMQ) Publish(message []byte) error {
    // 声明队列（不存在时自动创建）
    _, err := r.channel.QueueDeclare(r.Key, false, false, false, false, nil)
    if err != nil {
        return err
    }

    // 发送消息到队列
    return r.channel.Publish(
        r.Exchange, // 交换机（空 = 默认）
        r.Key,      // routing key（= 队列名）
        false,      // mandatory
        false,      // immediate
        amqp.Publishing{
            ContentType: "text/plain",
            Body:        message, // 消息体是字节数组
        },
    )
}
```

**`QueueDeclare` 参数解释：**

```go
QueueDeclare(
    name,       // 队列名
    durable,    // 持久化？false = 服务重启后队列丢失
    autoDelete, // 无消费者时自动删除？
    exclusive,  // 排他队列？（仅当前连接可用）
    noWait,     // 不等待服务端确认？
    args,       // 额外参数
)
```

本项目全部传 `false`，是最简配置。**生产环境应该开 `durable: true`**，否则 RabbitMQ 重启消息全丢。

### 消费消息

```go
func (r *RabbitMQ) Consume(handle func(msg *amqp.Delivery) error) {
    // 声明队列
    q, err := r.channel.QueueDeclare(r.Key, false, false, false, false, nil)
    if err != nil {
        panic(err)
    }

    // 注册消费者，获取消息通道
    msgs, err := r.channel.Consume(
        q.Name, // 队列名
        "",     // 消费者标签（空 = 自动生成）
        true,   // autoAck：自动确认
        false,  // exclusive
        false,  // noLocal
        false,  // noWait
        nil,    // args
    )
    if err != nil {
        panic(err)
    }

    // 阻塞循环，持续消费
    for msg := range msgs {
        if err := handle(&msg); err != nil {
            fmt.Println(err.Error())
        }
    }
}
```

**关键点解释：**

- `msgs` 是一个 `<-chan amqp.Delivery`（只读 channel）。`for msg := range msgs` 会阻塞等待新消息，有消息就处理，没消息就等着。
- `autoAck: true` — 消息取出即确认。如果消费失败，消息不会重回队列。**这是简化处理**，生产环境应该用手动 Ack。
- `handle` 是回调函数，具体的消费逻辑由调用方传入。

> **Go channel vs Python Queue**：Go 的 `chan` 是语言内置的并发原语，`for range chan` 是惯用的消费者模式。Python 用 `queue.Queue` 或 `asyncio.Queue`，但消费 RabbitMQ 通常用 `pika` 库的回调模式。

---

## 步骤 3：消息队列消费逻辑

### `common/rabbitmq/meesage.go`

```go
package rabbitmq

import (
    "GopherAI/dao/message"
    "GopherAI/model"
    "encoding/json"
    "github.com/streadway/amqp"
)

// 消息队列的数据结构
type MessageMQParam struct {
    SessionID string `json:"session_id"`
    Content   string `json:"content"`
    UserName  string `json:"user_name"`
    IsUser    bool   `json:"is_user"`
}

// 生产端：序列化消息
func GenerateMessageMQParam(sessionID, content, userName string, IsUser bool) []byte {
    param := MessageMQParam{
        SessionID: sessionID,
        Content:   content,
        UserName:  userName,
        IsUser:    IsUser,
    }
    data, _ := json.Marshal(param)
    return data
}

// 消费端：反序列化 + 写数据库
func MQMessage(msg *amqp.Delivery) error {
    var param MessageMQParam
    err := json.Unmarshal(msg.Body, &param)
    if err != nil {
        return err
    }
    newMsg := &model.Message{
        SessionID: param.SessionID,
        Content:   param.Content,
        UserName:  param.UserName,
        IsUser:    param.IsUser,
    }
    message.CreateMessage(newMsg) // 写入 MySQL
    return nil
}
```

**数据流：**

```
AIHelper.saveFunc 调用
  → GenerateMessageMQParam() 序列化为 JSON bytes
  → RMQMessage.Publish(data) 推入队列
  ...
  → 消费者 goroutine 拿到消息
  → MQMessage() 反序列化
  → message.CreateMessage() 写入 MySQL
```

> **为什么用 JSON 而不是 protobuf？** JSON 简单可读，调试方便。对于每秒几十条消息的量级，JSON 序列化的性能开销可以忽略。如果消息量到了每秒上万条，才考虑 protobuf。

---

## 步骤 4：初始化 + 启动消费者

### `common/rabbitmq/init.go`

```go
package rabbitmq

var (
    RMQMessage *RabbitMQ // 全局 Message 队列实例
)

func InitRabbitMQ() {
    // 创建 Work 模式的队列实例
    RMQMessage = NewWorkRabbitMQ("Message")

    // 启动消费者（后台 goroutine）
    go RMQMessage.Consume(MQMessage)
}

func DestroyRabbitMQ() {
    RMQMessage.Destroy()
}
```

**关键点解释：**

- `go RMQMessage.Consume(MQMessage)` — 用 `go` 关键字启动一个 goroutine。`Consume` 内部是阻塞循环，所以必须放到 goroutine 里，否则会阻塞 main 函数。
- 这个 goroutine 在整个应用生命周期内运行，持续消费队列中的消息。

> **对比 Python**：Celery worker 是独立进程，需要单独启动 `celery -A app worker`。Go 的 goroutine 直接在主进程内启动，部署更简单——只有一个二进制文件。

---

## 步骤 5：接入 AIHelper

### `common/aihelper/aihelper.go` 中的 `saveFunc`

```go
func NewAIHelper(model_ AIModel, SessionID string) *AIHelper {
    return &AIHelper{
        model:    model_,
        messages: make([]*model.Message, 0),
        // 默认的存储函数：推送到 RabbitMQ
        saveFunc: func(msg *model.Message) (*model.Message, error) {
            data := rabbitmq.GenerateMessageMQParam(
                msg.SessionID, msg.Content, msg.UserName, msg.IsUser)
            err := rabbitmq.RMQMessage.Publish(data)
            return msg, err
        },
        SessionID: SessionID,
    }
}
```

**设计亮点：策略模式**

`saveFunc` 是一个**函数类型的字段**，在创建 AIHelper 时注入。这意味着：

- 默认策略：推送到 RabbitMQ
- 可以通过 `SetSaveFunc` 替换为其他策略（比如直接写数据库、写文件等）
- 测试时可以注入 mock 函数

```go
func (a *AIHelper) SetSaveFunc(saveFunc func(*model.Message) (*model.Message, error)) {
    a.saveFunc = saveFunc
}
```

> **对比 Python**：这就是"依赖注入"，但不是通过框架（如 FastAPI 的 `Depends`），而是通过**函数作为一等公民**直接传入。Python 也能这样做，但通常用类继承或依赖注入框架。

### `AddMessage` 中的调用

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
        a.saveFunc(&userMsg) // 这里触发异步存储
    }
}
```

`Save` 参数的意义：
- `true`：用户新发的消息 → 需要推到 MQ 存储
- `false`：启动时从数据库恢复的消息 → 已经在库里了，只加内存

---

## 步骤 6：更新 main.go

```go
func main() {
    conf := config.GetConfig()

    // 初始化 MySQL
    if err := mysql.InitMysql(); err != nil {
        log.Println("InitMysql error, " + err.Error())
        return
    }

    // 从数据库恢复 AI 对话上下文
    readDataFromDB()

    // 初始化 Redis
    redis.Init()

    // 初始化 RabbitMQ + 启动消费者 goroutine
    rabbitmq.InitRabbitMQ()
    log.Println("rabbitmq init success")

    // 启动 HTTP 服务
    err := StartServer(conf.Host, conf.Port)
    if err != nil {
        panic(err)
    }
}
```

**初始化顺序很重要：**

1. MySQL 先启动（消费者要写库）
2. `readDataFromDB()` 恢复内存（依赖 MySQL）
3. Redis 初始化（注册流程依赖）
4. RabbitMQ 初始化（AIHelper 的 saveFunc 依赖 `RMQMessage`）
5. 最后启动 HTTP

如果顺序错了，比如先启动 HTTP 再初始化 RabbitMQ，用户发消息时 `RMQMessage` 还是 nil，直接 panic。

---

## 完整消息流转图

```
用户发消息
  → AIHelper.AddMessage(question, Save=true)
    → saveFunc():
      → GenerateMessageMQParam() 序列化
      → RMQMessage.Publish() 推入 "Message" 队列
        → [异步] 消费者 goroutine 取到消息
          → MQMessage() 反序列化
          → message.CreateMessage() 写入 MySQL

AI 生成回复
  → AIHelper.AddMessage(reply, Save=true)
    → 同上流程，AI 回复也异步存储

服务重启
  → readDataFromDB()
    → message.GetAllMessages() 从 MySQL 读所有消息
    → 按 userName+sessionID 分组
    → manager.GetOrCreateAIHelper() 恢复 AIHelper
    → helper.AddMessage(content, Save=false) 只恢复内存，不重复入库
```

---

## 本层核心知识点回顾

| 知识点 | Go 写法 | Python 对比 |
|--------|---------|-------------|
| 消息队列 | `streadway/amqp` 直接操作 | Celery + RabbitMQ / pika |
| 后台任务 | `go func()` goroutine | Celery worker（独立进程） |
| 序列化 | `json.Marshal` / `json.Unmarshal` | `json.dumps` / `json.loads` |
| 策略模式 | 函数类型字段注入 | `Callable` 或类继承 |
| 全局单例 | 包级变量 `var RMQMessage` | 模块级变量 |
| Channel 消费 | `for msg := range msgs` | `for msg in consumer` |
| 连接 vs Channel | 一个 TCP 连接多个 Channel | 同理（AMQP 协议特性） |

---

## 思考题

1. `autoAck: true` 意味着消息取出即确认。如果 `MQMessage()` 内部 `CreateMessage` 写库失败了，这条消息就丢了。如何改成"写库成功才确认"？需要改哪几行代码？
2. `QueueDeclare` 的 `durable` 设为 `false`。如果 RabbitMQ 服务器重启了，队列里还没消费的消息会怎样？生产环境你会怎么配？
3. 为什么消费者用 goroutine 而不是独立进程？如果消费速度跟不上生产速度，怎么扩展？（提示：可以启动多个消费者 goroutine 吗？）
