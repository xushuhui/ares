package ares

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
)

// Server defines the interface for server implementations
type Server interface {
	Start(context.Context) error
	Stop(context.Context) error
}

// httpServer implements Server interface for HTTP server
type httpServer struct {
	addr    string
	handler http.Handler
	logger  *slog.Logger
	options ServerOptions
	mu      sync.RWMutex
	run     *serverRun
}

// NewHTTPServer creates a new HTTP server instance
func NewHTTPServer(addr string, handler http.Handler, logger *slog.Logger, opts ...Option) Server {
	return newHTTPServer(addr, handler, logger, resolveServerOptions(opts...))
}

// newHTTPServer builds a *httpServer from already-resolved options, so
// callers that already have a ServerOptions (Run) don't re-parse opts.
func newHTTPServer(addr string, handler http.Handler, logger *slog.Logger, options ServerOptions) *httpServer {
	if logger == nil {
		logger = slog.Default()
	}
	return &httpServer{
		addr:    addr,
		handler: handler,
		logger:  logger,
		options: options,
	}
}

// A run owns its listener and shutdown result. A late cancellation from a
// previous run must never shut down a restarted server.
type serverRun struct {
	srv  *http.Server
	once sync.Once
	done chan struct{}
	err  error
}

func (run *serverRun) stop(ctx context.Context) error {
	run.once.Do(func() {
		defer close(run.done)
		run.err = run.srv.Shutdown(ctx)
		if run.err != nil {
			// Shutdown leaves active connections open when its deadline expires.
			_ = run.srv.Close()
		}
	})
	return run.err
}

// Start waits for both the listener and in-flight requests to finish.
func (s *httpServer) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	run := &serverRun{done: make(chan struct{}), srv: &http.Server{
		Addr:              s.addr,
		Handler:           s.handler,
		ReadTimeout:       s.options.ReadTimeout,
		ReadHeaderTimeout: s.options.ReadHeaderTimeout,
		MaxHeaderBytes:    s.options.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(s.logger.Handler(), slog.LevelError),
		WriteTimeout:      s.options.WriteTimeout,
		IdleTimeout:       s.options.IdleTimeout,
	}}
	s.mu.Lock()
	if s.run != nil {
		s.mu.Unlock()
		return errors.New("ares: server already running")
	}
	s.run = run
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.run = nil
		s.mu.Unlock()
	}()
	stopWatch := context.AfterFunc(ctx, func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.options.ShutdownTimeout)
		defer cancel()
		_ = run.stop(shutdownCtx)
	})
	defer stopWatch()
	s.logger.Info("starting http server", "addr", s.addr)
	if err := run.srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-run.done
	return run.err
}

// Stop gracefully stops the current run. The first stop sets the deadline.
func (s *httpServer) Stop(ctx context.Context) error {
	s.mu.RLock()
	run := s.run
	s.mu.RUnlock()
	if run == nil {
		return nil
	}
	return run.stop(ctx)
}
