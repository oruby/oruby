package view

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// WriteJSONString uses the standard JSON encoder's HTML and JS-separator
// escaping, matching Rails' default ActiveSupport JSON configuration.
func WriteJSONString(w *bytes.Buffer, value string, escapeJS bool) {
	encoded, _ := json.Marshal(value)
	if escapeJS || !strings.ContainsAny(value, "\u2028\u2029") {
		w.Write(encoded)
		return
	}
	// Go always escapes these separators. Rails 8.1 can leave them
	// unescaped. Skip escaped backslashes so literal "\u2028" stays literal.
	for i := 0; i < len(encoded); i++ {
		if encoded[i] == '\\' && i+1 < len(encoded) {
			if bytes.HasPrefix(encoded[i:], []byte(`\u2028`)) {
				w.WriteRune('\u2028')
				i += 5
				continue
			}
			if bytes.HasPrefix(encoded[i:], []byte(`\u2029`)) {
				w.WriteRune('\u2029')
				i += 5
				continue
			}
			w.WriteByte(encoded[i])
			i++
		}
		w.WriteByte(encoded[i])
	}
}

// WriteJSONTime matches Rails' default ISO 8601 millisecond precision for UTC.
func WriteJSONTime(w *bytes.Buffer, value time.Time) {
	w.WriteByte('"')
	w.WriteString(value.UTC().Format("2006-01-02T15:04:05.000Z"))
	w.WriteByte('"')
}
