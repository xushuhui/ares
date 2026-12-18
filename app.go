package ares

import (
	"context"
	"errors"
	"fmt"
	"os/signal"
	"sync"
	"syscall"
)

// App runs servers together. Each Start must block until the server exits,
// honor cancellation even during startup, and tolerate a concurrent Stop.
type App struct {
	servers []Server
	mu      sync.Mutex
	run     *appRun
}

type appRun struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func NewApp(servers ...Server) *App {
	return &App{servers: append([]Server(nil), servers...)}
}

// Run starts the application until SIGINT, SIGTERM or a server exit.
func (a *App) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return a.Start(ctx)
}

// Start waits for all servers to exit, including during shutdown.
func (a *App) Start(parent context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}
	if len(a.servers) == 0 {
		return errors.New("ares: no servers")
	}
	for _, s := range a.servers {
		if s == nil {
			return errors.New("ares: nil server")
		}
	}
	a.mu.Lock()
	if a.run != nil {
		a.mu.Unlock()
		return errors.New("ares: app already running")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	r := &appRun{cancel: cancel, done: make(chan struct{})}
	a.run = r
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.run = nil
		close(r.done)
		a.mu.Unlock()
	}()

	results := make(chan error, 2*len(a.servers))
	for i, s := range a.servers {
		go func() {
			err := s.Start(ctx)
			switch {
			case err == nil && ctx.Err() == nil:
				err = errors.New("unexpected exit")
			case ctx.Err() != nil && errors.Is(err, ctx.Err()):
				err = nil
			}
			if err != nil {
				err = fmt.Errorf("start server %d (%T): %w", i, s, err)
			}
			cancel()
			results <- err
		}()
	}
	<-ctx.Done()
	shutdown, finish := context.WithTimeout(context.WithoutCancel(parent), defaultServerOptions().ShutdownTimeout)
	defer finish()
	for i, s := range a.servers {
		go func() {
			err := s.Stop(shutdown)
			if err != nil {
				err = fmt.Errorf("stop server %d (%T): %w", i, s, err)
			}
			results <- err
		}()
	}
	var errs []error
	for range 2 * len(a.servers) {
		if err := <-results; err != nil {
			errs = append(errs, err)
		}
	}
	r.err = errors.Join(errs...)
	return r.err
}

// Stop requests shutdown. Its context limits how long the caller waits.
func (a *App) Stop(ctx context.Context) error {
	a.mu.Lock()
	r := a.run
	a.mu.Unlock()
	if r == nil {
		return nil
	}
	r.cancel()
	select {
	case <-r.done:
		return r.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
