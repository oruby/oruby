package http

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math"
	"mime"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var traceNative = os.Getenv("ORUBY_IBIS_TRACE") == "1"

// PageTokens supplies Rails global/per-form CSRF tokens for a newly minted
// anonymous cookie session. Each occurrence has an independent random mask.
type wardenKey struct {
	id   int64
	salt string
}

type PageTokens struct {
	raw        [32]byte
	sessionIDs map[string]int64
	wardenKeys map[string]wardenKey
	cspNonce   string
}

// WardenKey returns the decoded (id, salt) tuple from a Devise/Warden session
// entry ("warden.user.<scope>.key") verified by CompiledPageSession.
func (p *PageTokens) WardenKey(scope string) (int64, string, bool) {
	if p == nil || len(p.wardenKeys) == 0 {
		return 0, "", false
	}
	wk, ok := p.wardenKeys[scope]
	return wk.id, wk.salt, ok
}

// VerifyWardenSalt checks a Devise session salt against the prefix of the
// stored encrypted_password (matching Devise's authenticatable_salt).
func VerifyWardenSalt(storedEncryptedPassword, sessionSalt string) bool {
	if len(sessionSalt) < 20 || len(storedEncryptedPassword) < len(sessionSalt) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(storedEncryptedPassword[:len(sessionSalt)]), []byte(sessionSalt)) == 1
}

// CSPNonce returns a lazily generated per-request Content-Security-Policy nonce
// encoded with standard base64 (matching Rails's SecureRandom.base64(16)).
func (p *PageTokens) CSPNonce() string {
	if p == nil {
		return ""
	}
	if p.cspNonce == "" {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			panic(err)
		}
		p.cspNonce = base64.StdEncoding.EncodeToString(b[:])
	}
	return p.cspNonce
}

// WriteCSPHeader writes the Content-Security-Policy (or Report-Only) header,
// substituting any "__IBIS_CSP_NONCE__" placeholder with tokens.CSPNonce().
func WriteCSPHeader(w http.ResponseWriter, headerName, headerValue string, tokens *PageTokens) {
	if headerName == "" || headerValue == "" {
		return
	}
	val := headerValue
	if strings.Contains(val, "__IBIS_CSP_NONCE__") {
		val = strings.ReplaceAll(val, "__IBIS_CSP_NONCE__", tokens.CSPNonce())
	}
	w.Header().Set(headerName, val)
}

// SessionInteger returns a session value verified by CompiledPageSession.
// Generated handlers request every key before using it as a SQL bind.
func (p *PageTokens) SessionInteger(key string) int64 { return p.sessionIDs[key] }

func (c *SessionCodec) MintPage() (string, *PageTokens, error) {
	cookie, token, err := c.Mint()
	if err != nil {
		return "", nil, err
	}
	masked, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return "", nil, err
	}
	p := &PageTokens{}
	for i := range p.raw {
		p.raw[i] = masked[i] ^ masked[i+32]
	}
	return cookie, p, nil
}

// PageSession accepts a fresh request or a Rails session containing only the
// anonymous session ID and CSRF token. Flash and arbitrary session data are
// handled by Rails. An existing valid session needs no replacement cookie.
func (c *SessionCodec) PageSession(r *http.Request) (string, *PageTokens, error) {
	return c.pageSession(r, false, nil)
}

// CompiledPageSession is for generated routes whose callbacks and rendering
// have been checked for session and cookie dependencies. Preserve the entire
// existing session cookie. Flash and unsupported authentication states still
// need Rails to process the request.
func (c *SessionCodec) CompiledPageSession(r *http.Request, requiredKeys ...string) (string, *PageTokens, error) {
	return c.pageSession(r, true, requiredKeys)
}

