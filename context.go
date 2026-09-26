package ares

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/go-chi/chi/v5"
)

// contextPool is a sync.Pool for Context objects
var contextPool = sync.Pool{
	New: func() any {
		return &Context{}
	},
}

// maxPooledStoreEntries limits how many entries we keep when returning Context
// to the pool, so huge transient maps do not stay pinned across requests.
const maxPooledStoreEntries = 16

// defaultMaxBodyBytes is the default limit for Bind() request body reads.
const defaultMaxBodyBytes int64 = 4 << 20 // 4MB

// defaultMaxMultipartMemory is the default memory limit for multipart form parsing.
const defaultMaxMultipartMemory int64 = 32 << 20 // 32MB

// trackingWriter wraps the underlying http.ResponseWriter so writes are
// tracked in exactly one place, whether they arrive through Context's own
// helpers (JSON, String, Redirect, File, Stream) or through a writer
// obtained via Context.Unwrap(). This is the single source of truth for
// "has a response already been written", which wrapHandler consults to
// decide whether it may still send its own error response.
type trackingWriter struct {
	http.ResponseWriter
	written bool
}

func (w *trackingWriter) WriteHeader(code int) {
	if !w.written {
		w.written = true
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *trackingWriter) Write(b []byte) (int, error) {
	w.written = true
	return w.ResponseWriter.Write(b)
}

// Flush and Hijack delegate through http.ResponseController so capabilities
// of the real underlying writer (including ones reachable only via a further
// Unwrap chain) are not lost just because this tracking layer sits in front
// of it.
func (w *trackingWriter) Flush() {
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *trackingWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (w *trackingWriter) ReadFrom(r io.Reader) (int64, error) {
	w.written = true
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(w.ResponseWriter, r)
}

func (w *trackingWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Context wraps http.ResponseWriter and http.Request with additional helper methods
type Context struct {
	http.ResponseWriter // always a *trackingWriter; see NewContext
	Request             *http.Request
	logger              *slog.Logger
	store               map[string]any // Key-value storage for passing data between middleware
}

// NewContext creates a new Context instance from the pool
func NewContext(w http.ResponseWriter, r *http.Request, logger *slog.Logger) *Context {
	ctx := contextPool.Get().(*Context)
	ctx.ResponseWriter = &trackingWriter{ResponseWriter: w}
	ctx.Request = r
	ctx.logger = logger
	if ctx.store == nil {
		ctx.store = make(map[string]any)
	}
	return ctx
}

// release returns the Context to the pool
func (c *Context) release() {
	c.ResponseWriter = nil
	c.Request = nil
	c.logger = nil
	if len(c.store) > maxPooledStoreEntries {
		c.store = nil
	} else {
		for k := range c.store {
			delete(c.store, k)
		}
	}
	contextPool.Put(c)
}

// isWritten reports whether a response has already been written, whether via
// Context's own helpers or a writer obtained through Unwrap().
func (c *Context) isWritten() bool {
	tw, _ := c.ResponseWriter.(*trackingWriter)
	return tw != nil && tw.written
}

// JSON sends a JSON response with the given status code
func (c *Context) JSON(code int, v any) error {
	c.Header().Set("Content-Type", "application/json")
	c.WriteHeader(code)
	return json.NewEncoder(c).Encode(v)
}

// Bind decodes the request body into the provided value (JSON only).
// Bodies exceeding defaultMaxBodyBytes are rejected with an error.
func (c *Context) Bind(v any) error {
	r := http.MaxBytesReader(c.ResponseWriter, c.Request.Body, defaultMaxBodyBytes)
	return json.NewDecoder(r).Decode(v)
}

// Param returns the URL parameter from chi router
func (c *Context) Param(key string) string {
	return chi.URLParam(c.Request, key)
}

// Query returns the query parameter from the URL
func (c *Context) Query(key string) string {
	return c.Request.URL.Query().Get(key)
}

// QueryDefault returns the query parameter or default value if not present
func (c *Context) QueryDefault(key string, defaultValue string) string {
	if val := c.Request.URL.Query().Get(key); val != "" {
		return val
	}
	return defaultValue
}

// QueryInt returns the query parameter as int with default value
func (c *Context) QueryInt(key string, defaultValue int) int {
	val := c.Request.URL.Query().Get(key)
	if val == "" {
		return defaultValue
	}
	if i, err := strconv.Atoi(val); err == nil {
		return i
	}
	return defaultValue
}

// QueryBool returns the query parameter as bool with default value
func (c *Context) QueryBool(key string, defaultValue bool) bool {
	val := c.Request.URL.Query().Get(key)
	if val == "" {
		return defaultValue
	}
	if b, err := strconv.ParseBool(val); err == nil {
		return b
	}
	return defaultValue
}

// QueryFloat returns the query parameter as float64 with default value
func (c *Context) QueryFloat(key string, defaultValue float64) float64 {
	val := c.Request.URL.Query().Get(key)
	if val == "" {
		return defaultValue
	}
	if f, err := strconv.ParseFloat(val, 64); err == nil {
		return f
	}
	return defaultValue
}

// FormValue returns the form value for the given key
func (c *Context) FormValue(key string) string {
	return c.Request.FormValue(key)
}

// Logger returns the logger instance
func (c *Context) Logger() *slog.Logger {
	return c.logger
}

// Status sends a status code without a body
func (c *Context) Status(code int) {
	c.WriteHeader(code)
}

// String sends a plain text response
func (c *Context) String(code int, s string) error {
	c.Header().Set("Content-Type", "text/plain")
	c.WriteHeader(code)
	_, err := c.Write([]byte(s))
	return err
}

// Cookie returns the named cookie from the request
func (c *Context) Cookie(name string) (*http.Cookie, error) {
	return c.Request.Cookie(name)
}

// SetCookie adds a Set-Cookie header to the response
func (c *Context) SetCookie(cookie *http.Cookie) {
	http.SetCookie(c.ResponseWriter, cookie)
}

// Redirect sends a redirect response to the client
func (c *Context) Redirect(code int, url string) error {
	if code < 300 || code > 308 {
		code = http.StatusFound
	}
	http.Redirect(c.ResponseWriter, c.Request, url, code)
	return nil
}

// GetHeader returns the request header value
func (c *Context) GetHeader(key string) string {
	return c.Request.Header.Get(key)
}

// SetHeader sets a response header
func (c *Context) SetHeader(key, value string) {
	c.Header().Set(key, value)
}

// File sends a file as response
func (c *Context) File(filepath string) error {
	file, err := os.Open(filepath)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	stat, err := file.Stat()
	if err != nil {
		return err
	}

	http.ServeContent(c.ResponseWriter, c.Request, stat.Name(), stat.ModTime(), file)
	return nil
}

// Attachment sends a file as an attachment (download)
func (c *Context) Attachment(path, filename string) error {
	if filename == "" {
		filename = filepath.Base(path)
	}
	params := make(map[string]string, 1)
	params["filename"] = filename
	disposition := mime.FormatMediaType("attachment", params)
	if disposition == "" {
		disposition = `attachment; filename="` + filename + `"`
	}
	c.SetHeader("Content-Disposition", disposition)
	return c.File(path)
}

// Stream sends a stream response
func (c *Context) Stream(contentType string, reader io.Reader) error {
	c.SetHeader("Content-Type", contentType)
	c.WriteHeader(http.StatusOK)
	_, err := io.Copy(c.ResponseWriter, reader)
	return err
}

// FormFile returns the first file for the provided form key
func (c *Context) FormFile(name string) (*multipart.FileHeader, error) {
	if c.Request.MultipartForm == nil {
		if err := c.Request.ParseMultipartForm(defaultMaxMultipartMemory); err != nil {
			return nil, err
		}
	}
	file, header, err := c.Request.FormFile(name)
	if err != nil {
		return nil, err
	}
	_ = file.Close()
	return header, nil
}

// SaveUploadedFile saves the uploaded file to dst
func (c *Context) SaveUploadedFile(file *multipart.FileHeader, dst string) error {
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}

	if _, err = io.Copy(out, src); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// MultipartForm returns the parsed multipart form, including file uploads
func (c *Context) MultipartForm() (*multipart.Form, error) {
	if err := c.Request.ParseMultipartForm(defaultMaxMultipartMemory); err != nil {
		return nil, err
	}
	return c.Request.MultipartForm, nil
}

// Set stores a key-value pair in the context
func (c *Context) Set(key string, value any) {
	c.store[key] = value
}

// Get retrieves a value from the context by key
// Returns the value and a boolean indicating if the key exists
func (c *Context) Get(key string) (any, bool) {
	value, exists := c.store[key]
	return value, exists
}

// MustGet retrieves a value from the context by key.
// Panics if the key does not exist — use Get() for safe access.
// Prefer MustGet only in middleware that guarantees the key is set before the handler runs.
func (c *Context) MustGet(key string) any {
	if value, exists := c.store[key]; exists {
		return value
	}
	panic("ares: MustGet: key \"" + key + "\" not set — call Set() in middleware before the handler runs")
}

// GetString retrieves a string value from the context
func (c *Context) GetString(key string) string {
	if value, ok := c.store[key]; ok {
		if str, ok := value.(string); ok {
			return str
		}
	}
	return ""
}

// GetInt retrieves an int value from the context
func (c *Context) GetInt(key string) int {
	if value, ok := c.store[key]; ok {
		if i, ok := value.(int); ok {
			return i
		}
	}
	return 0
}

// GetBool retrieves a bool value from the context
func (c *Context) GetBool(key string) bool {
	if value, ok := c.store[key]; ok {
		if b, ok := value.(bool); ok {
			return b
		}
	}
	return false
}

// Flush sends any buffered content to the client
func (c *Context) Flush() {
	_ = http.NewResponseController(c.ResponseWriter).Flush()
}

// Unwrap returns the underlying http.ResponseWriter
func (c *Context) Unwrap() http.ResponseWriter {
	return c.ResponseWriter
}
