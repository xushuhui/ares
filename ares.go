package ares

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	aresErrors "github.com/xushuhui/ares/errors"
	"github.com/xushuhui/ares/internal/contextkeys"
	"github.com/xushuhui/ares/middleware/logger"
	"github.com/xushuhui/ares/middleware/recovery"
)

// Handler defines the handler function signature
type Handler func(*Context) error

// AresOption defines a function that configures Ares instance
type AresOption func(*Ares)

// ServerOptions defines HTTP server configuration
type ServerOptions struct {
	ReadHeaderTimeout time.Duration
	MaxHeaderBytes    int
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

// Option defines a function that configures ServerOptions
type Option func(*ServerOptions)

// WithReadHeaderTimeout sets the deadline for reading HTTP headers.
func WithReadHeaderTimeout(d time.Duration) Option {
	return func(o *ServerOptions) { o.ReadHeaderTimeout = d }
}

// WithMaxHeaderBytes sets the maximum request header size.
func WithMaxHeaderBytes(n int) Option {
	return func(o *ServerOptions) { o.MaxHeaderBytes = n }
}

// WithReadTimeout sets the read timeout
func WithReadTimeout(d time.Duration) Option {
	return func(o *ServerOptions) {
		o.ReadTimeout = d
	}
}

// WithWriteTimeout sets the write timeout
func WithWriteTimeout(d time.Duration) Option {
	return func(o *ServerOptions) {
		o.WriteTimeout = d
	}
}

// WithIdleTimeout sets the idle timeout
func WithIdleTimeout(d time.Duration) Option {
	return func(o *ServerOptions) {
		o.IdleTimeout = d
	}
}

// WithShutdownTimeout sets the graceful shutdown timeout
func WithShutdownTimeout(d time.Duration) Option {
	return func(o *ServerOptions) {
		o.ShutdownTimeout = d
	}
}

// defaultServerOptions returns default server configuration
func defaultServerOptions() ServerOptions {
	return ServerOptions{
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    http.DefaultMaxHeaderBytes,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ShutdownTimeout:   10 * time.Second,
	}
}

// resolveServerOptions applies opts on top of the defaults, in one place, so
// callers that need the resolved ServerOptions (Run) and callers that just
// want a Server (NewHTTPServer) don't each parse the same opts slice.
func resolveServerOptions(opts ...Option) ServerOptions {
	o := defaultServerOptions()
	for _, fn := range opts {
		fn(&o)
	}
	return o
}

// Ares is the main framework instance
type Ares struct {
	limits      requestLimits
	mux         *http.ServeMux
	middlewares []func(http.Handler) http.Handler
	initHandler sync.Once
	handler     http.Handler
	logger      *slog.Logger
}

// Group represents a route group with common prefix and middleware
type Group struct {
	ares        *Ares
	prefix      string
	middlewares []func(http.Handler) http.Handler
}

// WithLogger sets a custom logger for Ares
func WithLogger(logger *slog.Logger) AresOption {
	return func(a *Ares) {
		if logger != nil {
			a.logger = logger
		}
	}
}

// New creates a new Ares instance with optional configuration
func New(opts ...AresOption) *Ares {
	a := &Ares{
		mux:    http.NewServeMux(),
		limits: defaultLimits(),
		logger: slog.New(slog.NewJSONHandler(os.Stdout, nil)),
	}

	// Apply options
	for _, opt := range opts {
		opt(a)
	}

	return a
}

// Default creates a new Ares instance with default middleware (logger and recovery)
func Default(opts ...AresOption) *Ares {
	a := New(opts...)
	a.Use(logger.New(logger.WithLogger(a.logger)), recovery.New(recovery.WithLogger(a.logger)))
	return a
}

// Logger returns the logger instance
func (a *Ares) Logger() *slog.Logger {
	return a.logger
}

// wrapHandler converts HandlerFunc to http.HandlerFunc
func (a *Ares) wrapHandler(h Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := newContext(w, r, a.logger, a.limits)
		defer ctx.release() // Return to pool after use

		if err := h(ctx); err != nil {
			// Record the error for the logger middleware, which runs as a plain
			// http.Handler and never sees *ares.Context. The logger installs a
			// contextkeys.ErrorBox on the request context before calling next;
			// fill it in if present. See ErrorBox's doc comment for why a box
			// (rather than a value set via "*r = ...") is required.
			if box, ok := r.Context().Value(contextkeys.HandlerError).(*contextkeys.ErrorBox); ok {
				box.Err = err
			}

			a.logger.Error("handler error",
				"error", err,
				"path", r.URL.Path,
				"method", r.Method,
			)

			if !ctx.isWritten() {
				code := http.StatusInternalServerError
				// Default to a generic message: err.Error() may contain internal
				// details (DSNs, file paths, ...) that must not reach the client.
				// Handlers that want a specific status/message use *errors.Error.
				msg := "Internal Server Error"
				var httpErr *aresErrors.Error
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					code = http.StatusRequestEntityTooLarge
					msg = http.StatusText(code)
				} else if errors.As(err, &httpErr) {
					code = httpErr.Code
					msg = httpErr.Message
				}
				_ = ctx.JSON(code, map[string]string{"error": msg})
			}
		}
	}
}

