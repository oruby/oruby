package http

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

// HostAuth returns middleware that validates r.Host (ignoring port) against
// allowedHosts. If allowedHosts is non-empty and the host is not in the list,
// it returns ErrFallback so dynamic host lookups (e.g. Branding.find_by_host)
// can run in Ruby.
func HostAuth(allowedHosts []string) Middleware {
	allowed := make(map[string]struct{}, len(allowedHosts))
	for _, h := range allowedHosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			allowed[h] = struct{}{}
		}
	}
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request, params Params) error {
			if len(allowed) > 0 {
				host := strings.ToLower(stripPort(r.Host))
				if _, ok := allowed[host]; !ok {
					return ErrFallback
				}
			}
			return next(w, r, params)
		}
	}
}

func stripPort(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

// RequestID ensures X-Request-Id is set on the response, preserving an incoming
// X-Request-Id header if present or generating a random 16-byte hex ID.
func RequestID() Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request, params Params) error {
			reqID := r.Header.Get("X-Request-Id")
			if reqID == "" {
				var b [16]byte
				if _, err := rand.Read(b[:]); err == nil {
					reqID = hex.EncodeToString(b[:])
				}
			}
			if reqID != "" {
				w.Header().Set("X-Request-Id", reqID)
			}
			return next(w, r, params)
		}
	}
}

// SecurityHeaders writes Rails 8 default security headers onto the response.
func SecurityHeaders() Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request, params Params) error {
			h := w.Header()
			h.Set("X-Frame-Options", "SAMEORIGIN")
			h.Set("X-XSS-Protection", "0")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Permitted-Cross-Domain-Policies", "none")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			return next(w, r, params)
		}
	}
}
