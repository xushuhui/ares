package recovery

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
)

// Option is recovery option.
type Option func(*options)

// options defines the configuration for recovery middleware
type options struct {
	// Logger is the slog logger instance
	logger *slog.Logger

	// EnableStackTrace controls whether to log stack trace
	enableStackTrace bool

	// RecoveryHandler is a custom handler for recovered panics
	recoveryHandler func(http.ResponseWriter, *http.Request, any)
}

// WithLogger sets the logger instance
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		o.logger = logger
	}
}

// WithStackTrace enables or disables stack trace logging
func WithStackTrace(enable bool) Option {
	return func(o *options) {
		o.enableStackTrace = enable
	}
}

// WithRecoveryHandler sets a custom recovery handler
func WithRecoveryHandler(handler func(http.ResponseWriter, *http.Request, any)) Option {
	return func(o *options) {
		o.recoveryHandler = handler
	}
}

// trackingResponseWriter records whether a response has already been
// written, so the panic handler below doesn't write a fresh 500 body on top
// of a response the handler already started sending (which would corrupt
// the body or panic with "superfluous WriteHeader").
type trackingResponseWriter struct {
	http.ResponseWriter
	written bool
}

func (w *trackingResponseWriter) WriteHeader(code int) {
	w.written = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *trackingResponseWriter) Write(b []byte) (int, error) {
	w.written = true
	return w.ResponseWriter.Write(b)
}

func (w *trackingResponseWriter) Flush() {
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *trackingResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// New returns a middleware that recovers from panics
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		enableStackTrace: true, // Enable by default
	}

	for _, opt := range opts {
		opt(o)
	}

	// Use default logger if not provided
	if o.logger == nil {
		o.logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tw := &trackingResponseWriter{ResponseWriter: w}

			defer func() {
				if err := recover(); err != nil {
					// Build log fields
					fields := make([]any, 0, 6)
					fields = append(fields, "error", err, "path", r.URL.Path, "method", r.Method)

					// Add formatted stack trace if enabled
					if o.enableStackTrace {
						stack := formatStack(debug.Stack())
						fields = append(fields, "stack", stack)
					}

					// Log the panic
					o.logger.Error("panic recovered", fields...)

					// Use custom recovery handler if provided
					if o.recoveryHandler != nil {
						o.recoveryHandler(w, r, err)
						return
					}

					// If the handler already wrote part of the response before
					// panicking, writing a fresh status/body now would corrupt
					// it (or panic again with "superfluous WriteHeader").
					if tw.written {
						return
					}

					// Default recovery response
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusInternalServerError)
					if _, werr := w.Write([]byte(`{"error":"Internal Server Error"}`)); werr != nil {
						o.logger.Error("failed to write recovery response", "error", werr)
					}
				}
			}()

			next.ServeHTTP(tw, r)
		})
	}
}

// formatStack formats the stack trace for better readability
func formatStack(stack []byte) string {
	lines := strings.Split(string(stack), "\n")
	var formatted []string

	for i := range lines {
		line := strings.TrimSpace(lines[i])

		// Skip empty lines and goroutine header
		if line == "" || strings.HasPrefix(line, "goroutine") {
			continue
		}

		// Function name line
		if !strings.HasPrefix(line, "\t") && !strings.Contains(line, ".go:") {
			formatted = append(formatted, fmt.Sprintf("  → %s", line))
		} else if strings.Contains(line, ".go:") {
			// File location line - extract file and line number
			formatted = append(formatted, fmt.Sprintf("    %s", line))
		}
	}

	return strings.Join(formatted, "\n")
}
