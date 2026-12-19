package http

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultEncryptedCookieSalt = "authenticated encrypted cookie"
	defaultSignedCookieSalt    = "signed cookie"
	defaultCookieIterations    = 1000
)

// DeriveSecretKeyBase returns SECRET_KEY_BASE from the environment, or from
// tmp/local_secret.txt if present (Rails 8 local_secret), or if
// SECRET_KEY_BASE_DUMMY is set, derives Rails' deterministic dummy key.
func DeriveSecretKeyBase(appModuleName string) string {
	if v := os.Getenv("SECRET_KEY_BASE"); v != "" {
		return v
	}
	if b, err := os.ReadFile("tmp/local_secret.txt"); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			return s
		}
	}
	if os.Getenv("SECRET_KEY_BASE_DUMMY") != "" {
		name := appModuleName
		if name == "" {
			name = "Rails"
		}
		sum := md5.Sum([]byte(name + "::Application"))
		return hex.EncodeToString(sum[:])
	}
	return ""
}

// SessionConfig configures a Rails 8 ActionDispatch::Session::CookieStore codec.
type SessionConfig struct {
	SecretKeyBase string
	CookieName    string
	CookieAttrs   string
	Salt          string
	Iterations    int
}

// SessionCodec mints and decrypts Rails 8 AES-256-GCM encrypted session cookies
// and matching 88-byte masked CSRF tokens.
type SessionCodec struct {
	aead        cipher.AEAD
	cookieName  string
	cookieAttrs string
}

// NewSessionCodec derives the AES-256-GCM key once from SecretKeyBase.
func NewSessionCodec(cfg SessionConfig) (*SessionCodec, error) {
	if cfg.SecretKeyBase == "" {
		return nil, errors.New("ibis/http: SecretKeyBase is required")
	}
	salt := cfg.Salt
	if salt == "" {
		salt = defaultEncryptedCookieSalt
	}
	iter := cfg.Iterations
	if iter <= 0 {
		iter = defaultCookieIterations
	}
	key, err := pbkdf2.Key(sha256.New, cfg.SecretKeyBase, []byte(salt), iter, 32)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: derive session key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: create AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: create GCM: %w", err)
	}
	attrs := cfg.CookieAttrs
	if attrs == "" {
		attrs = "path=/; httponly; samesite=lax"
	}
	return &SessionCodec{
		aead:        aead,
		cookieName:  cfg.CookieName,
		cookieAttrs: attrs,
	}, nil
}

type railsEnvelope struct {
	Rails railsEnvelopeInner `json:"_rails"`
}

type railsEnvelopeInner struct {
	Message string  `json:"message"`
	Exp     *string `json:"exp"`
	Pur     string  `json:"pur"`
}

