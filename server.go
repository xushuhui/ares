package ares

import (
	"context"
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
	srv     *http.Server
}

// NewHTTPServer creates a new HTTP server instance
func NewHTTPServer(addr string, handler http.Handler, logger *slog.Logger, opts ...Option) Server {
	return newHTTPServer(addr, handler, logger, resolveServerOptions(opts...))
}

// newHTTPServer builds a *httpServer from already-resolved options, so
// callers that already have a ServerOptions (Run) don't re-parse opts.
func newHTTPServer(addr string, handler http.Handler, logger *slog.Logger, options ServerOptions) *httpServer {
	return &httpServer{
		addr:    addr,
		handler: handler,
		logger:  logger,
		options: options,
	}
}

// Start starts the HTTP server and blocks until it is shut down, either by
// an explicit Stop(ctx) call or by ctx being canceled (e.g. via Run()'s
// signal handling), in which case Start itself runs the graceful shutdown
// using options.ShutdownTimeout as the deadline.
func (s *httpServer) Start(ctx context.Context) error {
	srv := &http.Server{
		Addr:         s.addr,
		Handler:      s.handler,
		ReadTimeout:  s.options.ReadTimeout,
		WriteTimeout: s.options.WriteTimeout,
		IdleTimeout:  s.options.IdleTimeout,
	}
	s.mu.Lock()
	s.srv = srv
	s.mu.Unlock()

	s.logger.Info("starting http server", "addr", s.addr)

	// Watch ctx for cancellation and trigger graceful shutdown via Stop, so
	// there is a single shutdown implementation. stopWatch lets the watcher
	// exit promptly when the server stops for any other reason (explicit
	// Stop call, listen error), avoiding a goroutine leak when ctx never
	// cancels (e.g. tests passing context.Background()).
	stopWatch := make(chan struct{})
	defer close(stopWatch)
	go func() {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), s.options.ShutdownTimeout)
			defer cancel()
			_ = s.Stop(shutdownCtx)
		case <-stopWatch:
		}
	}()

	// Start server (this blocks until server is shut down)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		s.logger.Error("http server error", "error", err)
		return err
	}

	return nil
}

// Stop gracefully stops the HTTP server
func (s *httpServer) Stop(ctx context.Context) error {
	s.mu.RLock()
	srv := s.srv
	s.mu.RUnlock()
	if srv == nil {
		return nil
	}

	s.logger.Info("stopping http server...")

	if err := srv.Shutdown(ctx); err != nil {
		s.logger.Error("http server forced to shutdown", "error", err)
		return err
	}

	s.logger.Info("http server stopped")
	return nil
}
