package responsewriter

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fastWriter struct{ *httptest.ResponseRecorder }

func (w fastWriter) ReadFrom(r io.Reader) (int64, error)          { return w.Body.ReadFrom(r) }
func (w fastWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) { return nil, nil, nil }

func TestReadFrom(t *testing.T) {
	for _, fast := range []bool{false, true} {
		rec := httptest.NewRecorder()
		var dst http.ResponseWriter = rec
		if fast {
			dst = fastWriter{rec}
		}
		w := Wrap(dst)
		if Wrap(w) != w || w.Unwrap() != dst || w.Written() {
			t.Fatal("unexpected initial state")
		}
		n, err := w.ReadFrom(strings.NewReader("abc"))
		if n != 3 || err != nil || w.Bytes() != 3 || !w.Written() || w.Status() != 200 || rec.Body.String() != "abc" {
			t.Fatal("incorrect copy tracking")
		}
	}
}

func TestFinalStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(dst http.ResponseWriter, _ *http.Request) {
		w := Wrap(dst)
		w.WriteHeader(103)
		if w.Written() {
			t.Error("informational status marked final")
		}
		w.WriteHeader(201)
		w.WriteHeader(500)
		if _, err := w.Write([]byte("ok")); err != nil {
			t.Error(err)
		}
		if w.Status() != 201 || w.Bytes() != 2 {
			t.Errorf("status %d bytes %d", w.Status(), w.Bytes())
		}
	}))
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), "GET", srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 201 || string(body) != "ok" {
		t.Fatalf("got %d %q %v", resp.StatusCode, body, err)
	}
}

func TestFlushAndHijack(t *testing.T) {
	rec := httptest.NewRecorder()
	w := Wrap(rec)
	w.Flush()
	if !w.Written() || !rec.Flushed {
		t.Fatal("flush did not commit")
	}
	w = Wrap(fastWriter{rec})
	if _, _, err := w.Hijack(); err != nil || !w.Written() {
		t.Fatal("hijack not tracked")
	}
}

func TestEmptyReadFrom(t *testing.T) {
	w := Wrap(httptest.NewRecorder())
	if _, err := w.ReadFrom(&bytes.Buffer{}); err != nil || w.Written() {
		t.Fatal("empty copy committed response")
	}
}
