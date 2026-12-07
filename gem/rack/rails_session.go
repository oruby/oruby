package rack

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
)

const (
	defaultRailsCookieSalt       = "authenticated encrypted cookie"
	defaultRailsCookieIterations = 1000
)

// RailsSessionConfig configures a Rails 8.x ActionDispatch::Session::CookieStore
// compatible AES-256-GCM session and CSRF token minter/decryptor.
type RailsSessionConfig struct {
	SecretKeyBase string
	CookieName    string
	CookieAttrs   string
	Salt          string
	Iterations    int
}

// RailsSessionMinter mints and decrypts Rails 8.x encrypted session cookies
// and matching masked CSRF tokens without Ruby VM involvement.
type RailsSessionMinter struct {
	aead        cipher.AEAD
	mu          sync.RWMutex
	cookieName  string
	cookieAttrs string
}

// NewRailsSessionMinter derives the AES-256-GCM key once from SecretKeyBase.
func NewRailsSessionMinter(cfg RailsSessionConfig) (*RailsSessionMinter, error) {
	if cfg.SecretKeyBase == "" {
		return nil, errors.New("rack: SecretKeyBase is required")
	}
	salt := cfg.Salt
	if salt == "" {
		salt = defaultRailsCookieSalt
	}
	iter := cfg.Iterations
	if iter <= 0 {
		iter = defaultRailsCookieIterations
	}
	key, err := pbkdf2.Key(sha256.New, cfg.SecretKeyBase, []byte(salt), iter, 32)
	if err != nil {
		return nil, fmt.Errorf("rack: derive session key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("rack: create AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("rack: create GCM: %w", err)
	}
	attrs := cfg.CookieAttrs
	if attrs == "" {
		attrs = "path=/; httponly; samesite=lax"
	}
	return &RailsSessionMinter{
		aead:        aead,
		cookieName:  cfg.CookieName,
		cookieAttrs: attrs,
	}, nil
}

// ConfigureFromSetCookie learns the session cookie name and attributes from a
// captured Rails Set-Cookie header if CookieName was not already set.
func (m *RailsSessionMinter) ConfigureFromSetCookie(setCookie string) bool {
	semi := strings.IndexByte(setCookie, ';')
	nv := setCookie
	attrs := ""
	if semi >= 0 {
		nv = setCookie[:semi]
		attrs = strings.TrimSpace(setCookie[semi+1:])
	}
	eq := strings.IndexByte(nv, '=')
	if eq <= 0 {
		return false
	}
	name := strings.TrimSpace(nv[:eq])
	if name == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cookieName == "" {
		m.cookieName = name
		if attrs != "" {
			m.cookieAttrs = attrs
		}
		return true
	}
	return m.cookieName == name
}

type railsEnvelope struct {
	Rails railsEnvelopeInner `json:"_rails"`
}

type railsEnvelopeInner struct {
	Message string  `json:"message"`
	Exp     *string `json:"exp"`
	Pur     string  `json:"pur"`
}

type railsSessionPayload struct {
	SessionID string `json:"session_id"`
	CSRFToken string `json:"_csrf_token"`
}

// Mint generates a fresh session_id, raw _csrf_token, encrypted Set-Cookie
// header value, and matching 88-byte masked CSRF token for HTML templates.
func (m *RailsSessionMinter) Mint() (setCookieHeader string, maskedCSRF string, err error) {
	m.mu.RLock()
	name := m.cookieName
	attrs := m.cookieAttrs
	m.mu.RUnlock()
	if name == "" {
		return "", "", errors.New("rack: session cookie name not configured")
	}

	var randBuf [16 + 32 + 32 + 12]byte // sessionID(16) + rawCSRF(32) + pad(32) + iv(12)
	if _, err := rand.Read(randBuf[:]); err != nil {
		return "", "", err
	}
	sidBytes := randBuf[:16]
	rawCSRF := randBuf[16:48]
	pad := randBuf[48:80]
	iv := randBuf[80:92]

	payload := railsSessionPayload{
		SessionID: hex.EncodeToString(sidBytes),
		CSRFToken: base64.RawURLEncoding.EncodeToString(rawCSRF),
	}
	innerJSON, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}
	env := railsEnvelope{
		Rails: railsEnvelopeInner{
			Message: base64.StdEncoding.EncodeToString(innerJSON),
			Exp:     nil,
			Pur:     "cookie." + name,
		},
	}
	plaintext, err := json.Marshal(env)
	if err != nil {
		return "", "", err
	}

	sealed := m.aead.Seal(nil, iv, plaintext, nil)
	tagOffset := len(sealed) - m.aead.Overhead()
	ct := sealed[:tagOffset]
	tag := sealed[tagOffset:]

	rawCookie := base64.StdEncoding.EncodeToString(ct) + "--" +
		base64.StdEncoding.EncodeToString(iv) + "--" +
		base64.StdEncoding.EncodeToString(tag)

	var sb strings.Builder
	sb.Grow(len(name) + 1 + len(rawCookie) + 32 + len(attrs))
	sb.WriteString(name)
	sb.WriteByte('=')
	sb.WriteString(url.QueryEscape(rawCookie))
	if attrs != "" {
		sb.WriteString("; ")
		sb.WriteString(attrs)
	}

	var maskedRaw [64]byte
	copy(maskedRaw[:32], pad)
	for i := 0; i < 32; i++ {
		maskedRaw[32+i] = pad[i] ^ rawCSRF[i]
	}
	return sb.String(), base64.StdEncoding.EncodeToString(maskedRaw[:]), nil
}

// Decrypt decrypts and parses a Rails 8.x encrypted session cookie value.
func (m *RailsSessionMinter) Decrypt(cookieValue string) (map[string]any, error) {
	decoded, err := url.QueryUnescape(cookieValue)
	if err != nil {
		decoded = cookieValue
	}
	parts := strings.Split(decoded, "--")
	if len(parts) != 3 {
		return nil, errors.New("rack: invalid encrypted cookie format")
	}
	ct, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("rack: decode ciphertext: %w", err)
	}
	iv, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("rack: decode iv: %w", err)
	}
	tag, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("rack: decode tag: %w", err)
	}

	sealed := make([]byte, len(ct)+len(tag))
	copy(sealed, ct)
	copy(sealed[len(ct):], tag)

	plaintext, err := m.aead.Open(nil, iv, sealed, nil)
	if err != nil {
		return nil, fmt.Errorf("rack: decrypt cookie: %w", err)
	}
	var env railsEnvelope
	if err := json.Unmarshal(plaintext, &env); err != nil {
		return nil, fmt.Errorf("rack: unmarshal envelope: %w", err)
	}
	m.mu.RLock()
	name := m.cookieName
	m.mu.RUnlock()
	if name != "" && env.Rails.Pur != "" && env.Rails.Pur != "cookie."+name {
		return nil, fmt.Errorf("rack: cookie purpose mismatch: %q", env.Rails.Pur)
	}
	msgBytes, err := base64.StdEncoding.DecodeString(env.Rails.Message)
	if err != nil {
		return nil, fmt.Errorf("rack: decode message: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(msgBytes, &out); err != nil {
		return nil, fmt.Errorf("rack: unmarshal session payload: %w", err)
	}
	return out, nil
}
