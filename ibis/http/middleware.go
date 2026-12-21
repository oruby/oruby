package http

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
)

func matchStringHost(allowed, host string) bool {
	if strings.HasPrefix(allowed, ".") {
		domain := allowed[1:]
		return strings.EqualFold(host, domain) || (len(host) > len(allowed) && strings.EqualFold(host[len(host)-len(allowed):], allowed))
	}
	return strings.EqualFold(allowed, host)
}

// HostPolicy validates r.Host against Rails config.hosts entries (exact strings,
// leading-dot subdomain strings, RE2 regexps, and IP CIDRs). If a request does
// not match any static entry, Allows returns false so Rails can evaluate any
// dynamic Proc/PCRE rules or return 403.
type HostPolicy struct {
	hosts      []string
	patterns   []*regexp.Regexp
	cidrs      []netip.Prefix
	hasDynamic bool
}

// NewHostPolicy compiles a HostPolicy from extracted static host rules.
func NewHostPolicy(hosts, patterns, cidrs []string, hasDynamic bool) *HostPolicy {
	p := &HostPolicy{hasDynamic: hasDynamic}
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if h != "" {
			p.hosts = append(p.hosts, h)
		}
	}
	for _, pat := range patterns {
		if re, err := regexp.Compile(pat); err == nil {
			p.patterns = append(p.patterns, re)
		} else {
			p.hasDynamic = true
		}
	}
	for _, cidr := range cidrs {
		if pfx, err := netip.ParsePrefix(cidr); err == nil {
			p.cidrs = append(p.cidrs, pfx)
		} else {
			p.hasDynamic = true
		}
	}
	return p
}

// Allows reports whether r.Host matches the compiled host policy.
func (p *HostPolicy) Allows(r *http.Request) bool {
	if p == nil {
		return true
	}
	if len(p.hosts) == 0 && len(p.patterns) == 0 && len(p.cidrs) == 0 {
		return !p.hasDynamic
	}
	host := stripPort(r.Host)
	for _, h := range p.hosts {
		if matchStringHost(h, host) {
			return true
		}
	}
	for _, re := range p.patterns {
		if re.MatchString(host) {
			return true
		}
	}
	if len(p.cidrs) > 0 {
		rawIP := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if addr, err := netip.ParseAddr(rawIP); err == nil {
			for _, pfx := range p.cidrs {
				if pfx.Contains(addr) {
					return true
				}
			}
		}
	}
	return false
}

// HostAuth returns middleware that validates r.Host (ignoring port) against
// allowedHosts. If allowedHosts is non-empty and the host is not in the list,
// it returns ErrFallback so dynamic host lookups
// can run in Ruby.
func HostAuth(allowedHosts []string) Middleware {
	return HostAuthPolicy(NewHostPolicy(allowedHosts, nil, nil, false))
}

// HostAuthPolicy returns middleware that validates r.Host against policy.
func HostAuthPolicy(policy *HostPolicy) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request, params Params) error {
			if policy != nil && !policy.Allows(r) {
				return ErrFallback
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
		if matchStringHost(allowed, host) {
			return true
		}
	}
	return false
}

// HasCookie reports whether the request carries a Cookie named name.
func HasCookie(r *http.Request, name string) bool {
	if r == nil || name == "" {
		return false
	}
	for _, header := range r.Header.Values("Cookie") {
		cookies, err := http.ParseCookie(header)
		if err != nil {
			return true
		}
		for _, ck := range cookies {
			if ck.Name == name {
				return true
			}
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
