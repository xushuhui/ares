// Package responsewriter shares response state across adjacent Ares middleware.
package responsewriter

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
)

type Writer struct {
	http.ResponseWriter
	status   int
	bytes    int64
	hijacked bool
}

// Wrap only reuses an adjacent writer. Never bypass third-party middleware.
func Wrap(w http.ResponseWriter) *Writer {
	if current, ok := w.(*Writer); ok {
		return current
	}
	return &Writer{ResponseWriter: w}
}

func (w *Writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *Writer) Written() bool               { return w.status != 0 || w.hijacked }
func (w *Writer) Bytes() int64                { return w.bytes }
func (w *Writer) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *Writer) WriteHeader(code int) {
	if w.Written() {
		return
	}
	w.ResponseWriter.WriteHeader(code)
	if code >= 200 || code == http.StatusSwitchingProtocols {
		w.status = code
	}
}

func (w *Writer) Write(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.bytes += int64(n)
	return n, err
}

func (w *Writer) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if !errors.Is(err, http.ErrNotSupported) && w.status == 0 {
		w.status = http.StatusOK
	}
	return err
}
func (w *Writer) Flush() { _ = w.FlushError() }
func (w *Writer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.hijacked = true
	}
	return conn, rw, err
}

func (w *Writer) ReadFrom(r io.Reader) (int64, error) {
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, err := rf.ReadFrom(r)
		w.bytes += n
		if n > 0 && w.status == 0 {
			w.status = http.StatusOK
		}
		return n, err
	}
	return io.Copy(struct{ io.Writer }{w}, r)
}
