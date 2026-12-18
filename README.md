# Ares

[中文文档](README.zh.md)

A lightweight, zero-dependency Go web framework built on `net/http`.

## Features

- **Lightweight**: Go 1.27.0 or later, standard library only
- **Standard Library First**: Uses Go's standard library (slog, encoding/json)
- **Simple API**: Clean and intuitive handler signature
- **Routing**: HTTP method matching and named parameters with `http.ServeMux`
- [Server and App](#server-and-app) coordinate HTTP, scheduled jobs and consumers
- **Middleware**: Logger and Recovery middleware included
- **Rich Ecosystem**: Extended middleware and application templates available

## Installation

```bash
go get github.com/xushuhui/ares
```

## Quick Start

### Simple Usage

```go
package main

import (
    "net/http"
    "github.com/xushuhui/ares"
)

func main() {
    // Create app with default middleware (logger + recovery)
    app := ares.Default()

    // Define routes
    app.GET("/hello", func(ctx *ares.Context) error {
        return ctx.JSON(http.StatusOK, map[string]string{
            "message": "Hello, World!",
        })
    })

    // Start server
    app.Run(":8080")
}
```

### Manual Configuration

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
    // Create app with custom logger
    customLogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
        Level: slog.LevelInfo,
    }))
    app := ares.New(ares.WithLogger(customLogger))

    // Add middleware manually for full control
    app.Use(logger.New(logger.WithLogger(app.Logger())))
    app.Use(recovery.New(recovery.WithLogger(app.Logger())))

    // Define routes
    app.GET("/hello", func(ctx *ares.Context) error {
        return ctx.JSON(http.StatusOK, map[string]string{
            "message": "Hello, World!",
        })
    })

    // Start server
    app.Run(":8080")
}
```

## Core Concepts

### Handler Signature

Ares uses a simple handler signature that returns an error for better error handling:

```go
func MyHandler(ctx *ares.Context) error {
    // Access request data
    id := ctx.Param("id")
    query := ctx.Query("q")

    // Bind JSON request body
    var req MyRequest
    if err := ctx.Bind(&req); err != nil {
        return err  // Error will be logged and handled automatically
    }

    // Send JSON response
    return ctx.JSON(200, map[string]any{
        "id":   id,
        "data": data,
    })
}
```

**Error Handling**: If a handler returns an error:
- The error is automatically logged with request details
- Before response commit, invalid JSON from Bind maps to 400, body limit errors to 413 and other ordinary errors to a generic 500.
- This allows for clean error propagation without manual error handling in each handler

**Query Parameter Examples**:

```go
// Simple query: /search?keyword=go&page=1&enabled=true
func Search(ctx *ares.Context) error {
    keyword := ctx.Query("keyword")                    // "go"
    page := ctx.QueryInt("page", 1)                    // 1
    enabled := ctx.QueryBool("enabled", false)         // true
    price := ctx.QueryFloat("price", 0.0)              // 0.0

    // Use the values...
}

// Form data
func Login(ctx *ares.Context) error {
    if err := ctx.Request.ParseForm(); err != nil {
        return errors.BadRequest("invalid form")
    }
    return authenticate(ctx.Request.PostForm.Get("username"), ctx.Request.PostForm.Get("password"))
}