// Mint generates a fresh Rails 8 encrypted session Set-Cookie header value and
// a matching 88-byte masked CSRF token.
func (c *SessionCodec) Mint() (setCookieHeader string, maskedCSRF string, err error) {
	if c.cookieName == "" {
		return "", "", errors.New("ibis/http: session cookie name not configured")
	}
	var randBuf [16 + 32 + 32 + 12]byte
	if _, err := rand.Read(randBuf[:]); err != nil {
		return "", "", err
	}
	sidBytes := randBuf[:16]
	rawCSRF := randBuf[16:48]
	pad := randBuf[48:80]
	iv := randBuf[80:92]

	var innerBuf [109]byte
	copy(innerBuf[:15], `{"session_id":"`)
	hex.Encode(innerBuf[15:47], sidBytes)
	copy(innerBuf[47:64], `","_csrf_token":"`)
	base64.RawURLEncoding.Encode(innerBuf[64:107], rawCSRF)
	copy(innerBuf[107:109], `"}`)

	var ptStack [384]byte
	pt := ptStack[:0]
	pt = append(pt, `{"_rails":{"message":"`...)
	msgOff := len(pt)
	pt = pt[:msgOff+148]
	base64.StdEncoding.Encode(pt[msgOff:msgOff+148], innerBuf[:])
	pt = append(pt, `","exp":null,"pur":"cookie.`...)
	pt = append(pt, c.cookieName...)
	pt = append(pt, `"}}`...)

	var sealedStack [512]byte
	sealed := c.aead.Seal(sealedStack[:0], iv, pt, nil)
	tagOffset := len(sealed) - c.aead.Overhead()
	ct := sealed[:tagOffset]
	tag := sealed[tagOffset:]

	ctLen := base64.StdEncoding.EncodedLen(len(ct))
	ivLen := base64.StdEncoding.EncodedLen(len(iv))
	tagLen := base64.StdEncoding.EncodedLen(len(tag))
	rawCookie := make([]byte, ctLen+2+ivLen+2+tagLen)
	base64.StdEncoding.Encode(rawCookie[:ctLen], ct)
	rawCookie[ctLen] = '-'
	rawCookie[ctLen+1] = '-'
	base64.StdEncoding.Encode(rawCookie[ctLen+2:ctLen+2+ivLen], iv)
	rawCookie[ctLen+2+ivLen] = '-'
	rawCookie[ctLen+2+ivLen+1] = '-'
	base64.StdEncoding.Encode(rawCookie[ctLen+2+ivLen+2:], tag)

	var outStack [768]byte
	out := outStack[:0]
	out = append(out, c.cookieName...)
	out = append(out, '=')
	for _, b := range rawCookie {
		switch b {
		case '+':
			out = append(out, '%', '2', 'B')
		case '/':
			out = append(out, '%', '2', 'F')
		case '=':
			out = append(out, '%', '3', 'D')
		default:
			out = append(out, b)
		}
	}
	if c.cookieAttrs != "" {
		out = append(out, ';', ' ')
		out = append(out, c.cookieAttrs...)
	}

	maskedCSRF, err = maskRawCSRF(rawCSRF, pad)
	if err != nil {
		return "", "", err
	}
	return string(out), maskedCSRF, nil
}

// MaskCSRFToken masks a base64-encoded 32-byte raw CSRF token into an 88-byte
// masked CSRF token.
func (c *SessionCodec) MaskCSRFToken(rawCSRFToken string) (string, error) {
	if rawCSRFToken == "" {
		return "", errors.New("ibis/http: empty raw CSRF token")
	}
	rawBytes, err := decodeBase64Flexible(rawCSRFToken)
	if err != nil {
		return "", fmt.Errorf("ibis/http: decode raw CSRF token: %w", err)
	}
	if len(rawBytes) != 32 {
		return "", fmt.Errorf("ibis/http: unexpected raw CSRF token length %d", len(rawBytes))
	}
	var pad [32]byte
	if _, err := rand.Read(pad[:]); err != nil {
		return "", err
	}
	return maskRawCSRF(rawBytes, pad[:])
}

func maskRawCSRF(rawCSRF, pad []byte) (string, error) {
	var maskedRaw [64]byte
	copy(maskedRaw[:32], pad[:32])
	for i := 0; i < 32; i++ {
		maskedRaw[32+i] = pad[i] ^ rawCSRF[i]
	}
	var maskedBuf [88]byte
	base64.StdEncoding.Encode(maskedBuf[:], maskedRaw[:])
	return string(maskedBuf[:]), nil
}

// Decrypt decrypts and parses a Rails 8 encrypted session cookie value.
func (c *SessionCodec) Decrypt(cookieValue string) (map[string]any, error) {
	return c.decrypt(cookieValue, false)
}

func (c *SessionCodec) decrypt(cookieValue string, requirePurpose bool) (map[string]any, error) {
	decoded, err := url.QueryUnescape(cookieValue)
	if err != nil {
		decoded = cookieValue
	}
	parts := strings.Split(decoded, "--")
	if len(parts) != 3 {
		return nil, errors.New("ibis/http: invalid encrypted cookie format")
	}
	ct, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("ibis/http: decode ciphertext: %w", err)
	}
	iv, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("ibis/http: decode iv: %w", err)
	}
	tag, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("ibis/http: decode tag: %w", err)
	}
	if len(iv) != c.aead.NonceSize() || len(tag) != c.aead.Overhead() {
		return nil, errors.New("ibis/http: invalid encrypted cookie nonce or tag")
	}
	sealed := make([]byte, len(ct)+len(tag))
	copy(sealed, ct)
	copy(sealed[len(ct):], tag)

	plaintext, err := c.aead.Open(nil, iv, sealed, nil)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: decrypt cookie: %w", err)
	}
	var env railsEnvelope
	if err := json.Unmarshal(plaintext, &env); err != nil {
		return nil, fmt.Errorf("ibis/http: unmarshal envelope: %w", err)
	}
	if c.cookieName != "" && (requirePurpose || env.Rails.Pur != "") && env.Rails.Pur != "cookie."+c.cookieName {
		return nil, fmt.Errorf("ibis/http: cookie purpose mismatch: %q", env.Rails.Pur)
	}
	if env.Rails.Exp != nil {
		expiry, err := time.Parse(time.RFC3339Nano, *env.Rails.Exp)
		if err != nil || !time.Now().Before(expiry) {
			return nil, errors.New("ibis/http: expired or invalid encrypted cookie")
		}
	}
	msgBytes, err := base64.StdEncoding.DecodeString(env.Rails.Message)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: decode message: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(msgBytes, &out); err != nil {
		return nil, fmt.Errorf("ibis/http: unmarshal session payload: %w", err)
	}
	return out, nil
}