func (c *SessionCodec) pageSession(r *http.Request, independent bool, requiredKeys []string) (string, *PageTokens, error) {
	var value string
	found := false
	for _, header := range r.Header.Values("Cookie") {
		// Go's cookie parser accepts quoted values and whitespace that Rack
		// would retain in the key/value. Authentication must use the same
		// session bytes Rails sees.
		cookies, err := http.ParseCookie(header)
		if err != nil {
			return "", nil, ErrFallback
		}
		remaining := header
		for _, ck := range cookies {
			part, rest, _ := strings.Cut(remaining, ";")
			remaining = rest
			if ck.Name == c.cookieName {
				name, rawValue, ok := strings.Cut(strings.TrimLeft(part, " "), "=")
				if found || !ok || name != ck.Name || rawValue != ck.Value {
					return "", nil, ErrFallback
				}
				value, found = ck.Value, true
			} else if !independent && !ignorableCookie(ck.Name) {
				return "", nil, ErrFallback
			}
		}
	}
	if !found {
		if len(requiredKeys) != 0 {
			return "", nil, ErrFallback
		}
		return c.MintPage()
	}
	session, err := c.decrypt(value, true)
	if err != nil || (!independent && len(session) != 2) {
		return "", nil, ErrFallback
	}
	if _, hasFlash := session["flash"]; hasFlash {
		return "", nil, ErrFallback
	}
	var ids map[string]int64
	if len(requiredKeys) != 0 {
		ids = make(map[string]int64, len(requiredKeys))
	}
	for _, key := range requiredKeys {
		// A positive integer ID is truthy in Ruby. For all other values,
		// including nil, false and noninteger IDs, execute the real callback.
		id, ok := session[key].(float64)
		if !ok || id <= 0 || id >= 1<<53 || math.Trunc(id) != id {
			return "", nil, ErrFallback
		}
		ids[key] = int64(id)
	}
	id, ok := session["session_id"].(string)
	if !ok || len(id) != 32 {
		return "", nil, ErrFallback
	}
	raw, ok := session["_csrf_token"].(string)
	if !ok {
		return "", nil, ErrFallback
	}
	data, err := decodeBase64Flexible(raw)
	if err != nil || len(data) != 32 {
		return "", nil, ErrFallback
	}
	var wardenKeys map[string]wardenKey
	if independent {
		for k, v := range session {
			if strings.HasPrefix(k, "warden.user.") && strings.HasSuffix(k, ".key") {
				scope := strings.TrimSuffix(strings.TrimPrefix(k, "warden.user."), ".key")
				if scope == "" {
					continue
				}
				arr, ok := v.([]any)
				if !ok || len(arr) != 2 {
					continue
				}
				idArr, ok := arr[0].([]any)
				if !ok || len(idArr) != 1 {
					continue
				}
				id, ok := idArr[0].(float64)
				if !ok || id <= 0 || id >= 1<<53 || math.Trunc(id) != id {
					continue
				}
				salt, ok := arr[1].(string)
				if !ok || salt == "" {
					continue
				}
				if wardenKeys == nil {
					wardenKeys = make(map[string]wardenKey)
				}
				wardenKeys[scope] = wardenKey{id: int64(id), salt: salt}
			}
		}
	}
	p := &PageTokens{sessionIDs: ids, wardenKeys: wardenKeys}
	copy(p.raw[:], data)
	return "", p, nil
}

// IgnoredCookiePrefixes lists cookie name prefixes that client-side scripts
// set and Rails never reads (analytics), so they do not force a fallback.
var IgnoredCookiePrefixes = []string{"_ga", "_gid", "_gcl_", "_fbp", "_hjSession", "_hjid"}

