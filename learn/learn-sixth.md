# 第六层：多会话管理 + 图像识别

> 目标：支持每个用户拥有多个独立的 AI 会话，并集成 ONNX 本地图像识别功能。

> 前置依赖：第五层（消息异步存储已就绪）

---

## Part A：多会话管理

### 核心问题

一个用户可能同时有多个对话："工作助手"、"代码审查"、"日常闲聊"……每个会话的上下文必须隔离，不能串台。

---

## 步骤 A1：AIHelperManager — 二级 Map

### `common/aihelper/manager.go`

```go
type AIHelperManager struct {
    helpers map[string]map[string]*AIHelper // map[用户名]map[会话ID]*AIHelper
    mu      sync.RWMutex                    // 读写锁保护并发访问
}

func NewAIHelperManager() *AIHelperManager {
    return &AIHelperManager{
        helpers: make(map[string]map[string]*AIHelper),
    }
}
```

**数据结构图：**

```
helpers = {
    "user_张三": {
        "session-uuid-001": *AIHelper{ messages: [...], model: OpenAI },
        "session-uuid-002": *AIHelper{ messages: [...], model: Ollama },
    },
    "user_李四": {
        "session-uuid-003": *AIHelper{ messages: [...], model: OpenAI },
    },
}
```

> **对比 Python**：等价于 `defaultdict(dict)`，但 Go 的 map 不是并发安全的，必须加锁。Python 的 `dict` 在 CPython 中由 GIL 保护单线程访问安全，但多线程也要加锁。

### 获取或创建 AIHelper

```go
func (m *AIHelperManager) GetOrCreateAIHelper(userName string, sessionID string, modelType string, config map[string]interface{}) (*AIHelper, error) {
    m.mu.Lock()         // 写锁（可能要创建新条目）
    defer m.mu.Unlock()

    // 获取用户的会话映射
    userHelpers, exists := m.helpers[userName]
    if !exists {
        userHelpers = make(map[string]*AIHelper)
        m.helpers[userName] = userHelpers
    }

    // 检查会话是否已存在
    helper, exists := userHelpers[sessionID]
    if exists {
        return helper, nil // 已有，直接返回
    }

    // 不存在，创建新的
    factory := GetGlobalFactory()
    helper, err := factory.CreateAIHelper(ctx, modelType, sessionID, config)
    if err != nil {
        return nil, err
    }

    userHelpers[sessionID] = helper
    return helper, nil
}
```

**关键点解释：**

- `m.mu.Lock()` — 写锁。因为可能会往 map 里插入新元素（写操作），所以用写锁而不是读锁。
- `defer m.mu.Unlock()` — 函数返回时自动解锁。`defer` 是 Go 的资源管理利器，保证无论正常返回还是 panic 都能解锁。
- **先查后创建**的模式：先看有没有，有就返回，没有就创建。这在加锁的代码块内完成，避免两个 goroutine 同时为同一个 session 创建 AIHelper。

> **对比 Python**：
> ```python
> with self.lock:
>     if user not in self.helpers:
>         self.helpers[user] = {}
>     if session not in self.helpers[user]:
>         self.helpers[user][session] = create_helper()
>     return self.helpers[user][session]
> ```
> 逻辑完全一样，Go 用 `defer` 代替 Python 的 `with`。

### 只读操作用读锁

```go
func (m *AIHelperManager) GetAIHelper(userName string, sessionID string) (*AIHelper, bool) {
    m.mu.RLock()        // 读锁（不修改数据）
    defer m.mu.RUnlock()

    userHelpers, exists := m.helpers[userName]
    if !exists {
        return nil, false
    }
    helper, exists := userHelpers[sessionID]
    return helper, exists
}
```

**读写锁的区别：**

| 操作 | 锁类型 | 允许并发 |
|------|--------|---------|
| `GetAIHelper` 查询 | `RLock`（读锁） | 多个读可以并发 |
| `GetOrCreateAIHelper` 创建 | `Lock`（写锁） | 排斥所有读和写 |
| `RemoveAIHelper` 删除 | `Lock`（写锁） | 排斥所有读和写 |
| `GetUserSessions` 列举 | `RLock`（读锁） | 多个读可以并发 |

这样设计让读操作不互相阻塞，只有写操作才独占，大幅提升并发性能。

### 获取用户所有会话

