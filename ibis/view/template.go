// Package view provides the compiled ERB -> typed Go Template runtime,
// pooled output buffers, fast Rails-compatible HTML escaping, and view helpers.
package view

import (
	"bytes"
	"net/http"
	"sync"
)

// Template is implemented by all generated view structs.
type Template interface {
	Render(w *bytes.Buffer) error
}

var bufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 8192))
	},
}

// AcquireBuffer returns a reset *bytes.Buffer from the pool.
func AcquireBuffer() *bytes.Buffer {
	b := bufPool.Get().(*bytes.Buffer)
	b.Reset()
	return b
}

// ReleaseBuffer returns a buffer to the pool unless it grew overly large.
func ReleaseBuffer(b *bytes.Buffer) {
	if b == nil || b.Cap() > 256*1024 {
		return
	}
	bufPool.Put(b)
}

// RenderToBytes renders t into a newly allocated byte slice using a pooled buffer.
func RenderToBytes(t Template) ([]byte, error) {
	buf := AcquireBuffer()
	defer ReleaseBuffer(buf)
	if err := t.Render(buf); err != nil {
		return nil, err
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out, nil
}

// RenderHTML renders t into a pooled buffer and writes it to w with Content-Type
// text/html; charset=utf-8.
func RenderHTML(w http.ResponseWriter, status int, t Template) error {
	buf := AcquireBuffer()
	defer ReleaseBuffer(buf)
	if err := t.Render(buf); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := w.Write(buf.Bytes())
	return err
}
