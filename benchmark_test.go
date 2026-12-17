package ares

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

func BenchmarkRequest(b *testing.B) {
	for _, defaults := range []bool{false, true} {
		name := "New"
		if defaults {
			name = "Default"
		}
		b.Run(name, func(b *testing.B) {
			opt := WithLogger(slog.New(slog.NewJSONHandler(io.Discard, nil)))
			app := New(opt)
			if defaults {
				app = Default(opt)
			}
			app.Group("/api").POST("/users/{id}", func(c *Context) error {
				var input struct {
					Value int `json:"value"`
				}
				if err := c.Bind(&input); err != nil {
					return err
				}
				return c.JSON(200, input)
			})
			req := newTestReq("POST", "/api/users/42", nil)
			b.ReportAllocs()
			for b.Loop() {
				req.Body = io.NopCloser(strings.NewReader(`{"value":42}`))
				w := httptest.NewRecorder()
				app.ServeHTTP(w, req)
				if w.Code != 200 {
					b.Fatal(w.Code)
				}
			}
		})
	}
}
