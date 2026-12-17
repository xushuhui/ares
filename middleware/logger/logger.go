package logger

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/xushuhui/ares/internal/contextkeys"
	"github.com/xushuhui/ares/internal/responsewriter"
)

// Option is logger option.
type Option func(*options)

// options defines the configuration for logger middleware
type options struct {
	// Logger is the slog logger instance
	logger *slog.Logger

	// SkipPaths is a list of paths to skip logging
	skipPaths   []string
	skipPathSet map[string]struct{}

	// CustomFields is a function to add custom fields to log
	customFields func(*http.Request, int, time.Duration) []any
}

// WithLogger sets the logger instance
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		o.logger = logger
	}
}

// WithSkipPaths sets paths to skip logging
func WithSkipPaths(paths []string) Option {
	return func(o *options) {
		o.skipPaths = append([]string(nil), paths...)
	}
}

// WithCustomFields sets a function to add custom fields
func WithCustomFields(f func(*http.Request, int, time.Duration) []any) Option {
	return func(o *options) {
		o.customFields = f
	}
}

// New returns a middleware that logs HTTP requests using slog
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{}

	for _, opt := range opts {
		opt(o)
	}

	// Use default logger if not provided
	if o.logger == nil {
		o.logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}
	if len(o.skipPaths) > 0 {
		o.skipPathSet = make(map[string]struct{}, len(o.skipPaths))
		for _, path := range o.skipPaths {
			o.skipPathSet[path] = struct{}{}
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Check if path should be skipped
			if _, ok := o.skipPathSet[r.URL.Path]; ok {
				next.ServeHTTP(w, r)
				return
			}
			start := time.Now()

			// Install an error box on the request context. The framework's
			// handler wrapper fills it in if the handler returns an error; we
			// read it back below via our own local reference, so this works
			// even if intermediate middleware further down the chain calls
			// r.WithContext (see contextkeys.ErrorBox's doc comment).
			box := &contextkeys.ErrorBox{}
			r = r.WithContext(context.WithValue(r.Context(), contextkeys.HandlerError, box))

			// Wrap response writer to capture status code
			rw := responsewriter.Wrap(w)
			// Process request
			next.ServeHTTP(rw, r)

			// Log request details
			duration := time.Since(start)

			// Build log fields
			fields := make([]any, 0, 14)
			fields = append(
				fields,
				"method", r.Method,
				"path", r.URL.Path,
				"status", rw.Status(),
				"duration", duration.String(),
				"bytes", rw.Bytes(),
				"ip", r.RemoteAddr,
			)

			// Add error field if present
			if box.Err != nil {
				fields = append(fields, "error", box.Err.Error())
			}

			// Add custom fields if provided
			if o.customFields != nil {
				customFields := o.customFields(r, rw.Status(), duration)
				fields = append(fields, customFields...)
			}

			o.logger.Info("request", fields...)
		})
	}
}
