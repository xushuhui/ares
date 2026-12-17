package ares

import (
	"bytes"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUploadLimit(t *testing.T) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(part, strings.Repeat("x", 2048)); err != nil {
		t.Fatal(err)
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		limit   int
		chunked bool
		status  int
	}{
		{"boundary", body.Len(), false, 200},
		{"known", body.Len() - 1, false, 413},
		{"chunked", 1000, true, 413},
		{"chunked boundary", body.Len(), true, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New(WithMaxUploadBytes(int64(tc.limit)), WithMultipartMemory(0))
			app.POST("/", func(c *Context) error {
				file, err := c.FormFile("file")
				if err != nil {
					return err
				}
				if file.Size != 2048 {
					t.Fatal("incorrect size")
				}
				return nil
			})
			req := newTestReq("POST", "/", bytes.NewReader(body.Bytes()))
			req.Header.Set("Content-Type", form.FormDataContentType())
			if tc.chunked {
				req.ContentLength = -1
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			if req.MultipartForm != nil {
				if err := req.MultipartForm.RemoveAll(); err != nil {
					t.Fatal(err)
				}
			}
			if w.Code != tc.status {
				t.Fatalf("got %d want %d", w.Code, tc.status)
			}
		})
	}
}

func TestCustomLimits(t *testing.T) {
	opts := resolveServerOptions(WithReadHeaderTimeout(3*time.Second), WithMaxHeaderBytes(8192))
	if opts.ReadHeaderTimeout != 3*time.Second || opts.MaxHeaderBytes != 8192 {
		t.Fatal("server options ignored")
	}
	app := New(WithMaxBodyBytes(2))
	app.POST("/", func(c *Context) error { var v any; return c.Bind(&v) })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, newTestReq("POST", "/", strings.NewReader("{} ")))
	if w.Code != 413 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestSharedLogger(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&out, nil))
	app := Default(WithLogger(log))
	app.GET("/panic", func(*Context) error { panic("test") })
	app.GET("/copy", func(c *Context) error {
		if c.Logger() != log {
			t.Fatal("logger not shared")
		}
		c.WriteHeader(201)
		c.WriteHeader(500)
		_, err := io.Copy(c.ResponseWriter, struct{ io.Reader }{strings.NewReader("body")})
		return err
	})
	for _, path := range []string{"/copy", "/panic"} {
		app.ServeHTTP(httptest.NewRecorder(), newTestReq(http.MethodGet, path, nil))
	}
	for _, value := range []string{`"bytes":4`, `"status":201`, `"msg":"panic recovered"`, `"status":500`} {
		if !strings.Contains(out.String(), value) {
			t.Errorf("missing %s", value)
		}
	}
}
