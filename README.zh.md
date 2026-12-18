# Ares

[English](README.md)

基于 `net/http` 的轻量级 Go Web 框架，无第三方依赖。

## 特性

- **轻量级**：仅需 Go 1.27.0 或更高版本的标准库
- **标准库优先**：使用 Go 标准库（slog、encoding/json）
- **简洁的 API**：清晰直观的处理器签名
- **路由**：使用 `http.ServeMux` 匹配 HTTP 方法和路径参数
- **优雅关闭**：内置优雅关闭服务器支持
- **中间件**：包含日志和恢复中间件
- **丰富的生态系统**：提供扩展中间件和应用模板

## 安装

```bash
go get github.com/xushuhui/ares
```

## 快速开始

### 简单使用

```go
package main

import (
    "net/http"
    "github.com/xushuhui/ares"
)

func main() {
    // 创建带默认中间件的应用（logger + recovery）
    app := ares.Default()

    // 定义路由
    app.GET("/hello", func(ctx *ares.Context) error {
        return ctx.JSON(http.StatusOK, map[string]string{
            "message": "Hello, World!",
        })
    })

    // 启动服务器
    app.Run(":8080")
}
```

### 手动配置

```go
package main

import (
    "net/http"
    "log/slog"
    "os"
    "github.com/xushuhui/ares"
    "github.com/xushuhui/ares/middleware/logger"
    "github.com/xushuhui/ares/middleware/recovery"
)

func main() {
    // 创建带自定义日志的应用
    customLogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
        Level: slog.LevelInfo,
    }))
    app := ares.New(ares.WithLogger(customLogger))

    // 手动添加中间件以获得完全控制
    app.Use(logger.New(logger.WithLogger(app.Logger())))
    app.Use(recovery.New(recovery.WithLogger(app.Logger())))

    // 定义路由
    app.GET("/hello", func(ctx *ares.Context) error {
        return ctx.JSON(http.StatusOK, map[string]string{
            "message": "Hello, World!",
        })
    })

    // 启动服务器
    app.Run(":8080")
}
```

## 核心概念

### 处理器签名

Ares 使用简单的处理器签名，返回 error 以便更好地处理错误：

```go
func MyHandler(ctx *ares.Context) error {
    // 访问请求数据
    id := ctx.Param("id")
    query := ctx.Query("q")

    // 绑定 JSON 请求体
    var req MyRequest
    if err := ctx.Bind(&req); err != nil {
        return err  // 错误将被自动记录和处理
    }

    // 发送 JSON 响应
    return ctx.JSON(200, map[string]any{
        "id":   id,
        "data": data,
    })
}
```

**错误处理**：如果处理器返回错误：
- 错误会自动记录请求详情
- 尚未提交响应时，Bind 的非法 JSON 返回 400，超过读取上限返回 413，其他普通错误返回通用 500。
- 这允许清晰的错误传播，无需在每个处理器中手动处理错误

**查询参数示例**：

```go
// 简单查询：/search?keyword=go&page=1&enabled=true
func Search(ctx *ares.Context) error {
    keyword := ctx.Query("keyword")                    // "go"
    page := ctx.QueryInt("page", 1)                    // 1
    enabled := ctx.QueryBool("enabled", false)         // true
    price := ctx.QueryFloat("price", 0.0)              // 0.0

    // 使用这些值...
}

// 表单数据
func Login(ctx *ares.Context) error {
    if err := ctx.Request.ParseForm(); err != nil {
        return errors.BadRequest("invalid form")
    }
    return authenticate(ctx.Request.PostForm.Get("username"), ctx.Request.PostForm.Get("password"))
}

// 文件上传
func Upload(ctx *ares.Context) error {
    file, err := ctx.FormFile("file")
    if err != nil {
        return err
    }
    return ctx.SaveUploadedFile(file, "./uploads/"+file.Filename)
}
```

### Context 方法