// EnsureCSRF reads the session cookie from r to extract & mask its CSRF token,
// or mints a fresh session cookie + Set-Cookie header on w if absent/invalid.
func (c *SessionCodec) EnsureCSRF(w http.ResponseWriter, r *http.Request) (string, error) {
	if c == nil {
		return "", errors.New("ibis/http: SessionCodec is nil")
	}
	if c.cookieName != "" {
		if ck, err := r.Cookie(c.cookieName); err == nil && ck.Value != "" {
			if sess, err := c.Decrypt(ck.Value); err == nil {
				if raw, ok := sess["_csrf_token"].(string); ok && raw != "" {
					if masked, err := c.MaskCSRFToken(raw); err == nil {
						return masked, nil
					}
				}
			}
		}
	}
	setCookie, masked, err := c.Mint()
	if err != nil {
		return "", err
	}
	w.Header().Add("Set-Cookie", setCookie)
	return masked, nil
}

func decodeBase64Flexible(s string) ([]byte, error) {
	if strings.ContainsAny(s, "-_") {
		return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	}
	if len(s)%4 != 0 {
		return base64.RawStdEncoding.DecodeString(s)
	}
	return base64.StdEncoding.DecodeString(s)
}

// SignedCookieConfig configures a Rails 8 ActiveSupport::MessageVerifier.
type SignedCookieConfig struct {
	SecretKeyBase string
	Salt          string
	Iterations    int
}

// SignedCookieVerifier verifies Rails 8 signed cookies (e.g. cookies.signed[:session_id]).
type SignedCookieVerifier struct {
	key []byte
}

// NewSignedCookieVerifier derives the 64-byte HMAC key once from SecretKeyBase.
func NewSignedCookieVerifier(cfg SignedCookieConfig) (*SignedCookieVerifier, error) {
	if cfg.SecretKeyBase == "" {
		return nil, errors.New("ibis/http: SecretKeyBase is required")
	}
	salt := cfg.Salt
	if salt == "" {
		salt = defaultSignedCookieSalt
	}
	iter := cfg.Iterations
	if iter <= 0 {
		iter = defaultCookieIterations
	}
	key, err := pbkdf2.Key(sha256.New, cfg.SecretKeyBase, []byte(salt), iter, 64)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: derive signed cookie key: %w", err)
	}
	return &SignedCookieVerifier{key: key}, nil
}

// VerifyRaw verifies a Rails 8 signed cookie value and returns its decoded JSON payload.
func (v *SignedCookieVerifier) VerifyRaw(cookieVal, cookieName string) (json.RawMessage, error) {
	return v.verifyRaw(cookieVal, cookieName, "")
}

