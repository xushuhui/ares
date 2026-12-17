package recovery

import (
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"

	"github.com/xushuhui/ares/internal/responsewriter"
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
			tw := responsewriter.Wrap(w)

			defer func() {
				if err := recover(); err != nil {
					// net/http uses ErrAbortHandler as a sentinel to abort the response
					// without logging a stack trace; middleware must re-panic it.
					if err == http.ErrAbortHandler {
						panic(err)
					}

					// Build log fields
					fields := make([]any, 0, 6)
					fields = append(fields, "error", err, "path", r.URL.Path, "method", r.Method)

					// Add stack trace if enabled
					if o.enableStackTrace {
						stack := string(debug.Stack())
						fields = append(fields, "stack", stack)
					}

					// Log the panic
					o.logger.Error("panic recovered", fields...)

					// If the handler already wrote part of the response before
					// panicking, writing a fresh status/body now would corrupt
					// it (or panic again with "superfluous WriteHeader").
					if tw.Written() {
						return
					}

					// Use custom recovery handler if provided
					if o.recoveryHandler != nil {
						o.recoveryHandler(tw, r, err)
						return
					}

					// Default recovery response
					tw.Header().Set("Content-Type", "application/json")
					tw.WriteHeader(http.StatusInternalServerError)
					if _, werr := tw.Write([]byte(`{"error":"Internal Server Error"}`)); werr != nil {
						o.logger.Error("failed to write recovery response", "error", werr)
					}
				}
			}()

			next.ServeHTTP(tw, r)
		})
	}
}