// GET registers a GET route
func (a *Ares) GET(pattern string, h Handler) {
	a.Method(http.MethodGet, pattern, a.wrapHandler(h))
}

// POST registers a POST route
func (a *Ares) POST(pattern string, h Handler) {
	a.Method(http.MethodPost, pattern, a.wrapHandler(h))
}

// PUT registers a PUT route
func (a *Ares) PUT(pattern string, h Handler) {
	a.Method(http.MethodPut, pattern, a.wrapHandler(h))
}

// DELETE registers a DELETE route
func (a *Ares) DELETE(pattern string, h Handler) {
	a.Method(http.MethodDelete, pattern, a.wrapHandler(h))
}

// PATCH registers a PATCH route
func (a *Ares) PATCH(pattern string, h Handler) {
	a.Method(http.MethodPatch, pattern, a.wrapHandler(h))
}

// Static serves files from the given file system root
// Example: app.Static("/static", "./public")
func (a *Ares) Static(pattern string, root string) {
	prefix := strings.TrimSuffix(pattern, "/")
	a.Method(http.MethodGet, prefix+"/*", http.StripPrefix(prefix, http.FileServer(http.Dir(root))))
}

// StaticFile serves a single file
// Example: app.StaticFile("/favicon.ico", "./favicon.ico")
func (a *Ares) StaticFile(pattern string, filepath string) {
	a.MethodFunc(http.MethodGet, pattern, func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath)
	})
}

// Group creates a new router group with the given path prefix
// Example: api := app.Group("/api/v1")
func (a *Ares) Group(pattern string, middlewares ...func(http.Handler) http.Handler) *Group {
	groupMiddlewares := append([]func(http.Handler) http.Handler(nil), middlewares...)
	return &Group{
		ares:        a,
		prefix:      pattern,
		middlewares: groupMiddlewares,
	}
}

// Run starts the HTTP server with graceful shutdown
// Accepts optional configuration functions
func (a *Ares) Run(addr string, opts ...Option) error {
	opt := resolveServerOptions(opts...)
	server := newHTTPServer(addr, a, a.logger, opt)

	// Turn SIGINT/SIGTERM into ctx cancellation; Start honors ctx and runs the
	// graceful shutdown itself, using opt.ShutdownTimeout as its deadline.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return server.Start(ctx)
}

// Use adds middleware to the group
func (g *Group) Use(middlewares ...func(http.Handler) http.Handler) {
	g.middlewares = append(g.middlewares, middlewares...)
}

// GET registers a GET route in the group
func (g *Group) GET(pattern string, h Handler) {
	g.handle("GET", pattern, h)
}

// POST registers a POST route in the group
func (g *Group) POST(pattern string, h Handler) {
	g.handle("POST", pattern, h)
}

// PUT registers a PUT route in the group
func (g *Group) PUT(pattern string, h Handler) {
	g.handle("PUT", pattern, h)
}

// DELETE registers a DELETE route in the group
func (g *Group) DELETE(pattern string, h Handler) {
	g.handle("DELETE", pattern, h)
}

// PATCH registers a PATCH route in the group
func (g *Group) PATCH(pattern string, h Handler) {
	g.handle("PATCH", pattern, h)
}

// Group creates a sub-group with additional prefix
func (g *Group) Group(pattern string, middlewares ...func(http.Handler) http.Handler) *Group {
	combinedMiddlewares := append([]func(http.Handler) http.Handler(nil), g.middlewares...)
	combinedMiddlewares = append(combinedMiddlewares, middlewares...)
	return &Group{
		ares:        g.ares,
		prefix:      g.prefix + pattern,
		middlewares: combinedMiddlewares,
	}
}

// Group middleware runs after ServeMux has populated path parameters.
func (g *Group) handle(method, pattern string, h Handler) {
	g.ares.Method(method, g.prefix+pattern, chain(g.ares.wrapHandler(h), g.middlewares))
}
