package ares

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestNewHTTPServer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	tests := make([]struct {
		name     string
		addr     string
		handler  http.Handler
		logger   *slog.Logger
		options  []Option
		wantType string
	}, 3)
	tests[0] = struct {
		name     string
		addr     string
		handler  http.Handler
		logger   *slog.Logger
		options  []Option
		wantType string
	}{
		name:     "basic server creation",
		addr:     ":0",
		handler:  handler,
		logger:   logger,
		options:  nil,
		wantType: "*ares.httpServer",
	}
	tests[1] = struct {
		name     string
		addr     string
		handler  http.Handler
		logger   *slog.Logger
		options  []Option
		wantType string
	}{
		name:    "server with custom timeouts",
		addr:    ":0",
		handler: handler,
		logger:  logger,
		options: func() []Option {
			opts := make([]Option, 0, 3)
			opts = append(opts, WithReadTimeout(5*time.Second), WithWriteTimeout(5*time.Second), WithIdleTimeout(10*time.Second))
			return opts
		}(),
		wantType: "*ares.httpServer",
	}
	tests[2] = struct {
		name     string
		addr     string
		handler  http.Handler
		logger   *slog.Logger
		options  []Option
		wantType string
	}{
		name:    "server with all options",
		addr:    ":0",
		handler: handler,
		logger:  logger,
		options: func() []Option {
			opts := make([]Option, 0, 4)
			opts = append(opts, WithReadTimeout(15*time.Second), WithWriteTimeout(15*time.Second), WithIdleTimeout(30*time.Second), WithShutdownTimeout(5*time.Second))
			return opts
		}(),
		wantType: "*ares.httpServer",
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := NewHTTPServer(tt.addr, tt.handler, tt.logger, tt.options...)

			if server == nil {
				t.Fatal("Expected server to be created, got nil")
			}

			// Check that it implements Server interface
			var _ Server = server //nolint:staticcheck

			// Check internal type
			if fmt.Sprintf("%T", server) != tt.wantType {
				t.Errorf("Expected server type %s, got %T", tt.wantType, server)
			}
		})
	}
}

// startedTestServer is a real TCP server started on an ephemeral port.
type startedTestServer struct {
	server   Server
	addr     string
	done     chan struct{}
	startErr error
}

// startTestHTTPServer starts server on an ephemeral port and waits until it
// accepts TCP connections. Cleanup stops the server and waits for Start to
// return so listeners and goroutines do not leak.
func startTestHTTPServer(t *testing.T, handler http.Handler) *startedTestServer {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("Failed to get free port:", err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()

	server := NewHTTPServer(addr, handler, slog.New(slog.NewTextHandler(os.Stdout, nil)))
	ts := &startedTestServer{server: server, addr: addr, done: make(chan struct{})}
	go func() {
		defer close(ts.done)
		ts.startErr = server.Start(context.Background())
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Stop(ctx)
		select {
		case <-ts.done:
		case <-time.After(5 * time.Second):
			t.Error("server.Start did not return after Stop")
		}
	})

	deadline := time.Now().Add(5 * time.Second)
	dialer := net.Dialer{Timeout: 100 * time.Millisecond}
	for {
		conn, err := dialer.DialContext(t.Context(), "tcp", addr)
		if err == nil {
			_ = conn.Close()
			break
		}
		select {
		case <-ts.done:
			t.Fatalf("server exited before accepting connections: %v", ts.startErr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not accept connections on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return ts
}

// waitStart waits for Start to return and returns its error.
func (ts *startedTestServer) waitStart(t *testing.T) error {
	t.Helper()
	select {
	case <-ts.done:
		return ts.startErr
	case <-time.After(5 * time.Second):
		t.Fatal("server.Start did not return")
		return nil
	}
}

func TestHTTPServerStartStop(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("test response"))
	})
	ts := startTestHTTPServer(t, handler)

	// Test that server is responding
	getReq, err := http.NewRequestWithContext(context.Background(), "GET", "http://"+ts.addr, nil)
	if err != nil {
		t.Fatalf("Failed to create request: %v", err)
	}
	resp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatalf("Failed to connect to server: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}

	// Stop server
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := ts.server.Stop(ctx); err != nil {
		t.Fatalf("Failed to stop server: %v", err)
	}

	// Check that start didn't return an error (server closed gracefully)
	if startErr := ts.waitStart(t); startErr != nil && !errors.Is(startErr, http.ErrServerClosed) {
		t.Errorf("Expected no error or ErrServerClosed, got: %v", startErr)
	}
}

func TestHTTPServerStopBeforeStart(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	server := NewHTTPServer(":0", handler, logger)

	// Stop server before starting - should not error
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	err := server.Stop(ctx)
	if err != nil {
		t.Errorf("Expected no error when stopping server before start, got: %v", err)
	}
}

func TestHTTPServerGracefulShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		entered := make(chan struct{})
		ts := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			<-release
			w.WriteHeader(http.StatusOK)
		}))
		client := ts.Client()
		server := &httpServer{run: &serverRun{srv: ts.Config, done: make(chan struct{})}}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			resp, err := client.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status %d", resp.StatusCode)
			}
		}()
		<-entered
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		stopped := make(chan error, 1)
		go func() { stopped <- server.Stop(ctx) }()
		synctest.Wait()
		select {
		case err := <-stopped:
			close(release)
			t.Fatalf("stopped with an active request: %v", err)
		default:
		}
		close(release)
		if err := <-stopped; err != nil {
			t.Fatal(err)
		}
	})
}

func TestHTTPServerMultipleStops(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	ts := startTestHTTPServer(t, handler)

	// Stop server multiple times - should not error
	ctx1, cancel1 := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel1()

	if err := ts.server.Stop(ctx1); err != nil {
		t.Errorf("First stop failed: %v", err)
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel2()

	if err := ts.server.Stop(ctx2); err != nil {
		t.Errorf("Second stop failed: %v", err)
	}

	if err := ts.waitStart(t); err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Errorf("Expected no error or ErrServerClosed, got: %v", err)
	}
}

func TestHTTPServerInvalidAddress(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Try to bind to an invalid address
	server := NewHTTPServer("invalid:address:format", handler, logger)

	err := server.Start(context.Background())
	if err == nil {
		t.Error("Expected error for invalid address, got nil")
		_ = server.Stop(context.Background()) // Clean up if somehow it started
	}
}

func TestHTTPServerPortInUse(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Get a free port and immediately bind to it
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", ":0")
	if err != nil {
		t.Fatal("Failed to get free port:", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	// Don't close the listener - keep it bound

	addr := fmt.Sprintf(":%d", port)
	server := NewHTTPServer(addr, handler, logger)

	// Try to start server on the same port - should fail
	err = server.Start(context.Background())
	if err == nil {
		t.Error("Expected error for port in use, got nil")
		_ = server.Stop(context.Background()) // Clean up if somehow it started
	}

	_ = listener.Close() // Clean up
}

func TestHTTPServerContextCancel(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	ts := startTestHTTPServer(t, handler)

	// Try to stop with a cancelled context - should still work but may timeout
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	err := ts.server.Stop(ctx)
	// Should not fail even with cancelled context, but might timeout quickly
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("Unexpected error with cancelled context: %v", err)
	}

	if err := ts.waitStart(t); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, context.Canceled) {
		t.Errorf("Unexpected Start error with cancelled context: %v", err)
	}
}

// Benchmark server creation
func BenchmarkNewHTTPServer(b *testing.B) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		server := NewHTTPServer(":0", handler, logger)
		_ = server
	}
}