**请求**：
- `ctx.Param(key string)` - 获取 URL 参数
- `ctx.Query(key string)` - 获取查询参数
- `ctx.QueryDefault(key, default string)` - 获取查询参数，带默认值
- `ctx.QueryInt(key string, default int)` - 获取查询参数为 int 类型
- `ctx.QueryBool(key string, default bool)` - 获取查询参数为 bool 类型
- `ctx.QueryFloat(key string, default float64)` - 获取查询参数为 float64 类型
- `ctx.Bind(v any)` - 解码 JSON 请求体
- `ctx.Cookie(name string)` - 获取 cookie
- `ctx.GetHeader(key string)` - 获取请求头
- `ctx.FormFile(name string)` - 获取上传的文件
- `ctx.SaveUploadedFile(file, dst string)` - 保存上传的文件
- `ctx.MultipartForm()` - 获取 multipart 表单数据

**响应**：
- `ctx.JSON(code int, v any)` - 发送 JSON 响应
- `ctx.String(code int, s string)` - 发送纯文本响应
- `ctx.Status(code int)` - 仅发送状态码
- `ctx.SetCookie(cookie *http.Cookie)` - 设置 cookie
- `ctx.SetHeader(key, value string)` - 设置响应头
- `ctx.Redirect(code int, url string)` - 重定向到 URL
- `ctx.File(filepath string)` - 发送文件
- `ctx.Attachment(filepath, filename string)` - 发送文件作为下载（`filename` 为空时使用 `filepath` 的文件名）
- `ctx.Stream(contentType string, reader io.Reader)` - 流式响应

**其他**：
- `ctx.Logger()` - 获取日志实例
- `ctx.Set(key string, value any)` - 在上下文中存储键值对
- `ctx.Get(key string) (any, bool)` - 从上下文中获取值
- `ctx.MustGet(key string) any` - 获取值（如果不存在则 panic）
- `ctx.GetString(key string) string` - 获取字符串值
- `ctx.GetInt(key string) int` - 获取整数值
- `ctx.GetBool(key string) bool` - 获取布尔值

### 路由

```go
app := ares.New()

// HTTP 方法
app.GET("/users", GetUsers)
app.POST("/users", CreateUser)
app.PUT("/users/{id}", UpdateUser)
app.DELETE("/users/{id}", DeleteUser)
app.PATCH("/users/{id}", PatchUser)

// URL 参数
app.GET("/profiles/{id}", func(ctx *ares.Context) error {
    return ctx.String(http.StatusOK, ctx.Param("id"))
})

// 路由组（带中间件）
api := app.Group("/api")
api.Use(authMiddleware)  // 对组内所有路由应用中间件
api.GET("/users", GetUsers)
api.POST("/users", CreateUser)

// 嵌套路由组
v1 := api.Group("/v1")
v1.GET("/status", GetStatus)

// 标准库处理器
app.MethodFunc(http.MethodGet, "/health", healthHandler)

// 静态文件
app.Static("/static", "./public")        // 提供目录服务
app.StaticFile("/favicon.ico", "./favicon.ico")  // 提供单个文件
```

全局中间件须在首条路由之前注册。以 `/` 结尾的路径精确匹配。多段路径可用 `/files/{path...}`，也支持 `/files/*` 配合 `ctx.Param("*")`。未显式注册 HEAD 时由 GET 处理。路径规范化遵循 ServeMux，冲突模式在注册时触发 panic。

从 Chi 迁移时，将原来的 `Get` 和 `Route` 调用改为 `MethodFunc` 和 `Group`。用 `Method` 注册指定方法的 http.Handler，用 `Handle` 匹配所有方法。正则约束移到中间件。框架不再暴露嵌入的路由器及 Chi 专属 API。

#### 路由组

路由组允许你使用公共前缀和中间件组织路由：

```go
// 创建带前缀的路由组
api := app.Group("/api")

// 为路由组添加中间件
api.Use(authMiddleware, loggingMiddleware)

// 该组中的所有路由都将具有 /api 前缀并应用中间件
api.GET("/users", GetUsers)       // -> /api/users
api.POST("/users", CreateUser)    // -> /api/users
api.GET("/users/{id}", GetUser)   // -> /api/users/{id}

// 嵌套路由组
v1 := api.Group("/v1")
v1.GET("/status", GetStatus)      // -> /api/v1/status

v2 := api.Group("/v2")
v2.GET("/status", GetStatusV2)    // -> /api/v2/status
```

#### Context 键值存储

在上下文中存储和检索值，以在中间件和处理器之间传递数据：

