# AGENTS.md

This file provides guidance to Codex (Codex.ai/code) when working with code in this repository.

## Project Overview

Ares is a lightweight, high-performance Go web framework built on net/http.ServeMux. It emphasizes standard library usage, minimal dependencies, and clean API design.

**Key Design Principles:**
- Standard library first (uses slog, encoding/json, net/http)
- Zero third-party dependencies
- No reflection or code generation
- Minimal abstraction over HTTP primitives

## Commands

### Testing
```bash
# Run all tests
go test ./...

# Run tests with verbose output
go test -v ./...

# Run tests for specific package
go test ./middleware/logger
go test ./middleware/recovery

# Run specific test
go test -run TestContextJSON

# Run tests with coverage
go test -cover ./...

# Run a single test with timeout
go test -timeout 3s -run TestServerStartStop
```

### Building
```bash
# Build the project (library - no main package)
go build ./...

# Check for compilation errors
go build -o /dev/null ./...

# Verify code (vet checks for common mistakes)
go vet ./...
```

### Development
```bash
# Tidy dependencies
go mod tidy

# Verify dependencies
go mod verify

# Check that only the Ares module is present
go list -m all
```

## Architecture

### Core Components

**ares.go** - Framework core
- `Ares` uses a private `http.ServeMux` for routing
- `Handler` type: `func(*Context) error` - returns error for clean error handling
- Factory methods: `New()` (bare), `Default(opts...)` (shared logger + recovery middleware)
- Route registration: `GET()`, `POST()`, `PUT()`, `DELETE()`, `PATCH()`
- `wrapHandler()` converts Ares handlers to http.HandlerFunc, handles errors automatically
- `Group` support for route grouping with shared prefix and middleware

**context.go** - Enhanced request context
- `Context` wraps http.ResponseWriter and http.Request
- Uses `sync.Pool` for object reuse (performance optimization)
- Provides helper methods: `JSON()`, `Bind()`, `Param()`, `Query*()`, etc.
- Key-value storage: `Set()`, `Get()`, `MustGet()`, `GetString()`, `GetInt()`, `GetBool()`
- Tracks if response was written via an internal `internal/responsewriter.Writer` (also reachable through `Unwrap()`), the single source of truth for "has a response been sent"
- Static file serving: `Static()` for directories, `StaticFile()` for single files
- Streaming support: `Flush()` for SSE/streaming, `Unwrap()` to access underlying ResponseWriter (writes through it are still tracked)

**server.go** - Server lifecycle management
- `Server` interface: `Start(context.Context)`, `Stop(context.Context)`
- `httpServer` implements graceful shutdown with configurable timeouts
- `NewHTTPServer()` creates server with options (read/write/idle/shutdown timeouts); `Start(ctx)` also runs graceful shutdown itself if `ctx` is canceled (e.g. via `Run()`'s signal handling)
- Separation of concerns: Ares handles routing, Server handles lifecycle

**errors/error.go** - HTTP error helpers
- `Error` struct with `Code` and `Message` fields
- Helper functions: `BadRequest()`, `NotFound()`, `InternalError()`, `Forbidden()`, `Unauthorized()`
- Implements standard `error` interface
- Used for returning structured HTTP errors from handlers

### Middleware

Located in `middleware/` directory:

**logger/** - Request logging middleware
- Uses slog for structured logging
- Wraps ResponseWriter to capture status code and bytes written
- Configurable: skip paths, custom fields
- Logs: method, path, status, duration, bytes, IP
- Accesses handler errors from request context via typed key `contextkeys.HandlerError`

**recovery/** - Panic recovery middleware
- Re-panics `http.ErrAbortHandler` per the `net/http` contract
- Recovers from other panics to prevent server crashes
- Logs error with optional stack trace
- Returns JSON error response: `{"error":"Internal Server Error"}` when no response has been written yet
- Configurable: custom logger, enable/disable stack trace, custom recovery handler

**Extended middleware** (CORS, JWT, rate limiting, etc.) lives in separate `ares-contrib` repository.

### Handler Error Handling

Handlers return `error`. The framework automatically:
1. Logs the error with request details (path, method)
2. Fills in the `contextkeys.ErrorBox` the logger middleware installed on the request context (if the logger middleware is in use), so the logger can log the error even if other middleware between the logger and the handler wrapper substituted the request's context
3. If response not yet written, sends a JSON error response — `*errors.Error` errors use their `Code`/`Message`; any other error gets a generic `500 Internal Server Error` body so internal details never reach the client (the full error is still logged server-side)
4. Allows clean error propagation without manual error handling in each handler

### Context Pooling

`Context` objects are pooled using `sync.Pool`:
- `NewContext()` gets from pool
- `release()` returns to pool after request completes
- `release()` clears store entries for reuse; if store grows beyond `maxPooledStoreEntries`, it is dropped to avoid retaining oversized maps
- Reduces GC pressure and allocations

### Route Groups

Groups allow organizing routes with common prefix and middleware:
- Created via `app.Group("/prefix")`
- Support nested groups: `api.Group("/v1")`
- Middleware applied in order, wrapping the handler
- `handle()` method constructs full path and applies group middleware chain
- Middleware applied in reverse order (LIFO) when wrapping handlers

### Context Keys

- `contextkeys.HandlerError` (in `internal/contextkeys`): key for the `*contextkeys.ErrorBox` installed by the logger middleware and filled in by the framework

## Testing Patterns

Tests use `net/http/httptest` for HTTP testing:
- `httptest.NewRequest()` creates test requests
- `httptest.NewRecorder()` captures responses
- Test both success and error cases
- Test middleware behavior (logging, recovery, custom middleware)
- Test context pooling and reuse

Example test pattern:
```go
app := New()
app.GET("/test", func(ctx *Context) error {
    return ctx.JSON(200, map[string]string{"status": "ok"})
})

req := httptest.NewRequest("GET", "/test", nil)
rr := httptest.NewRecorder()
app.ServeHTTP(rr, req)

// Assert status code, body, etc.
```

## Important Implementation Details

1. **Context lifecycle**: Always call `ctx.release()` after handler completes to return to pool
2. **Error handling**: Handler errors are logged and auto-responded if response not written; the response body never contains a plain error's raw message, only `*errors.Error`'s `Message`
3. **Middleware order**: Applied in reverse order when wrapping handlers (LIFO)
4. **Response tracking**: `internal/responsewriter.Writer` is the single source of truth for "has a response been written", including writes made through `Unwrap()`
5. **Routing**: Use `Request.PathValue` for route parameters. Global middleware wraps the mux once and group middleware wraps each registered handler.
6. **Graceful shutdown**: `Run()` cancels a context on SIGINT/SIGTERM; `Server.Start(ctx)` honors that cancellation and runs the graceful shutdown itself
7. **Context keys**: Uses typed key values for context keys to avoid collisions (e.g., `contextkeys.HandlerError`)
8. **Error propagation**: A single `contextkeys.ErrorBox`, installed by the logger middleware and filled in by the framework, is the only channel handler errors travel through to reach middleware

## Related Repositories

- **ares-home**: Cross-repo workspace entry, shared Go/architecture docs, and read-only checks
- **ares-contrib**: Extended middleware (CORS, JWT, requestid, rate limiting, gzip, secure headers)
- **ares-layout**: Production 4-layer application template (MySQL + sqlc, JSON config, OpenAPI JSON)
- **aresctl**: Zero-dependency CLI tool (`new`, `generate`, `openapi` -> `openapi.json`)
- Middleware references in README point to `github.com/xushuhui/ares-contrib/middleware/*`
