package view

import (
	"bytes"
	"strconv"
	"unicode/utf8"
)

// RailsLink preserves ActionView's attribute ordering for the supported
// link_to idiom.
func RailsLink(w *bytes.Buffer, text, href, class string) {
	w.WriteString("<a")
	if class != "" {
		writeAttrs(w, []Attr{{"class", class}})
	}
	writeAttrs(w, []Attr{{"href", href}})
	w.WriteByte('>')
	WriteEscaped(w, text)
	w.WriteString("</a>")
}

func RailsButton(w *bytes.Buffer, text, path, class, formClass, confirm, token string) {
	if formClass == "" {
		formClass = "button_to"
	}
	w.WriteString("<form")
	writeAttrs(w, []Attr{{"class", formClass}, {"method", "post"}, {"action", path}})
	w.WriteString(`><input type="hidden" name="_method" value="delete" /><button`)
	if class != "" {
		writeAttrs(w, []Attr{{"class", class}})
	}
	if confirm != "" {
		writeAttrs(w, []Attr{{"data-turbo-confirm", confirm}})
	}
	w.WriteString(` type="submit">`)
	WriteEscaped(w, text)
	w.WriteString("</button>")
	writeToken(w, token)
	w.WriteString("</form>")
}

func writeToken(w *bytes.Buffer, token string) {
	w.WriteString(`<input type="hidden" name="authenticity_token" value="`)
	WriteEscaped(w, token)
	w.WriteString(`" />`)
}

func RailsFormStart(w *bytes.Buffer, path, class, token string) {
	RailsModelFormStart(w, path, class, "post", token)
}

func RailsModelFormStart(w *bytes.Buffer, path, class, method, token string) {
	w.WriteString("<form")
	if class != "" {
		writeAttrs(w, []Attr{{"class", class}})
	}
	writeAttrs(w, []Attr{{"action", path}, {"accept-charset", "UTF-8"}, {"method", "post"}})
	w.WriteByte('>')
	if method == "patch" {
		w.WriteString(`<input type="hidden" name="_method" value="patch" />`)
	}
	writeToken(w, token)
}

func RailsFormLabel(w *bytes.Buffer, model, attribute, label, class string) {
	w.WriteString("<label")
	if class != "" {
		writeAttrs(w, []Attr{{"class", class}})
	}
	writeAttrs(w, []Attr{{"for", model + "_" + attribute}})
	w.WriteByte('>')
	WriteEscaped(w, label)
	w.WriteString("</label>")
}

func RailsFormInput(w *bytes.Buffer, model, attribute, class string) {
	RailsModelFormInput(w, model, attribute, class, "", false)
}

func RailsModelFormInput(w *bytes.Buffer, model, attribute, class, value string, present bool) {
	w.WriteString("<input")
	if class != "" {
		writeAttrs(w, []Attr{{"class", class}})
	}
	writeAttrs(w, []Attr{{"type", "text"}})
	if present {
		writeAttrs(w, []Attr{{"value", value}})
	}
	writeAttrs(w, []Attr{{"name", model + "[" + attribute + "]"}, {"id", model + "_" + attribute}})
	w.WriteString(" />")
}

func RailsFormTextarea(w *bytes.Buffer, model, attribute, class string, rows int) {
	RailsModelFormTextarea(w, model, attribute, class, "", rows)
}

func RailsModelFormTextarea(w *bytes.Buffer, model, attribute, class, value string, rows int) {
	w.WriteString("<textarea")
	writeAttrs(w, []Attr{{"rows", strconv.Itoa(rows)}})
	if class != "" {
		writeAttrs(w, []Attr{{"class", class}})
	}
	writeAttrs(w, []Attr{{"name", model + "[" + attribute + "]"}, {"id", model + "_" + attribute}})
	w.WriteString(">\n")
	WriteEscaped(w, value)
	w.WriteString("</textarea>")
}

func RailsFormSubmit(w *bytes.Buffer, label, class string) {
	w.WriteString("<input")
	writeAttrs(w, []Attr{{"type", "submit"}, {"name", "commit"}, {"value", label}})
	if class != "" {
		writeAttrs(w, []Attr{{"class", class}})
	}
	writeAttrs(w, []Attr{{"data-disable-with", label}})
	w.WriteString(" />")
}

func TurboStream(w *bytes.Buffer, signed string) {
	w.WriteString(`<turbo-cable-stream-source channel="Turbo::StreamsChannel" signed-stream-name="`)
	WriteEscaped(w, signed)
	w.WriteString(`"></turbo-cable-stream-source>`)
}

// WriteCSPMetaTag writes ActionView's <meta name="csp-nonce" ...> tag when nonce is non-empty.
func WriteCSPMetaTag(w *bytes.Buffer, nonce string) {
	if nonce == "" {
		return
	}
	w.WriteString(`<meta name="csp-nonce" content="`)
	WriteEscaped(w, nonce)
	w.WriteString(`" />`)
}

func Truncate(text string, length int) string {
	if utf8.RuneCountInString(text) <= length {
		return text
	}
	runes := 0
	for pos := range text {
		if runes == max(0, length-3) {
			return text[:pos] + "..."
		}
		runes++
	}
	return text
}

func Pluralize(count int, singular, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(count) + " " + plural
}