```go
// 设置值的中间件
func AuthMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // 认证用户...
        userID := 123

        // 存储在上下文中（需要在 Ares 处理器中包装以访问 Context）
        next.ServeHTTP(w, r)
    })
}

// 在处理器中
app.GET("/profile", func(ctx *ares.Context) error {
    // 存储值
    ctx.Set("user_id", 123)
    ctx.Set("username", "john")
    ctx.Set("is_admin", true)

    // 检索值
    userID := ctx.GetInt("user_id")           // 123
    username := ctx.GetString("username")     // "john"
    isAdmin := ctx.GetBool("is_admin")        // true

    // 使用类型断言的通用 Get
    if val, ok := ctx.Get("user_id"); ok {
        userID := val.(int)
        // ...
    }

    // MustGet 在键不存在时会 panic
    userID := ctx.MustGet("user_id").(int)

    return ctx.JSON(200, map[string]any{
        "user_id": userID,
        "username": username,
    })
})
```

### 中间件

Ares 提供两种类型的中间件：
- **核心中间件**：`github.com/xushuhui/ares/middleware` 中的基础中间件
- **扩展中间件**：`github.com/xushuhui/ares-contrib/middleware` 中的额外中间件

#### 日志中间件

记录 HTTP 请求的方法、路径、状态、持续时间等：

```go
import "github.com/xushuhui/ares/middleware/logger"

// 使用默认日志
app.Use(logger.New())

// 使用自定义日志
app.Use(logger.New(
    logger.WithLogger(app.Logger()),
    logger.WithSkipPaths([]string{"/health", "/metrics"}),
    logger.WithCustomFields(func(r *http.Request, status int, duration time.Duration) []any {
        return []any{"user_id", r.Header.Get("X-User-ID")}
    }),
))
```

**选项：**
- `WithLogger(logger)` - 设置自定义 slog 日志（默认：JSON 日志输出到 stdout）
- `WithSkipPaths(paths)` - 跳过特定路径的日志
- `WithCustomFields(func)` - 添加自定义字段到日志输出

#### 恢复中间件

从 panic 中恢复并返回 500 错误和 JSON 响应：

```go
import "github.com/xushuhui/ares/middleware/recovery"

// 使用默认日志
app.Use(recovery.New())

// 使用自定义选项
app.Use(recovery.New(
    recovery.WithLogger(app.Logger()),
    recovery.WithStackTrace(true),
    recovery.WithRecoveryHandler(func(w http.ResponseWriter, r *http.Request, err any) {
        // 自定义恢复逻辑
    }),
))
```

**选项：**
- `WithLogger(logger)` - 设置自定义 slog 日志（默认：JSON 日志输出到 stdout）
- `WithStackTrace(bool)` - 启用/禁用堆栈跟踪日志（默认：true）
- `WithRecoveryHandler(func)` - 自定义恢复处理器

当发生 panic 时：
- 按 `net/http` 约定对 `http.ErrAbortHandler` 原样重新 panic，不吞掉
- 记录错误和可选的堆栈跟踪
- 尚未写入响应时返回 `{"error":"Internal Server Error"}` 和 HTTP 500
- 防止服务器崩溃

#### 扩展中间件

