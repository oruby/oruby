package view

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type sampleTmpl struct {
	Name string
}

func (s *sampleTmpl) Render(w *bytes.Buffer) error {
	w.WriteString("<p>Hello ")
	WriteEscaped(w, s.Name)
	w.WriteString("</p>")
	return nil
}

func TestEscapeAndTemplate(t *testing.T) {
	tmpl := &sampleTmpl{Name: `A & B <"C"> 'D'`}
	b, err := RenderToBytes(tmpl)
	if err != nil {
		t.Fatalf("RenderToBytes: %v", err)
	}
	want := `<p>Hello A &amp; B &lt;&quot;C&quot;&gt; &#39;D&#39;</p>`
	if string(b) != want {
		t.Fatalf("got %q, want %q", string(b), want)
	}

	rec := httptest.NewRecorder()
	if err := RenderHTML(rec, http.StatusOK, tmpl); err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	if rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("unexpected content-type: %q", rec.Header().Get("Content-Type"))
	}
}

func TestHelpersAndI18n(t *testing.T) {
	var buf bytes.Buffer
	WriteLinkTo(&buf, "Privacy & Terms", "/en/privacy", Attr{Key: "class", Val: "link"})
	if got := buf.String(); got != `<a href="/en/privacy" class="link">Privacy &amp; Terms</a>` {
		t.Fatalf("WriteLinkTo = %q", got)
	}

	buf.Reset()
	WriteCSRFMetaTags(&buf, "abc123")
	if !strings.Contains(buf.String(), `<meta name="csrf-token" content="abc123" />`) {
		t.Fatalf("WriteCSRFMetaTags = %q", buf.String())
	}

	store := &I18nStore{
		DefaultLocale: "sr",
		Fallback:      "en",
		Translations: map[string]map[string]string{
			"en": {"hello": "Hello %{name}"},
		},
	}
	if got := store.T("en", "hello", "", map[string]string{"name": "World"}); got != "Hello World" {
		t.Fatalf("I18nStore.T = %q", got)
	}
	if got := store.T("sr", "missing", "Fallback %{x}", map[string]string{"x": "1"}); got != "Fallback 1" {
		t.Fatalf("I18nStore.T fallback = %q", got)
	}
}