// File upload
func Upload(ctx *ares.Context) error {
    file, err := ctx.FormFile("file")
    if err != nil {
        return err
    }
    return ctx.SaveUploadedFile(file, "./uploads/"+file.Filename)
}
```

### Context Methods

**Request**:
- `ctx.Param(key string)` - Get URL parameter
- `ctx.Query(key string)` - Get query parameter
- `ctx.QueryDefault(key, default string)` - Get query with default value
- `ctx.QueryInt(key string, default int)` - Get query as int
- `ctx.QueryBool(key string, default bool)` - Get query as bool
- `ctx.QueryFloat(key string, default float64)` - Get query as float64
- `ctx.Bind(v any)` - Decode JSON request body
- `ctx.Cookie(name string)` - Get cookie
- `ctx.GetHeader(key string)` - Get request header
- `ctx.FormFile(name string)` - Get uploaded file
- `ctx.SaveUploadedFile(file, dst string)` - Save uploaded file
- `ctx.MultipartForm()` - Get multipart form data

**Response**:
- `ctx.JSON(code int, v any)` - Send JSON response
- `ctx.String(code int, s string)` - Send plain text response
- `ctx.Status(code int)` - Send status code only
- `ctx.SetCookie(cookie *http.Cookie)` - Set cookie
- `ctx.SetHeader(key, value string)` - Set response header
- `ctx.Redirect(code int, url string)` - Redirect to URL
- `ctx.File(filepath string)` - Send file
- `ctx.Attachment(filepath, filename string)` - Send file as download (empty `filename` uses base name of `filepath`)
- `ctx.Stream(contentType string, reader io.Reader)` - Stream response

**Other**:
- `ctx.Logger()` - Get logger instance
- `ctx.Set(key string, value any)` - Store a key-value pair in context
- `ctx.Get(key string) (any, bool)` - Retrieve a value from context
- `ctx.MustGet(key string) any` - Retrieve a value (panics if not found)
- `ctx.GetString(key string) string` - Retrieve a string value
- `ctx.GetInt(key string) int` - Retrieve an int value
- `ctx.GetBool(key string) bool` - Retrieve a bool value

### Routing

```go
app := ares.New()

// HTTP methods
app.GET("/users", GetUsers)
app.POST("/users", CreateUser)
app.PUT("/users/{id}", UpdateUser)
app.DELETE("/users/{id}", DeleteUser)
app.PATCH("/users/{id}", PatchUser)

// URL parameters
app.GET("/profiles/{id}", func(ctx *ares.Context) error {
    return ctx.String(http.StatusOK, ctx.Param("id"))
})

// Route groups with middleware
api := app.Group("/api")
api.Use(authMiddleware)  // Apply middleware to all routes in group
api.GET("/users", GetUsers)
api.POST("/users", CreateUser)

// Nested groups
v1 := api.Group("/v1")
v1.GET("/status", GetStatus)

// Standard library handlers
app.MethodFunc(http.MethodGet, "/health", healthHandler)

