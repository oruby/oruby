package http

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const maxMutationBodyBytes = 1 << 20 // 1 MiB

// VerifyCSRF validates a Rails 8 masked global or per-form CSRF token against
// the decrypted session's 32-byte raw CSRF secret.
func (p *PageTokens) VerifyCSRF(token, path, method string) bool {
	if p == nil || token == "" {
		return false
	}
	var masked []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.StdEncoding, base64.URLEncoding} {
		masked, err = enc.DecodeString(token)
		if err == nil && len(masked) == 64 {
			break
		}
		masked = nil
	}
	if len(masked) != 64 {
		return false
	}
	var unmasked [32]byte
	for i := range 32 {
		unmasked[i] = masked[i] ^ masked[32+i]
	}
	formTarget := strings.TrimSuffix(path, "/") + "#" + strings.ToLower(method)
	for _, identifier := range []string{formTarget, "!real_csrf_token"} {
		mac := hmac.New(sha256.New, p.raw[:])
		mac.Write([]byte(identifier))
		if hmac.Equal(unmasked[:], mac.Sum(nil)) {
			return true
		}
	}
	return false
}

// ParseMutationForm validates a standard HTML form POST/PATCH/DELETE request
// (no Turbo Stream, no multipart/JSON, host allowlisted, <= 1 MiB body) and
// extracts the parsed form values and CSRF token.
func ParseMutationForm(r *http.Request, hosts []string) (url.Values, string, bool) {
	if r == nil || !AllowedHost(r, hosts) {
		return nil, "", false
	}
	if r.Header.Get("Turbo-Frame") != "" || strings.Contains(r.Header.Get("Accept"), "turbo-stream") {
		return nil, "", false
	}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if ct != "" && !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		return nil, "", false
	}
	var form url.Values
	if r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxMutationBodyBytes+1))
		if err != nil || len(body) > maxMutationBodyBytes {
			return nil, "", false
		}
		parsed, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, "", false
		}
		form = parsed
	} else {
		form = url.Values{}
	}
	token := form.Get("authenticity_token")
	if token == "" {
		token = r.Header.Get("X-CSRF-Token")
	}
	return form, token, token != ""
}

// ValidateString checks Rails ActiveModel presence, length (in Unicode runes),
// and inclusion constraints on a submitted string attribute.
func ValidateString(val string, presence bool, minLen, maxLen int, allow []string) bool {
	if presence && strings.TrimSpace(val) == "" {
		return false
	}
	if minLen > 0 || maxLen > 0 {
		n := utf8.RuneCountInString(val)
		if minLen > 0 && n < minLen {
			return false
		}
		if maxLen > 0 && n > maxLen {
			return false
		}
	}
	if len(allow) > 0 {
		matched := false
		for _, candidate := range allow {
			if val == candidate {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// WriteMutationRedirect writes a 303 See Other (or explicit status) redirect
// response with Rails-compatible security and runtime headers.
func WriteMutationRedirect(w http.ResponseWriter, r *http.Request, location string, status int, started time.Time) {
	if status == 0 {
		status = http.StatusSeeOther
	}
	h := w.Header()
	h.Set("Location", location)
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Runtime", strconv.FormatFloat(time.Since(started).Seconds(), 'f', 6, 64))
	if traceNative {
		h.Set("X-Ibis-Native", "1")
	}
	RequestID()(SecurityHeaders()(func(w http.ResponseWriter, _ *http.Request, _ Params) error {
		w.WriteHeader(status)
		return nil
	}))(w, r, Params{})
}
