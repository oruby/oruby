package view

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Attr represents an HTML attribute key/value pair.
type Attr struct {
	Key string
	Val string
}

// WriteLinkTo writes an <a href="...">text</a> tag with escaped href, attributes,
// and body text.
func WriteLinkTo(w *bytes.Buffer, text, href string, attrs ...Attr) {
	w.WriteString(`<a href="`)
	WriteEscaped(w, href)
	w.WriteByte('"')
	writeAttrs(w, attrs)
	w.WriteByte('>')
	WriteEscaped(w, text)
	w.WriteString(`</a>`)
}

// WriteContentTag writes <tag ...>body</tag>.
func WriteContentTag(w *bytes.Buffer, tag, body string, attrs ...Attr) {
	w.WriteByte('<')
	w.WriteString(tag)
	writeAttrs(w, attrs)
	w.WriteByte('>')
	WriteEscaped(w, body)
	w.WriteString(`</`)
	w.WriteString(tag)
	w.WriteByte('>')
}

func writeAttrs(w *bytes.Buffer, attrs []Attr) {
	for _, a := range attrs {
		if a.Key == "" {
			continue
		}
		w.WriteByte(' ')
		w.WriteString(a.Key)
		w.WriteString(`="`)
		WriteEscaped(w, a.Val)
		w.WriteByte('"')
	}
}

// WriteCSRFMetaTags writes Rails 8 csrf_meta_tags output.
func WriteCSRFMetaTags(w *bytes.Buffer, token string) {
	w.WriteString(`<meta name="csrf-param" content="authenticity_token" />`)
	w.WriteByte('\n')
	w.WriteString(`<meta name="csrf-token" content="`)
	WriteEscaped(w, token)
	w.WriteString(`" />`)
}

// SafeJoin joins non-empty escaped parts with sep.
func SafeJoin(w *bytes.Buffer, parts []string, sep string) {
	wrote := false
	for _, p := range parts {
		if p == "" {
			continue
		}
		if wrote {
			w.WriteString(sep)
		}
		WriteEscaped(w, p)
		wrote = true
	}
}

// DomID returns "<prefix>_<id>" matching Rails ActionView::RecordIdentifier#dom_id.
func DomID(prefix string, id int64) string {
	return prefix + "_" + strconv.FormatInt(id, 10)
}

// I18nStore holds flattened locale -> key -> translation template maps.
type I18nStore struct {
	DefaultLocale string
	Fallback      string
	Translations  map[string]map[string]string
}

// T looks up key in locale (falling back to DefaultLocale, Fallback, then defaultVal)
// and interpolates %{var} placeholders.
func (s *I18nStore) T(locale, key, defaultVal string, vars map[string]string) string {
	var tmpl string
	var ok bool
	if s != nil && s.Translations != nil {
		for _, loc := range []string{locale, s.DefaultLocale, s.Fallback} {
			if loc == "" {
				continue
			}
			if m := s.Translations[loc]; m != nil {
				if v, found := m[key]; found {
					tmpl = v
					ok = true
					break
				}
			}
		}
	}
	if !ok {
		if defaultVal != "" {
			tmpl = defaultVal
		} else {
			tmpl = key
		}
	}
	if len(vars) == 0 || !strings.Contains(tmpl, "%{") {
		return tmpl
	}
	for k, v := range vars {
		tmpl = strings.ReplaceAll(tmpl, "%{"+k+"}", v)
	}
	return tmpl
}

// DateAgo formats a timestamp as a concise relative string ("just now", "5m ago", etc.).
func DateAgo(t time.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}