// Static files
app.Static("/static", "./public")        // Serve directory
app.StaticFile("/favicon.ico", "./favicon.ico")  // Serve single file
```

Register global middleware before the first route. Paths ending in `/` match exactly. Use `/files/{path...}` for a subtree or `/files/*` with `ctx.Param("*")`. GET also serves HEAD unless an explicit HEAD route exists. ServeMux canonicalizes paths and panics on conflicting patterns.

Ares keeps its `http.ServeMux` private. Register an `http.HandlerFunc` with `MethodFunc`, an `http.Handler` with `Method`, or a handler for all methods with `Handle`. Use `Group` for shared prefixes and middleware to validate path parameters.

#### Route Groups

Route groups allow you to organize routes with common prefixes and middleware:

```go
// Create a group with prefix
api := app.Group("/api")

// Add middleware to the group
api.Use(authMiddleware, loggingMiddleware)

// All routes in this group will have /api prefix and middleware applied
api.GET("/users", GetUsers)       // -> /api/users
api.POST("/users", CreateUser)    // -> /api/users
api.GET("/users/{id}", GetUser)   // -> /api/users/{id}

// Nested groups
v1 := api.Group("/v1")
v1.GET("/status", GetStatus)      // -> /api/v1/status

v2 := api.Group("/v2")
v2.GET("/status", GetStatusV2)    // -> /api/v2/status
```

#### Context Key-Value Storage

Store and retrieve values in the context to pass data between middleware and handlers:

```go
// Middleware that sets a value
func AuthMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // Authenticate user...
        userID := 123

        // Store in context (need to wrap in Ares handler to access Context)
        next.ServeHTTP(w, r)
    })
}

// In your handler
app.GET("/profile", func(ctx *ares.Context) error {
    // Store values
    ctx.Set("user_id", 123)
    ctx.Set("username", "john")
    ctx.Set("is_admin", true)

    // Retrieve values
    userID := ctx.GetInt("user_id")           // 123
    username := ctx.GetString("username")     // "john"
    isAdmin := ctx.GetBool("is_admin")        // true

    // Generic Get with type assertion
    if val, ok := ctx.Get("user_id"); ok {
        userID := val.(int)
        // ...
    }

    // MustGet panics if key doesn't exist
    userID := ctx.MustGet("user_id").(int)

    return ctx.JSON(200, map[string]any{
        "user_id": userID,
        "username": username,
    })
})
```

### Middleware

Ares provides two types of middleware:
- **Core Middleware**: Essential middleware in `github.com/xushuhui/ares/middleware`
- **Extended Middleware**: Additional middleware in `github.com/xushuhui/ares-contrib/middleware`

#### Logger Middleware

Logs HTTP requests with method, path, status, duration, and more:

```go
import "github.com/xushuhui/ares/middleware/logger"

// Use default logger
app.Use(logger.New())

// With custom logger
app.Use(logger.New(
    logger.WithLogger(app.Logger()),
    logger.WithSkipPaths([]string{"/health", "/metrics"}),
    logger.WithCustomFields(func(r *http.Request, status int, duration time.Duration) []any {
        return []any{"user_id", r.Header.Get("X-User-ID")}
    }),
))
```

**Options:**
- `WithLogger(logger)` - Set custom slog logger (default: JSON logger to stdout)
- `WithSkipPaths(paths)` - Skip logging for specific paths
- `WithCustomFields(func)` - Add custom fields to log output

#### Recovery Middleware

Recovers from panics and returns a 500 error with JSON response:

```go
import "github.com/xushuhui/ares/middleware/recovery"

// Use default logger
app.Use(recovery.New())

// With custom options
app.Use(recovery.New(
    recovery.WithLogger(app.Logger()),
    recovery.WithStackTrace(true),
    recovery.WithRecoveryHandler(func(w http.ResponseWriter, r *http.Request, err any) {
        // Custom recovery logic
    }),
))
```

**Options:**
- `WithLogger(logger)` - Set custom slog logger (default: JSON logger to stdout)
- `WithStackTrace(bool)` - Enable/disable stack trace logging (default: true)
- `WithRecoveryHandler(func)` - Custom recovery handler

When a panic occurs:
- Re-panics `http.ErrAbortHandler` untouched per the `net/http` contract
- Logs the error with optional stack trace
- Returns `{"error":"Internal Server Error"}` with HTTP 500 (when no response has been written yet)
- Prevents the server from crashing

#### Extended Middleware

For additional middleware like CORS, JWT, Rate Limiting, Gzip, etc., see the [ares-contrib package](https://github.com/xushuhui/ares-contrib):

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

// JWT Authentication
app.Use(jwt.New([]byte("secret-key"),
    jwt.WithSigningMethod(jwt.SigningMethodHS256),
))

// Rate Limiting
app.Use(ratelimiter.New(
    ratelimiter.WithRate(100),
    ratelimiter.WithBurst(200),
))

// Gzip Compression
app.Use(gzip.New(
    gzip.WithLevel(5),
))

// Secure Headers
app.Use(secure.New(
    secure.WithXFrameOptions("DENY"),
    secure.WithHSTSMaxAge(31536000),
    secure.WithContentSecurityPolicy("default-src 'self'"),
))
```

### Server Configuration

Customize HTTP server timeouts using the functional options pattern:

```go
// Use default timeouts (30s read, 30s write, 60s idle, 10s shutdown)
app.Run(":8080")

// Custom single timeout
app.Run(":8080", ares.WithReadTimeout(15*time.Second))

// Multiple custom timeouts
app.Run(":8080",
    ares.WithReadTimeout(15*time.Second),
    ares.WithWriteTimeout(15*time.Second),
    ares.WithIdleTimeout(30*time.Second),
    ares.WithShutdownTimeout(5*time.Second),
)
```

**Available options**:
- `WithReadHeaderTimeout(duration)` sets the header deadline (5 seconds by default).
- `WithMaxHeaderBytes(n)` sets the header limit (1 MiB by default).
- `WithReadTimeout(duration)` - Maximum duration for reading the entire request (default: 30s)
- `WithWriteTimeout(duration)` - Maximum duration before timing out writes of the response (default: 30s)
- `WithIdleTimeout(duration)` - Maximum amount of time to wait for the next request (default: 60s)
- `WithShutdownTimeout(duration)` - Maximum duration for graceful shutdown (default: 10s)


### Application Configuration

Ares supports functional options pattern for application configuration:

```go
import (
    "log/slog"
    "os"

    "github.com/xushuhui/ares"
    "github.com/xushuhui/ares/middleware/logger"
    "github.com/xushuhui/ares/middleware/recovery"
)

// Create with default logger
appDefault := ares.New()

// Create with custom logger
customLogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelInfo,
}))
appCustom := ares.New(ares.WithLogger(customLogger))

// Add default middleware with custom logger
appWithDefaultMW := ares.New(ares.WithLogger(customLogger))
appWithDefaultMW.Use(
    logger.New(logger.WithLogger(appWithDefaultMW.Logger())),
    recovery.New(recovery.WithLogger(appWithDefaultMW.Logger())),
)
```

**Available options**:
- `WithLogger(logger)` - Set custom slog logger
- `WithMaxBodyBytes(n)` limits a single JSON body read by Bind to 4 MiB by default.
- `WithMaxUploadBytes(n)` limits multipart/form-data requests to 64 MiB by default, including fields and boundaries.
- `WithMultipartMemory(n)` sets the memory threshold for file data before spilling to disk, default 32 MiB.

**Factory Methods**:
- `ares.New(opts...)` - Create a new Ares instance without middleware
- `ares.Default(opts...)` - Create a new Ares instance with default middleware (logger + recovery)

The `Default()` method automatically adds:
- **Logger middleware**: Logs all HTTP requests with method, path, status, duration, and IP
- **Recovery middleware**: Recovers from panics and returns a 500 error response

Use `ares.Default(ares.WithLogger(log))` to share a single slog logger across handlers, access logs and panic recovery.

### Custom Logger

```go
import "log/slog"

logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: slog.LevelInfo,
}))

// Use WithLogger option
app := ares.New(ares.WithLogger(logger))
```

### Server and App

For HTTP alone, call `router.Run(":8080")`. To run HTTP, scheduled jobs or message consumers together, pass each service to `ares.NewApp` as an `ares.Server`. A worker-only process can omit HTTP entirely.

| Type | Responsibility |
| --- | --- |
| `*ares.Ares` | Implements `http.Handler` for routing and HTTP middleware |
| `ares.Server` | Owns one service’s lifecycle. `ares.NewHTTPServer` wraps a router as an HTTP server |
| `*ares.App` | Starts services concurrently in one process, handles signals, coordinates shutdown and collects errors |

#### Server interface

```go
type Server interface {
    Start(context.Context) error
    Stop(context.Context) error
}
```

- `Start` blocks until the service exits and observes cancellation even during startup. If it launches a goroutine and returns `nil` before cancellation, App reports an unexpected exit.
- `Stop` must tolerate repeated calls and run concurrently with `Start`. Stop accepting new work and drain in-flight work. Even if `Stop` returns early, `Start` should wait for cleanup to finish.
- The interface uses the standard library’s `context.Context`. HTTP handlers use `*ares.Context`, while jobs and consumers keep their own handler signatures.

#### Running multiple servers

Save this example as `main.go` and run `go run .`. Visit `http://127.0.0.1:8080/ping` for a JSON response. The terminal prints a heartbeat every second. Press Ctrl+C to stop both servers.

```go
package main

import (
	"context"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/xushuhui/ares"
)

type heartbeat struct {
	stop chan struct{}
	once sync.Once
}

var _ ares.Server = (*heartbeat)(nil)

func (h *heartbeat) Start(ctx context.Context) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-h.stop:
			return nil
		case <-ticker.C:
			log.Print("heartbeat")
		}
	}
}

func (h *heartbeat) Stop(context.Context) error {
	h.once.Do(func() { close(h.stop) })
	return nil
}

func main() {
	router := ares.New()
	router.GET("/ping", func(c *ares.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	httpServer := ares.NewHTTPServer("127.0.0.1:8080", router, router.Logger())
	worker := &heartbeat{stop: make(chan struct{})}
	app := ares.NewApp(httpServer, worker)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
```

The heartbeat instance is single-use. Create a fresh instance for another run. For cron expressions or Kafka consumer groups, see the [Cron and Kafka example](https://github.com/xushuhui/ares-contrib/tree/master/examples/servers).

#### Shutdown and errors

1. `app.Run()` handles SIGINT and SIGTERM. If the caller owns signal handling, use the blocking `app.Start(ctx)` and cancel `ctx` to request shutdown.
2. On a shutdown request or any server exit, App cancels the shared run context and calls every server’s `Stop` concurrently with a fresh 10-second context. Services in one App stop together. Use separate processes for fault isolation.
3. Call `app.Stop(ctx)` from another goroutine to request shutdown. Its deadline only limits that caller’s wait. App waits for every `Start` and `Stop` to return and combines errors with `errors.Join`. A service that ignores cancellation can delay shutdown beyond 10 seconds. Close shared resources such as database pools after `Run` or `Start` returns.

## Examples

- Complete middleware example: `examples/basic` in [ares-contrib](https://github.com/xushuhui/ares-contrib)
- Production layered API template: [ares-layout](https://github.com/xushuhui/ares-layout)

## Project Structure

```
ares/
├── ares.go                  # Framework core, route groups, error wrapping
├── router.go                # http.ServeMux routing and middleware chaining
├── context.go               # Pooled request/response Context helpers
├── limits.go                # Body and multipart upload limits
├── app.go                   # App lifecycle and shutdown coordination
├── server.go                # Server interface and graceful HTTP shutdown
├── errors/                  # Structured HTTP error helpers
├── internal/
│   ├── contextkeys/         # Typed context keys (HandlerError box)
│   └── responsewriter/      # Shared response status/bytes/written tracking
└── middleware/              # Core zero-dependency middleware
    ├── logger/              # Request logging (slog)
    └── recovery/            # Panic recovery
```

**Note**: Extended middleware (CORS, JWT, Rate Limiting, etc.) is now available in the separate [ares-contrib](https://github.com/xushuhui/ares-contrib) repository.

## Design Philosophy

1. **Standard Library First**: Prefer standard library over third-party dependencies
2. **Minimal Abstraction**: Don't hide the underlying HTTP primitives
3. **No Magic**: No reflection, code generation, or hidden behavior
4. **Developer Freedom**: Don't force technology choices (databases, caching, etc.)
5. **Simplicity**: Keep the API surface small and intuitive

## Performance

Ares is designed for high performance:

**Optimizations**:
- **Context Pool**: Uses `sync.Pool` to reuse Context objects, reducing GC pressure
- **Zero Reflection**: Query parameter helpers use direct type conversion, no reflection overhead
- **Middleware**: Global and group chains are built once and reused across requests.
- **Minimal Allocations**: Careful memory management throughout

Run `go test -run '^$' -bench '^BenchmarkRouteParam$' -benchmem .` to measure route matching and parameter access on your machine.

## Comparison with Other Frameworks

| Feature | Ares | Gin | Echo |
|---------|------|-----|------|
| Dependencies | 0 | Many | Many |
| Standard Library | ✓ | ✗ | ✗ |
| Logger | slog | custom | custom |
| Router | net/http | custom | custom |
| Learning Curve | Low | Low | Low |

## License

MIT

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

## Ecosystem

The Ares ecosystem includes additional tools and resources to help you build production-ready applications:

### 📦 [Ares Contrib](https://github.com/xushuhui/ares-contrib)

Extended middleware collection for Ares providing production-ready middleware:

- **Request ID** - Unique request tracking with stdlib `crypto/rand` UUID v4 generation
- **Secure Headers** - Security headers (CSP, HSTS, X-Frame-Options, etc.)
- **CORS** - Cross-Origin Resource Sharing with configurable options
- **JWT** - Token-based authentication with custom claims support
- **Rate Limiter** - Token bucket rate limiting per IP/key
- **GZIP** - Response compression with intelligent exclusions

**Installation:**
```bash
go get github.com/xushuhui/ares-contrib
```

**Usage:**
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

[→ View Documentation](https://github.com/xushuhui/ares-contrib#readme)

### 🏗️ [Ares Layout](https://github.com/xushuhui/ares-layout)

Production-ready application template demonstrating best practices for structuring Ares applications:

- **Clean Architecture** - 4-layer architecture (Server → Handler → Biz → Data)
- **Type-Safe SQL** - Using sqlc for compile-time safe database queries
- **Configuration Management** - Standard library JSON configuration (`config/config.json`)
- **Example CRUD** - Complete user management with MySQL
- **Docker Support** - Containerized MySQL development environment

**Features:**
- ✅ Clean Architecture pattern (inspired by go-kratos)
- ✅ RESTful API with proper HTTP semantics
- ✅ Database integration (MySQL + sqlc)
- ✅ OpenAPI 3.0 JSON documentation (`openapi.json` via `aresctl openapi`)
- ✅ Production-ready error handling and logging

**Quick Start:**
```bash
git clone https://github.com/xushuhui/ares-layout.git myproject
cd myproject
docker-compose -f deploy/docker-compose.yml up -d
go run main.go
```

[→ View Repository](https://github.com/xushuhui/ares-layout#readme)

### 🛠️ [Aresctl](https://github.com/xushuhui/aresctl)

Zero-dependency CLI tool for Ares framework development (Go standard library only):

- **Project Scaffolding** - Initialize new projects from `ares-layout` (`aresctl new`)
- **Code Generation** - Generate handler and CRUD boilerplate (`aresctl generate`)
- **OpenAPI JSON Generation** - Generate `openapi.json` from route definitions and API structs (`aresctl openapi`)
- **Fast & Lightweight** - Zero third-party dependencies

**Installation:**
```bash
go install github.com/xushuhui/aresctl@latest
```

**Usage:**
```bash
# Create a new project
aresctl new myproject

# Generate handler or CRUD boilerplate
aresctl generate crud product

# Generate OpenAPI 3.0 JSON documentation (openapi.json)
aresctl openapi

# View help
aresctl --help
```

**Features:**
- ✅ Project scaffolding from `ares-layout`
- ✅ Handler and CRUD boilerplate generation
- ✅ Automatic OpenAPI 3.0 JSON spec generation (`openapi.json`)
- ✅ Route, handler, schema, and tag analysis

[→ View Repository](https://github.com/xushuhui/aresctl#readme)

### Additional Resources

- **Examples**: See `examples/basic` in [ares-contrib](https://github.com/xushuhui/ares-contrib) and [ares-layout](https://github.com/xushuhui/ares-layout)
- **Documentation**: Visit the [Wiki](https://github.com/xushuhui/ares/wiki) for detailed documentation
- **Issues**: Report bugs or request features on [GitHub Issues](https://github.com/xushuhui/ares/issues)

### Quick Links

| Resource | Description | Link |
|----------|-------------|------|
| **Core Framework** | Lightweight web framework | [github.com/xushuhui/ares](https://github.com/xushuhui/ares) |
| **Extended Middleware** | Production-ready middleware | [github.com/xushuhui/ares-contrib](https://github.com/xushuhui/ares-contrib) |
| **Application Template** | Project structure template | [github.com/xushuhui/ares-layout](https://github.com/xushuhui/ares-layout) |
| **CLI Tool** | Development tools | [github.com/xushuhui/aresctl](https://github.com/xushuhui/aresctl) |
| **Documentation** | Official documentation | [github.com/xushuhui/ares/wiki](https://github.com/xushuhui/ares/wiki) |

---

**Built with ❤️ by the Ares community**
