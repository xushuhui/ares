package ares

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRoutingContract(t *testing.T) {
	app := New()
	builds := 0
	app.Use(func(next http.Handler) http.Handler {
		builds++
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Global", "yes")
			next.ServeHTTP(w, r)
		})
	})
	app.GET("/", func(c *Context) error { return c.String(200, "root") })
	app.GET("/users/{id}", func(c *Context) error { return c.String(200, c.Param("id")) })
	app.GET("/users/me", func(c *Context) error { return c.String(200, "self") })
	app.GET("/exact/", func(c *Context) error { return c.String(200, "exact") })
	app.GET("/files/*", func(c *Context) error { return c.String(200, c.Param("*")) })
	app.Method("POST", "/raw", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/", 200, "root"},
		{"GET", "/missing", 404, ""},
		{"GET", "/users/42", 200, "42"},
		{"GET", "/users/me", 200, "self"},
		{"GET", "/users/42/", 404, ""},
		{"GET", "/exact/", 200, "exact"},
		{"GET", "/exact/child", 404, ""},
		{"POST", "/users/42", 405, ""},
		{"GET", "/files/a/b", 200, "a/b"},
		{"POST", "/raw", 204, ""},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, newTestReq(tc.method, tc.path, nil))
			if w.Code != tc.status || (tc.body != "" && w.Body.String() != tc.body) || w.Header().Get("X-Global") != "yes" {
				t.Fatalf("got %d %q headers %v", w.Code, w.Body, w.Header())
			}
		})
	}
	if builds != 1 {
		t.Fatalf("built global middleware %d times", builds)
	}
}

func TestStaticRoutes(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "asset.txt")
	if err := os.WriteFile(file, []byte("asset"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := New()
	app.Static("/static", dir)
	app.StaticFile("/one", file)
	for _, path := range []string{"/static/asset.txt", "/one"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, newTestReq("GET", path, nil))
		if w.Code != 200 || w.Body.String() != "asset" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestServeMuxBehavior(t *testing.T) {
	app := New()
	app.GET("/docs/{path...}", func(c *Context) error { return c.String(200, c.Param("path")) })
	app.HandleFunc("/any/{id}", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("X-ID", r.PathValue("id")) })
	app.GET("/head", func(c *Context) error { return c.String(200, "GET") })
	app.MethodFunc("HEAD", "/head", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/docs/a/b", 200, "a/b"},
		{"HEAD", "/docs/file", 200, ""},
		{"HEAD", "/head", 204, ""},
		{"OPTIONS", "/any/7", 200, ""},
		{"DELETE", "/docs/file", 405, ""},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, newTestReq(tc.method, tc.path, nil))
			if w.Code != tc.status || tc.body != "" && w.Body.String() != tc.body {
				t.Fatalf("got %d %q", w.Code, w.Body)
			}
			if tc.method == "OPTIONS" && w.Header().Get("X-ID") != "7" {
				t.Fatal("missing path parameter")
			}
			if tc.status == 405 && w.Header().Get("Allow") != "GET, HEAD" {
				t.Fatalf("Allow: %q", w.Header().Get("Allow"))
			}
		})
	}
}

func TestInvalidRegistrations(t *testing.T) {
	for _, tc := range []struct {
		name     string
		register func(*Ares)
	}{
		{"conflict", func(a *Ares) { a.GET("/users/{other}", nil) }},
		{"regex", func(a *Ares) { a.GET("/orders/{id:[0-9]+}", nil) }},
		{"late middleware", func(a *Ares) { a.Use(func(h http.Handler) http.Handler { return h }) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New()
			app.GET("/users/{id}", func(*Context) error { return nil })
			defer func() {
				if recover() == nil {
					t.Fatal("expected registration panic")
				}
			}()
			tc.register(app)
		})
	}
}

func BenchmarkRouteParam(b *testing.B) {
	app := New()
	app.GET("/users/{id}", func(c *Context) error {
		if c.Param("id") != "42" {
			b.Fatal("unexpected parameter")
		}
		c.Status(http.StatusNoContent)
		return nil
	})
	req := newTestReq("GET", "/users/42", nil)
	w := httptest.NewRecorder()
	b.ReportAllocs()
	for b.Loop() {
		*w = httptest.ResponseRecorder{}
		app.ServeHTTP(w, req)
	}
}
