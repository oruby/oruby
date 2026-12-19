package http

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// QueryValues admits only a flat set of the scalar parameters consumed by
// the generated query. Rails handles missing keys, ambiguous duplicate or
// nested keys, invalid encoding and other request shapes.
func QueryValues(r *http.Request, keys ...string) (url.Values, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(values) != len(keys) {
		return nil, false
	}
	for _, key := range keys {
		entries := values[key]
		if len(entries) != 1 || !utf8.ValidString(entries[0]) ||
			strings.TrimSpace(entries[0]) == "" || strings.ContainsRune(entries[0], 0) {
			return nil, false
		}
	}
	return values, true
}

// QueryInteger accepts canonical decimal integers common to Rails' integer
// casts and Ruby String#to_i. Other spellings retain Ruby's full semantics.
func QueryInteger(value string, nonnegative bool) (int64, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil && (!nonnegative || n >= 0) && strconv.FormatInt(n, 10) == value
}