```go
func (m *AIHelperManager) GetUserSessions(userName string) []string {
    m.mu.RLock()
    defer m.mu.RUnlock()

    userHelpers, exists := m.helpers[userName]
    if !exists {
        return []string{}
    }

    sessionIDs := make([]string, 0, len(userHelpers))
    for sessionID := range userHelpers {
        sessionIDs = append(sessionIDs, sessionID)
    }
    return sessionIDs
}
```

`for key := range map` — 遍历 map 的所有 key。Go 的 map 遍历顺序是随机的（每次运行可能不同），如果需要有序应该排序。

### 移除会话

```go
func (m *AIHelperManager) RemoveAIHelper(userName string, sessionID string) {
    m.mu.Lock()
    defer m.mu.Unlock()

    userHelpers, exists := m.helpers[userName]
    if !exists {
        return
    }
    delete(userHelpers, sessionID)

    // 用户没有会话了，清理用户映射（防止内存泄漏）
    if len(userHelpers) == 0 {
        delete(m.helpers, userName)
    }
}
```

**注意最后的清理逻辑**：如果用户的所有会话都删了，把用户本身也从 map 里移除。否则时间久了会积累大量空 map，浪费内存。

### 全局单例

```go
var globalManager *AIHelperManager
var once sync.Once

func GetGlobalManager() *AIHelperManager {
    once.Do(func() {
        globalManager = NewAIHelperManager()
    })
    return globalManager
}
```

`sync.Once` 保证 `NewAIHelperManager()` 只执行一次，即使被多个 goroutine 并发调用。比第一层的"判空初始化"更安全——没有竞态条件。

> **对比 Python**：Python 模块导入天然是单例（模块只加载一次）。Go 没有这个保证，`init()` 函数虽然只执行一次但顺序不可控，`sync.Once` 是最推荐的做法。

---

## 步骤 A2：启动时恢复会话上下文

### `main.go` 中的 `readDataFromDB`

```go
func readDataFromDB() error {
    manager := aihelper.GetGlobalManager()

    // 从数据库读取所有历史消息
    msgs, err := message.GetAllMessages()
    if err != nil {
        return err
    }

    // 遍历每条消息，恢复到对应的 AIHelper
    for i := range msgs {
        m := &msgs[i]
        modelType := "1" // 默认 OpenAI
        config := make(map[string]interface{})

        // 获取或创建 AIHelper（如果该用户+会话的 helper 不存在就创建）
        helper, err := manager.GetOrCreateAIHelper(
            m.UserName, m.SessionID, modelType, config)
        if err != nil {
            log.Printf("[readDataFromDB] failed for user=%s session=%s: %v",
                m.UserName, m.SessionID, err)
            continue
        }

        // 恢复消息到内存（Save=false，不再推 MQ）
        helper.AddMessage(m.Content, m.UserName, m.IsUser, false)
    }

    log.Println("AIHelperManager init success")
    return nil
}
```

**关键设计：**

- 消息按 `created_at asc` 排序（在 DAO 层保证），恢复时按时间顺序加入，保证对话上下文正确。
- `Save: false` — 这些消息已经在数据库里了，恢复时只加内存，不重复推 MQ。
- `for i := range msgs` + `m := &msgs[i]` 而不是 `for _, m := range msgs`。后者的 `m` 是值拷贝，取地址会指向同一个临时变量（Go 的经典陷阱）。

> **这个"重放"策略的问题**：如果有 100 万条消息，启动时全部加载到内存会很慢且占内存大。生产环境应该按需加载（比如只加载最近 N 条，或者用户登录时再加载）。

---

## Part B：图像识别

### 技术背景

- **ONNX**（Open Neural Network Exchange）：通用的神经网络模型格式，一次训练到处运行。
- **MobileNetV2**：Google 开发的轻量级图像分类模型，1000 个类别（ImageNet）。
- **onnxruntime_go**：ONNX 运行时的 Go 绑定库。

---

## 步骤 B1：图像识别器

### `common/image/image_recognizer.go`

#### 结构体定义

```go
type ImageRecognizer struct {
    session      *ort.Session[float32] // ONNX 推理会话
    inputName    string                // 输入节点名
    outputName   string                // 输出节点名
    inputH       int                   // 输入图像高度
    inputW       int                   // 输入图像宽度
    labels       []string              // 1000 个类别名称
    inputTensor  *ort.Tensor[float32]  // 预分配的输入张量
    outputTensor *ort.Tensor[float32]  // 预分配的输出张量
}

const (
    defaultInputName  = "data"
    defaultOutputName = "mobilenetv20_output_flatten0_reshape0"
)
```

#### 创建识别器

