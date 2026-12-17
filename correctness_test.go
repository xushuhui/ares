package ares

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	aresErrors "github.com/xushuhui/ares/errors"
)

func TestResponseFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler Handler
		status  int
		body    string
	}{
		{"serialization", func(c *Context) error { return c.JSON(200, math.NaN()) }, 500, `{"error":"Internal Server Error"}`},
		{"public", func(*Context) error { return aresErrors.BadRequest("invalid") }, 400, `{"error":"invalid"}`},
		{"private", func(*Context) error { return errors.New("internal detail") }, 500, `{"error":"Internal Server Error"}`},
		{"flush error", func(c *Context) error { c.Flush(); return io.EOF }, 200, ""},
		{"flush panic", func(c *Context) error { c.Flush(); panic("test") }, 200, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := Default()
			app.GET("/", tc.handler)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, newTestReq("GET", "/", nil))
			if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.body {
				t.Fatalf("got %d %q", w.Code, w.Body)
			}
		})
	}
}

func TestBindCompleteBody(t *testing.T) {
	app := New()
	app.POST("/", func(c *Context) error { var value map[string]int; return c.Bind(&value) })
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"whitespace", "{} \n", 200},
		{"two values", "{}{}", 400},
		{"garbage", "{}x", 400},
		{"empty", "", 400},
		{"limit", "{}" + strings.Repeat(" ", (4<<20)-2), 200},
		{"oversized whitespace", "{}" + strings.Repeat(" ", 4<<20), 413},
		{"oversized value", `{"x":"` + strings.Repeat("x", 4<<20) + `"}`, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := newTestReq("POST", "/", strings.NewReader(tc.body))
			req.ContentLength = -1
			app.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("got %d, want %d", w.Code, tc.status)
			}
		})
	}
}

func TestBindCompatibility(t *testing.T) {
	req := newTestReq("POST", "/", strings.NewReader(`{"name":"old","NAME":"new"}`))
	ctx := NewContext(httptest.NewRecorder(), req, slog.Default())
	defer ctx.release()
	var dst struct{ Name string }
	if err := ctx.Bind(&dst); err != nil || dst.Name != "new" {
		t.Fatalf("name=%q err=%v", dst.Name, err)
	}
}

func TestBindInvalidTarget(t *testing.T) {
	ctx := NewContext(httptest.NewRecorder(), newTestReq("POST", "/", strings.NewReader("{}")), slog.Default())
	defer ctx.release()
	if err := ctx.Bind(nil); err == nil {
		t.Fatal("expected an invalid target error")
	} else if _, ok := errors.AsType[*json.InvalidUnmarshalError](err); !ok {
		t.Fatalf("unexpected error %T: %v", err, err)
	}
}

func TestStartWaitsForShutdown(t *testing.T) {
	for _, timeout := range []time.Duration{2 * time.Second, 100 * time.Millisecond} {
		t.Run(timeout.String(), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			entered, release := make(chan struct{}), make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			addr := listener.Addr().String()
			if err = listener.Close(); err != nil {
				t.Fatal(err)
			}
			s := NewHTTPServer(addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				<-release
				w.WriteHeader(204)
			}), slog.Default(), WithShutdownTimeout(timeout))
			done := make(chan error, 1)
			go func() { done <- s.Start(ctx) }()
			clientDone := make(chan error, 1)
			go func() {
				for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
					req, err := http.NewRequestWithContext(t.Context(), "GET", "http://"+addr, nil)
					if err != nil {
						clientDone <- err
						return
					}
					resp, err := http.DefaultClient.Do(req)
					if err == nil {
						_ = resp.Body.Close()
						clientDone <- nil
						return
					}
					select {
					case <-entered:
						clientDone <- err
						return
					default:
						time.Sleep(time.Millisecond)
					}
				}
				clientDone <- errors.New("server not ready")
			}()
			select {
			case <-entered:
			case err := <-clientDone:
				t.Fatal(err)
			case err := <-done:
				t.Fatalf("early exit %v", err)
			}
			cancel()
			if timeout > time.Second {
				select {
				case err := <-done:
					t.Fatalf("returned with active request: %v", err)
				case <-time.After(50 * time.Millisecond):
				}
				close(release)
			}
			select {
			case err := <-done:
				if timeout > time.Second && err != nil || timeout < time.Second && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("shutdown result %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("shutdown blocked")
			}
			if timeout < time.Second {
				close(release)
			}
			if err := <-clientDone; err != nil && timeout > time.Second {
				t.Fatal(err)
			}
		})
	}
}