func ignorableCookie(name string) bool {
	for _, p := range IgnoredCookiePrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func (p *PageTokens) token(identifier string) string {
	mac := hmac.New(sha256.New, p.raw[:])
	mac.Write([]byte(identifier))
	raw := mac.Sum(nil)
	var masked [64]byte
	if _, err := rand.Read(masked[:32]); err != nil {
		panic(err) // Go's crypto/rand.Read guarantees success or process termination.
	}
	for i := range 32 {
		masked[32+i] = masked[i] ^ raw[i]
	}
	return base64.RawURLEncoding.EncodeToString(masked[:])
}

func (p *PageTokens) Global() string { return p.token("!real_csrf_token") }

func (p *PageTokens) Form(path, method string) string {
	return p.token(strings.TrimSuffix(path, "/") + "#" + strings.ToLower(method))
}

// TurboSigner implements Turbo's default JSON/SHA256 stream verifier, with
// the key derived at runtime from the application secret.
type TurboSigner struct{ key []byte }

func NewTurboSigner(secret string, iterations int) (*TurboSigner, error) {
	key, err := pbkdf2.Key(sha256.New, secret, []byte("turbo/signed_stream_verifier_key"), iterations, 64)
	if err != nil {
		return nil, err
	}
	return &TurboSigner{key: key}, nil
}

func (s *TurboSigner) Sign(name string) string {
	data, _ := json.Marshal(name)
	encoded := base64.StdEncoding.EncodeToString(data)
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(encoded))
	return encoded + "--" + hex.EncodeToString(mac.Sum(nil))
}

// AnonymousHTML matches the narrow request shape supported by the initial
// native page lowering. Complex sessions, browser restrictions, conditional
// requests, and Turbo frame navigation continue through Rails.
func AnonymousHTML(r *http.Request, hosts []string, allowModern bool) bool {
	return anonymousRequest(r, hosts, allowModern, false) && acceptsHTML(r.Header.Get("Accept"))
}

// AnonymousJSON recognizes explicitly formatted JSON requests. Restrict
// request origins to ordinary direct HTTP hosts so Rails URL helpers agree.
func AnonymousJSON(r *http.Request, hosts []string, allowModern bool) bool {
	return anonymousJSON(r, hosts, allowModern, false)
}

func AnonymousHTMLQuery(r *http.Request, hosts []string, allowModern bool) bool {
	return anonymousRequest(r, hosts, allowModern, true) && acceptsHTML(r.Header.Get("Accept"))
}

func AnonymousJSONQuery(r *http.Request, hosts []string, allowModern bool) bool {
	return anonymousJSON(r, hosts, allowModern, true)
}

func anonymousJSON(r *http.Request, hosts []string, allowModern, allowQuery bool) bool {
	if !anonymousRequest(r, hosts, allowModern, allowQuery) || r.TLS != nil || !jsonHost.MatchString(r.Host) || strings.HasSuffix(r.Host, ":80") {
		return false
	}
	accept := r.Header.Get("Accept")
	return accept == "application/json" || acceptsHTML(accept)
}