```go
func NewImageRecognizer(modelPath, labelPath string, inputH, inputW int) (*ImageRecognizer, error) {
    if inputH <= 0 || inputW <= 0 {
        inputH, inputW = 224, 224
    }

    // 初始化 ONNX 环境（全局只执行一次）
    initOnce.Do(func() {
        initErr = ort.InitializeEnvironment()
    })
    if initErr != nil {
        return nil, fmt.Errorf("onnxruntime initialize error: %w", initErr)
    }

    // 创建输入 Tensor：形状 [1, 3, 224, 224]
    // 1=batch size, 3=RGB通道, 224x224=图像尺寸
    inputShape := ort.NewShape(1, 3, int64(inputH), int64(inputW))
    inData := make([]float32, inputShape.FlattenedSize())
    inTensor, err := ort.NewTensor(inputShape, inData)
    if err != nil {
        return nil, fmt.Errorf("create input tensor failed: %w", err)
    }

    // 创建输出 Tensor：形状 [1, 1000]（1000 个类别的概率）
    outShape := ort.NewShape(1, 1000)
    outTensor, err := ort.NewEmptyTensor[float32](outShape)
    if err != nil {
        inTensor.Destroy()
        return nil, fmt.Errorf("create output tensor failed: %w", err)
    }

    // 创建推理会话
    session, err := ort.NewSession[float32](
        modelPath,
        []string{defaultInputName},
        []string{defaultOutputName},
        []*ort.Tensor[float32]{inTensor},
        []*ort.Tensor[float32]{outTensor},
    )
    if err != nil {
        inTensor.Destroy()
        outTensor.Destroy()
        return nil, fmt.Errorf("create onnx session failed: %w", err)
    }

    // 读取标签文件（每行一个类别名）
    labels, err := loadLabels(labelPath)
    // ... 错误处理

    return &ImageRecognizer{
        session: session, inputTensor: inTensor,
        outputTensor: outTensor, labels: labels,
        inputH: inputH, inputW: inputW,
    }, nil
}
```

**关键点解释：**

- `ort.NewShape(1, 3, 224, 224)` — NCHW 格式：N(batch)=1, C(channel)=3(RGB), H=224, W=224。
- **预分配 Tensor**：输入输出 Tensor 在创建时就分配好内存，推理时直接写入数据，避免每次请求都分配/释放内存。
- `defer` 式的错误处理：如果后续步骤失败，要手动 `Destroy()` 已经创建的 Tensor，防止内存泄漏。Go 没有析构函数，需要手动管理 C 语言绑定的资源。

> **对比 Python**：`onnxruntime.InferenceSession(model_path)` 一行搞定。Go 需要手动管理输入输出 Tensor 的生命周期，因为底层是 C++ 库。

#### 释放资源

```go
func (r *ImageRecognizer) Close() {
    if r.session != nil {
        _ = r.session.Destroy()
        r.session = nil
    }
    if r.inputTensor != nil {
        _ = r.inputTensor.Destroy()
        r.inputTensor = nil
    }
    if r.outputTensor != nil {
        _ = r.outputTensor.Destroy()
        r.outputTensor = nil
    }
}
```

配合 `defer recognizer.Close()` 使用，保证资源释放。

---

## 步骤 B2：图像预处理 + 推理

### 核心推理函数

```go
func (r *ImageRecognizer) PredictFromImage(img image.Image) (string, error) {
    // 1. 缩放到 224x224
    resizedImg := image.NewRGBA(image.Rect(0, 0, r.inputW, r.inputH))
    draw.CatmullRom.Scale(resizedImg, resizedImg.Bounds(), img, img.Bounds(), draw.Over, nil)

    // 2. 像素提取 + 归一化，转为 NCHW 格式
    h, w := r.inputH, r.inputW
    ch := 3
    data := make([]float32, h*w*ch)

    for y := 0; y < h; y++ {
        for x := 0; x < w; x++ {
            c := resizedImg.At(x, y)
            r, g, b, _ := c.RGBA() // 返回 0~65535 的值

            // 归一化到 0~1
            rf := float32(r>>8) / 255.0
            gf := float32(g>>8) / 255.0
            bf := float32(b>>8) / 255.0

            // NCHW 排列：先所有R，再所有G，再所有B
            data[y*w+x] = rf           // R 通道
            data[h*w+y*w+x] = gf       // G 通道
            data[2*h*w+y*w+x] = bf     // B 通道
        }
    }

    // 3. 填充输入 Tensor
    inData := r.inputTensor.GetData()
    copy(inData, data)

    // 4. 运行推理
    if err := r.session.Run(); err != nil {
        return "", fmt.Errorf("onnx run error: %w", err)
    }

    // 5. 从输出 Tensor 中找最大概率的类别
    outData := r.outputTensor.GetData()
    maxIdx := 0
    maxVal := outData[0]
    for i := 1; i < len(outData); i++ {
        if outData[i] > maxVal {
            maxVal = outData[i]
            maxIdx = i
        }
    }

    // 6. 返回类别名称
    if maxIdx >= 0 && maxIdx < len(r.labels) {
        return r.labels[maxIdx], nil
    }
    return "Unknown", nil
}
```