func (v *SignedCookieVerifier) verifyRaw(cookieVal, cookieName, digest string) (json.RawMessage, error) {
	if v == nil || len(v.key) == 0 {
		return nil, errors.New("ibis/http: signed cookie verifier not initialized")
	}
	decoded, err := url.QueryUnescape(cookieVal)
	if err != nil {
		decoded = cookieVal
	}
	sep := strings.LastIndex(decoded, "--")
	if sep <= 0 {
		return nil, errors.New("ibis/http: invalid signed cookie format")
	}
	data := decoded[:sep]
	sigHex := decoded[sep+2:]
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: invalid signature hex: %w", err)
	}
	if digest != "" && (sigHex != hex.EncodeToString(sig) ||
		!(digest == "SHA1" && len(sig) == sha1.Size || digest == "SHA256" && len(sig) == sha256.Size)) {
		return nil, ErrFallback
	}
	var newHash func() hash.Hash
	switch len(sig) {
	case sha1.Size:
		newHash = sha1.New
	case sha256.Size:
		newHash = sha256.New
	default:
		return nil, fmt.Errorf("ibis/http: unsupported HMAC digest length %d", len(sig))
	}
	mac := hmac.New(newHash, v.key)
	_, _ = mac.Write([]byte(data))
	if !hmac.Equal(mac.Sum(nil), sig) {
		return nil, errors.New("ibis/http: signed cookie signature mismatch")
	}
	payload, err := decodeBase64Flexible(data)
	if err != nil {
		return nil, fmt.Errorf("ibis/http: decode signed cookie payload: %w", err)
	}
	if digest != "" && base64.StdEncoding.EncodeToString(payload) != data {
		return nil, ErrFallback
	}
	var env railsEnvelope
	if err := json.Unmarshal(payload, &env); err == nil && env.Rails.Message != "" {
		if cookieName != "" && (digest != "" || env.Rails.Pur != "") && env.Rails.Pur != "cookie."+cookieName {
			return nil, fmt.Errorf("ibis/http: signed cookie purpose mismatch: %q", env.Rails.Pur)
		}
		if digest != "" && env.Rails.Exp != nil && *env.Rails.Exp == "" {
			return nil, ErrFallback
		}
		if env.Rails.Exp != nil && *env.Rails.Exp != "" {
			exp, err := time.Parse(time.RFC3339Nano, *env.Rails.Exp)
			if err != nil {
				return nil, fmt.Errorf("ibis/http: parse signed cookie exp: %w", err)
			}
			if !time.Now().Before(exp) {
				return nil, errors.New("ibis/http: signed cookie expired")
			}
		}
		msgBytes, err := decodeBase64Flexible(env.Rails.Message)
		if err != nil {
			return nil, fmt.Errorf("ibis/http: decode signed cookie message: %w", err)
		}
		return json.RawMessage(msgBytes), nil
	}
	if digest != "" {
		return nil, ErrFallback
	}
	return json.RawMessage(payload), nil
}

// VerifyInt64 verifies a Rails 8 signed cookie whose JSON payload is an int64.
func (v *SignedCookieVerifier) VerifyInt64(cookieVal, cookieName string) (int64, error) {
	raw, err := v.VerifyRaw(cookieVal, cookieName)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := json.Unmarshal(raw, &id); err != nil {
		return 0, fmt.Errorf("ibis/http: parse signed cookie int64: %w", err)
	}
	return id, nil
}

// RequestInteger verifies a canonical signed Rails request cookie with the
// configured digest and cookie-specific purpose. Ambiguous cookies and legacy
// formats are handled by Rails, which can also perform cookie rotation.
func (v *SignedCookieVerifier) RequestInteger(r *http.Request, name, digest string) (int64, error) {
	if digest != "SHA1" && digest != "SHA256" {
		return 0, ErrFallback
	}
	headers := r.Header.Values("Cookie")
	if len(headers) != 1 {
		return 0, ErrFallback
	}
	cookies, err := http.ParseCookie(headers[0])
	if err != nil {
		return 0, ErrFallback
	}
	var value string
	found := false
	remaining := headers[0]
	for _, cookie := range cookies {
		part, rest, _ := strings.Cut(remaining, ";")
		remaining = rest
		key, raw, ok := strings.Cut(strings.TrimLeft(part, " "), "=")
		if !ok || key != cookie.Name || raw != cookie.Value {
			return 0, ErrFallback
		}
		if key == name {
			if found {
				return 0, ErrFallback
			}
			value, found = raw, true
		}
	}
	if !found || remaining != "" {
		return 0, ErrFallback
	}
	raw, err := v.verifyRaw(value, name, digest)
	if err != nil {
		return 0, ErrFallback
	}
	var id int64
	if err := json.Unmarshal(raw, &id); err != nil || id <= 0 {
		return 0, ErrFallback
	}
	return id, nil
}
