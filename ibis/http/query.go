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

// QueryCondition describes the proved result of a Rails blank?/present?
// branch. A missing key and an empty or ASCII-whitespace-only value are blank.
type QueryCondition struct {
	Name    string
	Present bool
}

type QueryVariant struct {
	Required   []string
	Optional   []string
	Conditions []QueryCondition
	Handler    HandlerFunc
}

// QueryValues returns the once-parsed query of a selected generated variant.
func (p Params) QueryValues() url.Values { return p.query }

// QueryVariants selects exactly one compiled SQL shape before invoking any
// database or authentication code.
func QueryVariants(variants ...QueryVariant) HandlerFunc {
	if len(variants) == 0 || len(variants[0].Conditions) > 6 {
		return func(http.ResponseWriter, *http.Request, Params) error { return ErrFallback }
	}
	keys := make([]string, len(variants[0].Conditions))
	for i, condition := range variants[0].Conditions {
		keys[i] = condition.Name
	}
	// Every generated variant uses the same ordered predicates. Index the
	// handlers by their outcomes once, before accepting requests.
	byMask := make([]*QueryVariant, 1<<len(keys))
	for i := range variants {
		variant := &variants[i]
		if len(variant.Conditions) != len(keys) {
			continue
		}
		mask, valid := 0, true
		for j, condition := range variant.Conditions {
			valid = valid && condition.Name == keys[j]
			if condition.Present {
				mask |= 1 << j
			}
		}
		if valid && byMask[mask] == nil {
			byMask[mask] = variant
		}
	}
	return func(w http.ResponseWriter, r *http.Request, params Params) error {
		values, ok := scalarQueryValues(r)
		if !ok {
			return ErrFallback
		}
		mask := 0
		for i, key := range keys {
			present, known := queryPresence(values.Get(key))
			if !known {
				return ErrFallback
			}
			if present {
				mask |= 1 << i
			}
		}
		variant := byMask[mask]
		if variant == nil || !variant.matches(values) {
			return ErrFallback
		}
		params.query = values
		return variant.Handler(w, r, params)
	}
}

func (v QueryVariant) matches(values url.Values) bool {
	for key := range values {
		known := false
		for _, required := range v.Required {
			known = known || required == key
		}
		for _, optional := range v.Optional {
			known = known || optional == key
		}
		for _, condition := range v.Conditions {
			known = known || condition.Name == key
		}
		if !known {
			return false
		}
	}
	for _, key := range v.Required {
		if !values.Has(key) || strings.TrimSpace(values.Get(key)) == "" {
			return false
		}
	}
	return true
}

func queryPresence(value string) (present, known bool) {
	// Rails treats ASCII whitespace as blank. A visible ASCII character
	// proves presence even alongside Unicode. Leave Unicode-only ambiguous
	// whitespace classification to the application's original predicate.
	uncertain := false
	for _, r := range value {
		if r >= 128 {
			uncertain = true
		} else if !strings.ContainsRune(" \t\r\n\v\f", r) {
			return true, true
		}
	}
	return false, !uncertain
}

// QueryValuesWithOptional applies the same flat scalar proof to required
// SQL inputs and optional request-context inputs.
func QueryValuesWithOptional(r *http.Request, required, optional []string) (url.Values, bool) {
	values, ok := scalarQueryValues(r)
	if !ok || !(QueryVariant{Required: required, Optional: optional}).matches(values) {
		return nil, false
	}
	return values, true
}

func scalarQueryValues(r *http.Request) (url.Values, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, false
	}
	for _, entries := range values {
		if len(entries) != 1 || !utf8.ValidString(entries[0]) || strings.ContainsRune(entries[0], 0) {
			return nil, false
		}
	}
	return values, true
}

// SelectLocale evaluates the conventional requested-locale/persisted-language
// precedence without mutating shared I18n state. The generated renderer
// separately restricts selection to its captured translations.
func SelectLocale(requested, account, fallback string, allowed []string) (string, bool) {
	if allowed != nil {
		for _, locale := range allowed {
			if requested == locale {
				return requested, true
			}
		}
	} else {
		present, known := queryPresence(requested)
		if !known {
			return "", false
		}
		if present {
			return requested, true
		}
	}
	present, known := queryPresence(account)
	if !known {
		return "", false
	}
	if present {
		return account, true
	}
	return fallback, true
}