**图像处理流程详解：**

```
原图（任意尺寸，如 1920x1080）
  ↓ draw.CatmullRom.Scale（高质量缩放算法）
224x224 RGBA 图像
  ↓ 像素遍历
每个像素的 R,G,B 值（0~255）
  ↓ / 255.0
归一化到 [0, 1] 的浮点数
  ↓ NCHW 排列
float32 数组 [1 x 3 x 224 x 224] = 150528 个浮点数
  ↓ ONNX 推理
1000 个概率值
  ↓ argmax
最大概率的类别索引 → 查标签表 → "golden retriever"
```

**关键点解释：**

- `r>>8` — Go 的 `RGBA()` 方法返回 16 位颜色值（0~65535），右移 8 位变成 8 位（0~255）。
- **NCHW 格式**：N=batch, C=channel, H=height, W=width。数据排列是先所有 R 像素，再所有 G 像素，再所有 B 像素。这是 PyTorch 的默认格式，也是大多数 ONNX 模型的输入格式。
- **为什么必须 224x224？** MobileNetV2 在训练时用的就是 224x224 的图片。模型的第一层卷积核是固定大小的，输入尺寸必须匹配。传入 1920x1080 会在缩放这步变成 224x224。
- `CatmullRom` 是高质量的插值算法（双三次插值的一种），比最近邻插值（`NearestNeighbor`）效果好很多。

> **对比 Python**：
> ```python
> from PIL import Image
> import numpy as np
>
> img = Image.open(file).resize((224, 224))
> data = np.array(img).transpose(2, 0, 1).astype(np.float32) / 255.0
> ```
> Python 两行搞定的事，Go 需要手动遍历像素和排列数据。代价是 Go 的性能更好，且不依赖 numpy。

### 从字节流预测

```go
func (r *ImageRecognizer) PredictFromBuffer(buf []byte) (string, error) {
    img, _, err := image.Decode(bytes.NewReader(buf))
    if err != nil {
        return "", fmt.Errorf("failed to decode image from buffer: %w", err)
    }
    return r.PredictFromImage(img)
}
```

`image.Decode` 自动识别图片格式（JPEG/PNG/GIF），前提是导入了对应的解码器：

```go
import (
    _ "image/gif"
    _ "image/jpeg"
    _ "image/png"
)
```

`_ "image/jpeg"` — 下划线 import 是 Go 的特殊语法：只执行包的 `init()` 函数（注册解码器），不直接使用包的导出内容。

---

## 步骤 B3：Service 层

### `service/image/image.go`

```go
func RecognizeImage(file *multipart.FileHeader) (string, error) {
    // 模型和标签文件的路径（硬编码，生产环境应放配置）
    modelPath := "/root/models/mobilenetv2/mobilenetv2-7.onnx"
    labelPath := "/root/imagenet_classes.txt"
    inputH, inputW := 224, 224

    // 每次请求创建一个新的识别器
    recognizer, err := image.NewImageRecognizer(modelPath, labelPath, inputH, inputW)
    if err != nil {
        return "", err
    }
    defer recognizer.Close() // 请求结束释放资源

    // 打开上传的文件
    src, err := file.Open()
    if err != nil {
        return "", err
    }
    defer src.Close()

    // 读取文件内容到内存
    buf, err := io.ReadAll(src)
    if err != nil {
        return "", err
    }

    // 推理
    return recognizer.PredictFromBuffer(buf)
}
```

**注意**：每次请求都 `NewImageRecognizer` + `Close()`，这意味着每次都重新加载模型文件。生产环境应该把识别器做成全局单例，启动时加载一次，多次复用。

---

## 步骤 B4：Controller + Router

### `controller/image/image.go`

