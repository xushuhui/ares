package ares

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	aresErrors "github.com/xushuhui/ares/errors"
	"github.com/xushuhui/ares/internal/responsewriter"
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

// Context wraps http.ResponseWriter and http.Request with additional helper methods
type Context struct {
	limits requestLimits
	http.ResponseWriter
	Request *http.Request
	logger  *slog.Logger
	store   map[string]any // Key-value storage for passing data between middleware
}

// NewContext creates a new Context instance from the pool
func NewContext(w http.ResponseWriter, r *http.Request, logger *slog.Logger) *Context {
	limits := defaultLimits()
	if isMultipart(r) {
		r.Body = http.MaxBytesReader(w, r.Body, limits.upload)
	}
	return newContext(w, r, logger, limits)
}

func newContext(w http.ResponseWriter, r *http.Request, logger *slog.Logger, limits requestLimits) *Context {
	ctx := contextPool.Get().(*Context)
	ctx.limits = limits
	ctx.ResponseWriter = responsewriter.Wrap(w)
	ctx.Request = r
	ctx.logger = logger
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
		clear(c.store)
	}
	contextPool.Put(c)
}

// isWritten reports whether a response has already been written, whether via
// Context's own helpers or a writer obtained through Unwrap().
func (c *Context) isWritten() bool {
	tw, _ := c.ResponseWriter.(*responsewriter.Writer)
	return tw != nil && tw.Written()
}

// JSON sends a JSON response with the given status code
func (c *Context) JSON(code int, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.Header().Set("Content-Type", "application/json")
	c.WriteHeader(code)
	_, err = c.Write(append(data, '\n'))
	return err
}

// Bind decodes the request body into the provided value (JSON only).
// Exactly one JSON value and optional whitespace must fit the configured limit.
func (c *Context) Bind(v any) error {
	r := http.MaxBytesReader(c.ResponseWriter, c.Request.Body, c.limits.body)
	dec := json.NewDecoder(r)
	err := dec.Decode(v)
	if err == nil {
		// Only whitespace is valid after the first JSON value.
		err = dec.Decode(new(json.RawMessage))
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
	var tooLarge *http.MaxBytesError
	var invalidTarget *json.InvalidUnmarshalError
	if errors.As(err, &tooLarge) || errors.As(err, &invalidTarget) {
		return err
	}
	return aresErrors.BadRequest("invalid JSON body")
}

// Param returns the URL parameter from the matched route
func (c *Context) Param(key string) string {
	if key == "*" {
		key = wildcardName
	}
	return c.Request.PathValue(key)
}

// Query returns the query parameter from the URL
func (c *Context) Query(key string) string {
	return c.Request.URL.Query().Get(key)
}

// QueryDefault returns the query parameter or default value if not present
func (c *Context) QueryDefault(key string, defaultValue string) string {
	return cmp.Or(c.Query(key), defaultValue)
}

// QueryInt returns the query parameter as int with default value
func (c *Context) QueryInt(key string, defaultValue int) int {
	if i, err := strconv.Atoi(c.Query(key)); err == nil {
		return i
	}
	return defaultValue
}

// QueryBool returns the query parameter as bool with default value
func (c *Context) QueryBool(key string, defaultValue bool) bool {
	if b, err := strconv.ParseBool(c.Query(key)); err == nil {
		return b
	}
	return defaultValue
}

// QueryFloat returns the query parameter as float64 with default value
func (c *Context) QueryFloat(key string, defaultValue float64) float64 {
	if f, err := strconv.ParseFloat(c.Query(key), 64); err == nil {
		return f
	}
	return defaultValue
}

// FormValue returns the form value for the given key.
//
// Deprecated: use Request.ParseForm with Request.PostForm.Get or MultipartForm
// so callers can distinguish parse failures from missing values.
func (c *Context) FormValue(key string) string {
	if isMultipart(c.Request) {
		if _, err := c.MultipartForm(); err != nil {
			return ""
		}
	}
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
	if _, err := c.MultipartForm(); err != nil {
		return nil, err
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
	if c.Request.MultipartForm == nil {
		if err := c.Request.ParseMultipartForm(c.limits.memory); err != nil {
			return nil, err
		}
		// Count trailing bytes after the final boundary for chunked uploads too.
		if _, err := io.Copy(io.Discard, c.Request.Body); err != nil {
			return nil, err
		}
	}
	return c.Request.MultipartForm, nil
}

// Set stores a key-value pair in the context
func (c *Context) Set(key string, value any) {
	if c.store == nil {
		c.store = make(map[string]any)
	}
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
	value, _ := c.store[key].(string)
	return value
}

// GetInt retrieves an int value from the context
func (c *Context) GetInt(key string) int {
	value, _ := c.store[key].(int)
	return value
}

// GetBool retrieves a bool value from the context
func (c *Context) GetBool(key string) bool {
	value, _ := c.store[key].(bool)
	return value
}

// Flush sends any buffered content to the client
func (c *Context) Flush() {
	_ = http.NewResponseController(c.ResponseWriter).Flush()
}

// Unwrap returns the underlying http.ResponseWriter
func (c *Context) Unwrap() http.ResponseWriter {
	return c.ResponseWriter
}
