package ares

import (
	"net/http"
	"strings"
)

type requestLimits struct {
	body, upload, memory int64
}

func defaultLimits() requestLimits {
	return requestLimits{body: 4 << 20, upload: 64 << 20, memory: 32 << 20}
}

// WithMaxBodyBytes limits JSON read by Context.Bind (default 4 MiB).
func WithMaxBodyBytes(n int64) AresOption {
	if n <= 0 {
		panic("ares: JSON limit must be positive")
	}
	return func(a *Ares) { a.limits.body = n }
}

// WithMaxUploadBytes limits the whole multipart request, including headers
// inside each part and form fields (default 64 MiB).
func WithMaxUploadBytes(n int64) AresOption {
	if n <= 0 {
		panic("ares: upload limit must be positive")
	}
	return func(a *Ares) { a.limits.upload = n }
}

// WithMultipartMemory sets the file memory threshold before spilling to disk.
func WithMultipartMemory(n int64) AresOption {
	if n < 0 {
		panic("ares: negative multipart memory threshold")
	}
	return func(a *Ares) { a.limits.memory = n }
}

func isMultipart(r *http.Request) bool {
	typ, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	return strings.EqualFold(strings.TrimSpace(typ), "multipart/form-data")
}

// Bound the stream before any user middleware can parse the form.
func (a *Ares) limitUploads(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMultipart(r) {
			if r.ContentLength > a.limits.upload {
				http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, a.limits.upload)
		}
		next.ServeHTTP(w, r)
	})
}