```go
type RecognizeImageResponse struct {
    ClassName string `json:"class_name,omitempty"`
    controller.Response
}

func RecognizeImage(c *gin.Context) {
    res := new(RecognizeImageResponse)

    // 从 multipart form 中获取上传的文件
    file, err := c.FormFile("image")
    if err != nil {
        c.JSON(http.StatusOK, res.CodeOf(code.CodeInvalidParams))
        return
    }

    className, err := image.RecognizeImage(file)
    if err != nil {
        c.JSON(http.StatusOK, res.CodeOf(code.CodeServerBusy))
        return
    }

    res.Success()
    res.ClassName = className
    c.JSON(http.StatusOK, res)
}
```

`c.FormFile("image")` — 从 `multipart/form-data` 请求中获取名为 `image` 的文件。返回 `*multipart.FileHeader`，包含文件名、大小和读取器。

### `router/Image.go`

```go
func ImageRouter(r *gin.RouterGroup) {
    r.POST("/recognize", image.RecognizeImage)
}
```

### `router/router.go` 中挂载

```go
{
    ImageGroup := enterRouter.Group("/image")
    ImageGroup.Use(jwt.Auth()) // 需要登录
    ImageRouter(ImageGroup)
}
```

最终路由：

| Method | Path | 说明 |
|--------|------|------|
| POST | `/api/v1/image/recognize` | 上传图片识别，需要 JWT |

---

## 测试接口

```bash
curl -X POST http://localhost:9090/api/v1/image/recognize \
  -H "Authorization: Bearer <your-jwt-token>" \
  -F "image=@/path/to/cat.jpg"
```

预期返回：

```json
{
    "class_name": "tabby, tabby cat",
    "status_code": 1000,
    "status_msg": "success"
}
```

---

## 完整图像识别数据流

```
用户上传图片
  → POST /api/v1/image/recognize (multipart/form-data)
  → JWT 中间件验证
  → Controller: c.FormFile("image") 获取文件
  → Service: RecognizeImage
      → NewImageRecognizer 加载模型 + 标签
      → file.Open() + io.ReadAll() 读取图片字节
      → PredictFromBuffer:
          → image.Decode 解码图片
          → PredictFromImage:
              → CatmullRom.Scale 缩放到 224x224
              → 像素遍历 → 归一化 → NCHW 排列
              → session.Run() ONNX 推理
              → argmax 取最大概率类别
              → 查标签表返回类别名
      → recognizer.Close() 释放资源
  → 返回 { class_name: "tabby cat" }
```

---

## 本层核心知识点回顾

| 知识点 | Go 写法 | Python 对比 |
|--------|---------|-------------|
| 并发安全 Map | `map` + `sync.RWMutex` | `dict` + `threading.RWLock` |
| 单例模式 | `sync.Once` | 模块级变量 |
| 读写锁 | `RLock/Lock` 分离 | 读多写少时提升并发 |
| ONNX 推理 | `onnxruntime_go` C 绑定 | `onnxruntime` Python 包 |
| 图像缩放 | `golang.org/x/image/draw` | `PIL.Image.resize` |
| 归一化 | 手动遍历像素 `/ 255.0` | `np.array() / 255.0` |
| 文件上传 | `c.FormFile("image")` | `UploadFile` 类型 |
| 下划线 import | `_ "image/jpeg"` 注册解码器 | 无对应概念 |
| 资源管理 | `defer Close()` 手动释放 | `with` 语句 / GC 自动回收 |

---

## 思考题

1. `AIHelperManager` 用 `sync.RWMutex` 保护。如果改用 `sync.Map`（Go 标准库的并发安全 Map），有什么优缺点？什么场景下 `sync.Map` 更合适？
2. 图像识别没有做归一化的标准化（减均值除方差），只做了 `/ 255.0`。ImageNet 预训练模型通常需要 `mean=[0.485, 0.456, 0.406], std=[0.229, 0.224, 0.225]` 的标准化。缺少这步会影响识别准确率吗？
3. 如果 10 个用户同时上传图片，每次都 `NewImageRecognizer` 加载模型文件，性能如何？你会怎么优化？

---

## 全部六层总结

```
第1层  项目骨架 + 配置         → 能跑起来
第2层  数据库 + 用户认证        → 能注册登录
第3层  AI 聊天（同步）          → 能和 AI 对话
第4层  AI 聊天（流式 SSE）      → 体验像 ChatGPT
第5层  RabbitMQ 异步存储        → 消息不丢、响应更快
第6层  多会话管理 + 图像识别     → 功能完整

每一层都在前一层的基础上叠加，每一层都可以独立测试。
```