var jsonHost = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?$`)

func PollRequest(r *http.Request) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery ||
		(r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/")) || strings.Contains(r.URL.Path, "//") || r.ContentLength != 0 {
		return false
	}
	for name := range r.Header {
		switch strings.ToUpper(strings.ReplaceAll(name, "_", "-")) {
		case "AUTHORIZATION", "X-HTTP-AUTHORIZATION", "REDIRECT-X-HTTP-AUTHORIZATION",
			"X-FORWARDED-HOST", "X-FORWARDED-PROTO", "ORIGIN", "X-HTTP-METHOD-OVERRIDE",
			"RANGE", "TURBO-FRAME", "IF-MODIFIED-SINCE", "IF-MATCH", "IF-UNMODIFIED-SINCE":
			return false
		}
	}
	return true
}

func anonymousRequest(r *http.Request, hosts []string, allowModern, allowQuery bool) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || (!allowQuery && r.URL.RawQuery != "") || r.URL.RawPath != "" || r.URL.ForceQuery ||
		(r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/")) || strings.Contains(r.URL.Path, "//") || r.ContentLength != 0 {
		return false
	}
	for _, name := range []string{"Authorization", "Turbo-Frame", "If-Modified-Since", "If-Match", "If-Unmodified-Since", "Range", "X-Forwarded-Host", "X-Forwarded-Proto", "Origin", "X-HTTP-Method-Override", "X-Requested-With"} {
		if r.Header.Get(name) != "" {
			return false
		}
	}
	if ua := r.UserAgent(); ua != "" && (!allowModern || !modernBrowser(ua)) {
		return false
	}
	if len(hosts) > 0 {
		return AllowedHost(r, hosts)
	}
	return true
}

// RequestHost admits the common Rails request.host form on direct HTTP
// requests. The ordinary host middleware guard has already checked access.
func RequestHost(r *http.Request) (string, bool) {
	if !jsonHost.MatchString(r.Host) {
		return "", false
	}
	for name := range r.Header {
		if strings.EqualFold(strings.ReplaceAll(name, "_", "-"), "X-Forwarded-Host") {
			return "", false
		}
	}
	return stripPort(r.Host), true
}

// BrowserAuthenticationRequest restricts an HTML route whose Rails callback
// can select API credentials. Replay the complete Ruby callback whenever a
// request could have API format, content type or authorization information.
func BrowserAuthenticationRequest(r *http.Request) bool {
	if len(r.Header.Values("Accept")) > 1 || strings.Contains(r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:], ".") {
		return false
	}
	switch r.Header.Get("Accept") {
	case "", "*/*", "text/html", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8":
	default:
		accept := r.Header.Get("Accept")
		if !acceptsHTML(accept) {
			return false
		}
		for _, part := range strings.Split(accept, ",")[1:] {
			mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(part))
			if err != nil {
				return false
			}
			switch mediaType {
			case "text/html", "application/xhtml+xml", "application/xml", "text/xml", "image/avif", "image/webp", "image/apng", "application/signed-exchange", "*/*":
			default:
				return false
			}
		}
	}
	for name := range r.Header {
		switch strings.ToUpper(strings.ReplaceAll(name, "_", "-")) {
		case "AUTHORIZATION", "X-HTTP-AUTHORIZATION", "REDIRECT-X-HTTP-AUTHORIZATION", "CONTENT-TYPE", "X-REQUESTED-WITH":
			return false
		}
	}
	return true
}

func acceptsHTML(accept string) bool {
	if accept == "" || accept == "*/*" || accept == "text/html" {
		return true
	}
	parts := strings.Split(accept, ",")
	if len(parts) < 2 || strings.TrimSpace(parts[0]) != "text/html" {
		return false
	}
	for _, part := range parts[1:] {
		_, params, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err != nil {
			return false
		}
		if q, ok := params["q"]; ok {
			value, err := strconv.ParseFloat(q, 64)
			if err != nil || math.IsNaN(value) || value < 0 || value > 1 {
				return false
			}
		}
	}
	return true
}

var (
	chromeUA  = regexp.MustCompile(`^Mozilla/5\.0 \([^)]*\) AppleWebKit/[0-9.]+ \(KHTML, like Gecko\) Chrome/([0-9]+)\.[0-9.]+ Safari/[0-9.]+$`)
	firefoxUA = regexp.MustCompile(`^Mozilla/5\.0 \([^)]*\) Gecko/[0-9.]+ Firefox/([0-9]+)\.[0-9.]+$`)
	safariUA  = regexp.MustCompile(`^Mozilla/5\.0 \([^)]*\) AppleWebKit/[0-9.]+ \(KHTML, like Gecko\) Version/([0-9]+)\.([0-9.]+) Safari/[0-9.]+$`)
)

// Recognize the ordinary desktop forms covered by the captured Rails 8.1
// :modern browser policy. Other user agents are delegated to Rails' parser.
func modernBrowser(ua string) bool {
	for _, rule := range []struct {
		pattern *regexp.Regexp
		minimum int
	}{{chromeUA, 120}, {firefoxUA, 121}} {
		if match := rule.pattern.FindStringSubmatch(ua); len(match) == 2 {
			major, err := strconv.Atoi(match[1])
			return err == nil && major >= rule.minimum
		}
	}
	if match := safariUA.FindStringSubmatch(ua); len(match) == 3 {
		major, majorErr := strconv.Atoi(match[1])
		minor, minorErr := strconv.Atoi(strings.SplitN(match[2], ".", 2)[0])
		return majorErr == nil && minorErr == nil && (major > 17 || (major == 17 && minor >= 2))
	}
	return false
}

// WritePage commits the fully rendered response. Fallible data access and
// rendering take place before this call so Rails can handle fallback cleanly.
func WritePage(w http.ResponseWriter, r *http.Request, cookie, preloads string, body []byte, started time.Time) {
	writePage(w, r, cookie, preloads, "text/html; charset=utf-8", body, started)
}

// WriteHealth writes Rails's /up health-check response with X-Ibis-Native when tracing.
func WriteHealth(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "max-age=0, private, must-revalidate")
	h.Set("Vary", "Accept, X-Requested-With")
	if traceNative {
		h.Set("X-Ibis-Native", "1")
	}
	RequestID()(SecurityHeaders()(func(w http.ResponseWriter, r *http.Request, _ Params) error {
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte(`<!DOCTYPE html><html><body style="background-color: green"></body></html>`))
		}
		return nil
	}))(w, r, Params{})
}

func WriteJSONPage(w http.ResponseWriter, r *http.Request, body []byte, started time.Time) {
	writePage(w, r, "", "", "application/json; charset=utf-8", body, started)
}

// WritePollJSON writes a conditional JSON polling response with Rails-compatible
// ETag (SHA-256[:16] of the raw ETag string), Cache-Control, and 304 handling.
func WritePollJSON(w http.ResponseWriter, r *http.Request, rawETag, cacheControl string, count, maxID int64, started time.Time) {
	h := w.Header()
	if cacheControl != "" {
		h.Set("Cache-Control", cacheControl)
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	h.Set("Vary", "Accept, X-Requested-With")
	sum := sha256.Sum256([]byte(rawETag))
	etag := `W/"` + hex.EncodeToString(sum[:16]) + `"`
	h.Set("ETag", etag)
	h.Set("X-Runtime", strconv.FormatFloat(time.Since(started).Seconds(), 'f', 6, 64))
	if traceNative {
		h.Set("X-Ibis-Native", "1")
	}
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		Stats.NotModified.Add(1)
		RequestID()(SecurityHeaders()(func(w http.ResponseWriter, _ *http.Request, _ Params) error {
			w.WriteHeader(http.StatusNotModified)
			return nil
		}))(w, r, Params{})
		return
	}
	body := []byte(`{"unread":` + strconv.FormatBool(count > 0) + `,"count":` + strconv.FormatInt(count, 10) + `,"last_id":` + strconv.FormatInt(maxID, 10) + `}`)
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	RequestID()(SecurityHeaders()(func(w http.ResponseWriter, r *http.Request, _ Params) error {
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
		return nil
	}))(w, r, Params{})
}

func etagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "" || etag == "" {
		return false
	}
	target := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(ifNoneMatch, ",") {
		cand := strings.TrimSpace(part)
		if cand == "*" {
			return true
		}
		if strings.TrimPrefix(cand, "W/") == target {
			return true
		}
	}
	return false
}

func writePage(w http.ResponseWriter, r *http.Request, cookie, preloads, contentType string, body []byte, started time.Time) {
	h := w.Header()
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "max-age=0, private, must-revalidate")
	}
	if contentType == "text/html; charset=utf-8" {
		h.Set("Vary", "Accept, X-Requested-With")
	}
	digest := sha256.Sum256(body)
	etag := `W/"` + hex.EncodeToString(digest[:16]) + `"`
	h.Set("ETag", etag)
	if preloads != "" {
		h.Set("Link", preloads)
	}
	h.Set("X-Runtime", strconv.FormatFloat(time.Since(started).Seconds(), 'f', 6, 64))
	if traceNative {
		h.Set("X-Ibis-Native", "1")
	}
	if cookie != "" {
		h.Add("Set-Cookie", cookie)
	}
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		Stats.NotModified.Add(1)
		RequestID()(SecurityHeaders()(func(w http.ResponseWriter, _ *http.Request, _ Params) error {
			w.WriteHeader(http.StatusNotModified)
			return nil
		}))(w, r, Params{})
		return
	}
	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	RequestID()(SecurityHeaders()(func(w http.ResponseWriter, r *http.Request, _ Params) error {
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
		return nil
	}))(w, r, Params{})
}
