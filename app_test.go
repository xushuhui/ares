package ares

import (
	"context"
	"errors"
	"testing"
	"time"
)

type appTestServer struct {
	start func(context.Context) error
	stop  func(context.Context) error
}

func (s appTestServer) Start(ctx context.Context) error { return s.start(ctx) }
func (s appTestServer) Stop(ctx context.Context) error  { return s.stop(ctx) }

func TestAppFailure(t *testing.T) {
	failure := errors.New("start failed")
	stopped := make(chan struct{})
	ready := make(chan struct{})
	peer := appTestServer{
		start: func(context.Context) error {
			close(ready)
			<-stopped
			return nil
		},
		stop: func(ctx context.Context) error {
			close(stopped)
			return ctx.Err()
		},
	}
	bad := appTestServer{
		start: func(context.Context) error {
			<-ready
			return failure
		},
		stop: func(context.Context) error { return nil },
	}
	if err := NewApp(peer, bad).Start(t.Context()); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestAppStop(t *testing.T) {
	ready := make(chan struct{})
	s := appTestServer{
		start: func(ctx context.Context) error {
			close(ready)
			<-ctx.Done()
			return ctx.Err()
		},
		stop: func(context.Context) error { return nil },
	}
	app := NewApp(s)
	done := make(chan error, 1)
	go func() { done <- app.Start(t.Context()) }()
	<-ready
	if err := app.Start(t.Context()); err == nil {
		t.Fatal("duplicate start")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for range 2 {
		if err := app.Stop(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAppEarlyExit(t *testing.T) {
	s := appTestServer{
		start: func(context.Context) error { return nil },
		stop:  func(context.Context) error { return nil },
	}
	if err := NewApp(s).Start(t.Context()); err == nil {
		t.Fatal("unexpected exit should fail")
	}
}

func TestAppShutdownError(t *testing.T) {
	failure := errors.New("stop failed")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := appTestServer{
		start: func(context.Context) error { cancel(); return nil },
		stop: func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
				return errors.New("invalid shutdown context")
			}
			return failure
		},
	}
	if err := NewApp(s).Start(ctx); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}
