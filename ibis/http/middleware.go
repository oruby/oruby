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
// it returns ErrFallback so dynamic host lookups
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

// AllowedHost reports whether r.Host (ignoring port) is permitted by hosts.
// An empty hosts list permits any host.
func AllowedHost(r *http.Request, hosts []string) bool {
	if len(hosts) == 0 {
		return true
	}
	host := stripPort(r.Host)
	for _, allowed := range hosts {
		if strings.EqualFold(allowed, host) {
			return true
		}
	}
	return false
}

// RequestID ensures X-Request-Id is set on the response, preserving an incoming
// X-Request-Id header after Rails-compatible sanitization, or generating a UUID.
func RequestID() Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request, params Params) error {
			reqID := r.Header.Get("X-Request-Id")
			if strings.TrimSpace(reqID) == "" {
				var b [16]byte
				if _, err := rand.Read(b[:]); err == nil {
					b[6] = (b[6] & 0x0f) | 0x40
					b[8] = (b[8] & 0x3f) | 0x80
					encoded := hex.EncodeToString(b[:])
					reqID = encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:]
				}
			} else {
				var cleaned strings.Builder
				for _, c := range reqID {
					if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '@' {
						cleaned.WriteRune(c)
						if cleaned.Len() == 255 {
							break
						}
					}
				}
				reqID = cleaned.String()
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
