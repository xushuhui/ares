package ares

import (
	"net/http"
	"strings"
)

const wildcardName = "_aresTail"

// Use installs global middleware in registration order, including for 404 and 405.
// Configure middleware before registering routes or serving requests.
func (a *Ares) Use(middlewares ...func(http.Handler) http.Handler) {
	if a.handler != nil {
		panic("ares: register middleware before routes")
	}
	a.middlewares = append(a.middlewares, middlewares...)
}

func chain(h http.Handler, middlewares []func(http.Handler) http.Handler) http.Handler {
	for i := len(middlewares) - 1; i >= 0; i-- {
		h = middlewares[i](h)
	}
	return h
}

func (a *Ares) buildHandler() {
	a.handler = a.limitUploads(chain(a.mux, a.middlewares))
}

// ServeHTTP also runs global middleware on an empty router.
func (a *Ares) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.initHandler.Do(a.buildHandler)
	a.handler.ServeHTTP(w, r)
}

// Method registers a standard handler. An empty method matches every method.
func (a *Ares) Method(method, pattern string, h http.Handler) {
	if !strings.HasPrefix(pattern, "/") {
		panic("ares: route paths must start with /")
	}
	// ServeMux treats a trailing slash as a subtree. Ares routes are exact
	// unless they explicitly end in /* or a named multi-segment wildcard.
	switch {
	case strings.HasSuffix(pattern, "/*"):
		pattern = strings.TrimSuffix(pattern, "*") + "{" + wildcardName + "...}"
	case strings.HasSuffix(pattern, "/"):
		pattern += "{$}"
	}
	if method != "" {
		pattern = strings.ToUpper(method) + " " + pattern
	}
	a.initHandler.Do(a.buildHandler)
	a.mux.Handle(pattern, h)
}

// MethodFunc registers a standard handler function for one HTTP method.
func (a *Ares) MethodFunc(method, pattern string, h http.HandlerFunc) {
	a.Method(method, pattern, h)
}

// Handle registers a standard handler for all HTTP methods.
func (a *Ares) Handle(pattern string, h http.Handler) {
	a.Method("", pattern, h)
}

// HandleFunc registers a standard handler function for all HTTP methods.
func (a *Ares) HandleFunc(pattern string, h http.HandlerFunc) {
	a.MethodFunc("", pattern, h)
}