有关 CORS、JWT、限流、Gzip 等额外中间件，请参阅 [ares-contrib 包](https://github.com/xushuhui/ares-contrib)：

```go
import (
    "github.com/xushuhui/ares-contrib/middleware/cors"
    "github.com/xushuhui/ares-contrib/middleware/jwt"
    "github.com/xushuhui/ares-contrib/middleware/ratelimiter"
    "github.com/xushuhui/ares-contrib/middleware/gzip"
    "github.com/xushuhui/ares-contrib/middleware/secure"
)

// CORS
app.Use(cors.New(
    cors.WithAllowedOrigins([]string{"https://example.com"}),
    cors.WithAllowedMethods([]string{"GET", "POST"}),
))

// JWT 认证
app.Use(jwt.New([]byte("secret-key"),
    jwt.WithSigningMethod(jwt.SigningMethodHS256),
))

// 限流
app.Use(ratelimiter.New(
    ratelimiter.WithRate(100),
    ratelimiter.WithBurst(200),
))

// Gzip 压缩
app.Use(gzip.New(
    gzip.WithLevel(5),
))

// 安全头
app.Use(secure.New(
    secure.WithXFrameOptions("DENY"),
    secure.WithHSTSMaxAge(31536000),
    secure.WithContentSecurityPolicy("default-src 'self'"),
))
```

### 服务器配置

使用函数选项模式自定义 HTTP 服务器超时：

```go
// 使用默认超时（30s 读取，30s 写入，60s 空闲，10s 关闭）
app.Run(":8080")

// 自定义单个超时
app.Run(":8080", ares.WithReadTimeout(15*time.Second))

// 多个自定义超时
app.Run(":8080",
    ares.WithReadTimeout(15*time.Second),
    ares.WithWriteTimeout(15*time.Second),
    ares.WithIdleTimeout(30*time.Second),
    ares.WithShutdownTimeout(5*time.Second),
)
```

**可用选项**：
- `WithReadHeaderTimeout(duration)` 请求头读取期限默认 5 秒。
- `WithMaxHeaderBytes(n)` 默认使用标准库的 1 MiB 请求头限制。
- `WithReadTimeout(duration)` - 读取整个请求的最大持续时间（默认：30s）
- `WithWriteTimeout(duration)` - 写入响应超时前的最大持续时间（默认：30s）
- `WithIdleTimeout(duration)` - 等待下一个请求的最大时间（默认：60s）
- `WithShutdownTimeout(duration)` - 优雅关闭的最大持续时间（默认：10s）


### 应用配置

Ares 支持函数选项模式进行应用配置：

```go
import (
    "log/slog"
    "os"

    "github.com/xushuhui/ares"
    "github.com/xushuhui/ares/middleware/logger"
    "github.com/xushuhui/ares/middleware/recovery"
)

// 使用默认日志创建
appDefault := ares.New()

// 使用自定义日志创建
customLogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelInfo,
}))
appCustom := ares.New(ares.WithLogger(customLogger))

// 配合自定义日志添加默认中间件
appWithDefaultMW := ares.New(ares.WithLogger(customLogger))
appWithDefaultMW.Use(
    logger.New(logger.WithLogger(appWithDefaultMW.Logger())),
    recovery.New(recovery.WithLogger(appWithDefaultMW.Logger())),
)
```

**可用选项**：
- `WithLogger(logger)` - 设置自定义 slog 日志
- `WithMaxBodyBytes(n)` 限制 Bind 读取的单个 JSON 请求体，默认 4 MiB。
- `WithMaxUploadBytes(n)` 限制 multipart/form-data 请求总量，默认 64 MiB，包含表单字段和分隔符。
- `WithMultipartMemory(n)` 设置文件内容转存临时文件的内存阈值，默认 32 MiB。

**工厂方法**：
- `ares.New(opts...)` - 创建不带中间件的新 Ares 实例
- `ares.Default(opts...)` - 创建带默认中间件（logger + recovery）的新 Ares 实例

`Default()` 方法自动添加：
- **Logger 中间件**：记录所有 HTTP 请求的方法、路径、状态、持续时间和 IP
- **Recovery 中间件**：从 panic 中恢复并返回 500 错误响应

`ares.Default(ares.WithLogger(log))` 让框架、访问日志和 panic 恢复共用同一个 slog 实例。

### 自定义日志

```go
import "log/slog"

logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelInfo,
}))

// 使用 WithLogger 选项
app := ares.New(ares.WithLogger(logger))
```

### 服务器接口

Ares 使用 `Server` 接口来实现服务器，允许灵活性和可测试性：

```go
type Server interface {
    Start(context.Context) error
    Stop(context.Context) error
}
```

框架提供了一个 HTTP 服务器实现（`httpServer`），由 `Run` 方法内部使用。您也可以创建自定义服务器实现：

```go
// 创建自定义 HTTP 服务器
server := ares.NewHTTPServer(":8080", app, app.Logger(),
    ares.WithReadTimeout(15*time.Second),
)

// 手动启动服务器
go func() {
    if err := server.Start(context.Background()); err != nil {
        log.Fatal(err)
    }
}()

// 使用上下文停止服务器
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
server.Stop(ctx)
```

**对于程序化控制**，直接使用 Server 接口：

```go
app := ares.New()

// 创建具有显式控制的服务器
server := ares.NewHTTPServer(":8080", app, app.Logger())

// 在 goroutine 中启动服务器
go func() {
    if err := server.Start(context.Background()); err != nil {
        log.Fatal(err)
    }
}()

// 从另一个 goroutine 或信号处理器停止服务器
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
server.Stop(ctx)
```

这种设计允许：
- **关注点分离**：Ares 处理路由，Server 处理生命周期
- **无循环引用**：清晰的依赖关系图
- **自定义服务器实现**：易于实现 HTTPS、HTTP/2、gRPC
- **更好的可测试性**：模拟服务器而不影响 Ares
- **显式控制**：清晰的服务器生命周期所有权


## 示例

- 完整中间件示例：[ares-contrib](https://github.com/xushuhui/ares-contrib) 中的 `examples/basic`
- 生产级分层应用模板：[ares-layout](https://github.com/xushuhui/ares-layout)

## 项目结构

```
ares/
├── ares.go                  # 框架核心、路由组与统一错误处理
├── router.go                # http.ServeMux 路由与中间件链
├── context.go               # 基于 sync.Pool 复用的请求上下文
├── limits.go                # JSON 请求体与 multipart 上传限制
├── server.go                # Server 接口与优雅关闭实现
├── errors/                  # 结构化 HTTP 错误定义
├── internal/
│   ├── contextkeys/         # 类型化 context key（HandlerError 传递）
│   └── responsewriter/      # 共享响应状态、字节数与已写入追踪
└── middleware/              # 零依赖核心中间件
    ├── logger/              # 访问日志（slog）
    └── recovery/            # Panic 恢复
```

**注意**：扩展中间件（CORS、JWT、限流等）现在在独立的 [ares-contrib](https://github.com/xushuhui/ares-contrib) 仓库中提供。

## 设计理念

1. **标准库优先**：优先使用标准库而非第三方依赖
2. **最小抽象**：不隐藏底层 HTTP 原语
3. **无魔法**：无反射、代码生成或隐藏行为
4. **开发者自由**：不强制技术选择（数据库、缓存等）
5. **简洁性**：保持 API 表面小而直观

## 性能

Ares 专为高性能设计：

**优化**：
- **Context 池**：使用 `sync.Pool` 重用 Context 对象，减少 GC 压力
- **零反射**：查询参数辅助函数使用直接类型转换，无反射开销
- **中间件**：全局和分组中间件链均只构建一次，供后续请求复用。
- **最小分配**：全程精心管理内存

运行 `go test -run '^$' -bench '^BenchmarkRouteParam$' -benchmem .` 测量本机的路由匹配和参数读取开销。

## 与其他框架的比较

| 特性 | Ares | Gin | Echo |
|---------|------|-----|------|
| 依赖 | 0 | 多个 | 多个 |
| 标准库 | ✓ | ✗ | ✗ |
| 日志 | slog | 自定义 | 自定义 |
| 路由器 | net/http | 自定义 | 自定义 |
| 学习曲线 | 低 | 低 | 低 |

## 许可证

MIT

## 贡献

欢迎贡献！请随时提交 Pull Request。

## 生态系统

Ares 生态系统包含额外的工具和资源，帮助您构建生产就绪的应用程序：

### 📦 [Ares Contrib](https://github.com/xushuhui/ares-contrib)

Ares 扩展中间件集合，提供生产就绪的中间件：

- **Request ID** - 基于标准库 `crypto/rand` 生成 UUID v4 的请求追踪
- **Secure Headers** - 安全头（CSP、HSTS、X-Frame-Options 等）
- **CORS** - 跨域资源共享，可配置选项
- **JWT** - 基于令牌的身份认证，支持自定义声明
- **Rate Limiter** - 基于 IP/密钥的令牌桶限流
- **GZIP** - 响应压缩，智能排除已压缩文件

**安装：**
```bash
go get github.com/xushuhui/ares-contrib
```

**使用：**
```go
import (
    "github.com/xushuhui/ares-contrib/middleware/cors"
    "github.com/xushuhui/ares-contrib/middleware/jwt"
    "github.com/xushuhui/ares-contrib/middleware/secure"
)

app.Use(secure.New())
app.Use(cors.New(
    cors.WithAllowedOrigins([]string{"https://example.com"}),
))
api := app.Group("/api", jwt.New([]byte("secret-key")))
```

[→ 查看文档](https://github.com/xushuhui/ares-contrib#readme)

### 🏗️ [Ares Layout](https://github.com/xushuhui/ares-layout)

生产级应用模板，展示构建 Ares 应用程序的最佳实践：

- **Clean Architecture** - 4 层架构（Server → Handler → Biz → Data）
- **类型安全的 SQL** - 使用 sqlc 实现编译时安全的数据库查询
- **配置管理** - 基于标准库 JSON 的配置（`config/config.json`）
- **CRUD 示例** - 完整的用户管理示例（MySQL）
- **Docker 支持** - 容器化 MySQL 开发环境

**特性：**
- ✅ Clean Architecture 模式（受 go-kratos 启发）
- ✅ 符合 HTTP 语义的 RESTful API
- ✅ 数据库集成（MySQL + sqlc）
- ✅ OpenAPI 3.0 JSON 文档（通过 `aresctl openapi` 生成 `openapi.json`）
- ✅ 生产就绪的错误处理和日志

**快速开始：**
```bash
git clone https://github.com/xushuhui/ares-layout.git myproject
cd myproject
docker-compose -f deploy/docker-compose.yml up -d
go run main.go
```

[→ 查看仓库](https://github.com/xushuhui/ares-layout#readme)

### 🛠️ [Aresctl](https://github.com/xushuhui/aresctl)

Ares 框架的零第三方依赖命令行开发工具（纯 Go 标准库实现）：

- **项目脚手架** - 基于 `ares-layout` 快速创建新项目（`aresctl new`）
- **代码生成** - 生成 Handler 和 CRUD 模板代码（`aresctl generate`）
- **OpenAPI JSON 生成** - 从路由定义和 API 结构体生成 `openapi.json`（`aresctl openapi`）
- **快速轻量** - 零第三方依赖

**安装：**
```bash
go install github.com/xushuhui/aresctl@latest
```

**使用：**
```bash
# 创建新项目
aresctl new myproject

# 生成 Handler 或 CRUD 模板
aresctl generate crud product

# 生成 OpenAPI 3.0 JSON 文档（openapi.json）
aresctl openapi

# 查看帮助
aresctl --help
```

**特性：**
- ✅ 基于 `ares-layout` 的项目脚手架
- ✅ Handler 和 CRUD 代码生成
- ✅ 自动生成 OpenAPI 3.0 JSON 规范（`openapi.json`）
- ✅ 路由、处理器、Schema 与标签分析

[→ 查看仓库](https://github.com/xushuhui/aresctl#readme)

### 其他资源

- **示例**：查看 [ares-contrib](https://github.com/xushuhui/ares-contrib) 中的 `examples/basic` 与 [ares-layout](https://github.com/xushuhui/ares-layout)
- **文档**：访问 [Wiki](https://github.com/xushuhui/ares/wiki) 获取详细文档
- **问题反馈**：在 [GitHub Issues](https://github.com/xushuhui/ares/issues) 上报告错误或请求功能

### 快速链接

| 资源 | 描述 | 链接 |
|----------|-------------|------|
| **核心框架** | 轻量级 Web 框架 | [github.com/xushuhui/ares](https://github.com/xushuhui/ares) |
| **扩展中间件** | 生产就绪的中间件 | [github.com/xushuhui/ares-contrib](https://github.com/xushuhui/ares-contrib) |
| **应用模板** | 项目结构模板 | [github.com/xushuhui/ares-layout](https://github.com/xushuhui/ares-layout) |
| **CLI 工具** | 开发工具 | [github.com/xushuhui/aresctl](https://github.com/xushuhui/aresctl) |
| **文档** | 官方文档 | [github.com/xushuhui/ares/wiki](https://github.com/xushuhui/ares/wiki) |

---

**由 Ares 社区用 ❤️ 构建**

## 多服务启动

```go
func run(router *ares.Ares, workers ...ares.Server) error {
    httpServer := ares.NewHTTPServer(":8080", router, router.Logger())
    return ares.NewApp(append([]ares.Server{httpServer}, workers...)...).Run()
}
```

`Run` 监听 SIGINT 和 SIGTERM，也可用 `Start(ctx)` 自行控制取消。各 Server 的 Start 应阻塞运行，启动期间也要响应取消，Stop 要支持并发和重复调用。任一服务意外退出时，App 会用独立的 10 秒上下文并发调用 Stop，等待所有服务返回。见 [Cron 和 Kafka 示例](https://github.com/xushuhui/ares-contrib/tree/master/examples/servers)。
