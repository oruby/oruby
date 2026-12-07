package rack

import (
	"bufio"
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
	"io"
	"net/url"
	"strings"
	"sync"
)

var randReaderPool = sync.Pool{
	New: func() any {
		return bufio.NewReaderSize(rand.Reader, 4096)
	},
}

func readCryptoRand(p []byte) error {
	r := randReaderPool.Get().(*bufio.Reader)
	_, err := io.ReadFull(r, p)
	randReaderPool.Put(r)
	return err
}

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
	if err := readCryptoRand(randBuf[:]); err != nil {
		return "", "", err
	}
	sidBytes := randBuf[:16]
	rawCSRF := randBuf[16:48]
	pad := randBuf[48:80]
	iv := randBuf[80:92]

	// 1. Inner JSON (109 bytes): {"session_id":"<32hex>","_csrf_token":"<43b64>"}
	var innerBuf [109]byte
	copy(innerBuf[:15], `{"session_id":"`)
	hex.Encode(innerBuf[15:47], sidBytes)
	copy(innerBuf[47:64], `","_csrf_token":"`)
	base64.RawURLEncoding.Encode(innerBuf[64:107], rawCSRF)
	copy(innerBuf[107:109], `"}`)

	// 2. Envelope JSON: {"_rails":{"message":"<148b64>","exp":null,"pur":"cookie.<name>"}}
	var ptStack [384]byte
	pt := ptStack[:0]
	pt = append(pt, `{"_rails":{"message":"`...)
	msgOff := len(pt)
	pt = pt[:msgOff+148]
	base64.StdEncoding.Encode(pt[msgOff:msgOff+148], innerBuf[:])
	pt = append(pt, `","exp":null,"pur":"cookie.`...)
	pt = append(pt, name...)
	pt = append(pt, `"}}`...)

	// 3. AES-256-GCM seal into stack buffer.
	var sealedStack [512]byte
	sealed := m.aead.Seal(sealedStack[:0], iv, pt, nil)
	tagOffset := len(sealed) - m.aead.Overhead()
	ct := sealed[:tagOffset]
	tag := sealed[tagOffset:]

	// 4. Encode ct--iv--tag and percent-escape (+, /, =) into Set-Cookie buffer.
	var rawStack [512]byte
	ctLen := base64.StdEncoding.EncodedLen(len(ct))
	ivLen := base64.StdEncoding.EncodedLen(len(iv))
	tagLen := base64.StdEncoding.EncodedLen(len(tag))
	rawNeed := ctLen + 2 + ivLen + 2 + tagLen
	var rawCookie []byte
	if rawNeed <= len(rawStack) {
		rawCookie = rawStack[:rawNeed]
	} else {
		rawCookie = make([]byte, rawNeed)
	}
	base64.StdEncoding.Encode(rawCookie[:ctLen], ct)
	rawCookie[ctLen] = '-'
	rawCookie[ctLen+1] = '-'
	base64.StdEncoding.Encode(rawCookie[ctLen+2:ctLen+2+ivLen], iv)
	rawCookie[ctLen+2+ivLen] = '-'
	rawCookie[ctLen+2+ivLen+1] = '-'
	base64.StdEncoding.Encode(rawCookie[ctLen+2+ivLen+2:], tag)

	var outStack [768]byte
	out := outStack[:0]
	out = append(out, name...)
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
	if attrs != "" {
		out = append(out, ';', ' ')
		out = append(out, attrs...)
	}

	var maskedRaw [64]byte
	copy(maskedRaw[:32], pad)
	for i := 0; i < 32; i++ {
		maskedRaw[32+i] = pad[i] ^ rawCSRF[i]
	}
	var maskedBuf [88]byte
	base64.StdEncoding.Encode(maskedBuf[:], maskedRaw[:])
	return string(out), string(maskedBuf[:]), nil
}

// MaskCSRFToken masks a 32-byte raw CSRF token (encoded as URL-safe or
// standard base64, with or without padding) into an 88-byte masked token
// compatible with Rails 8.x authenticity_token / csrf-token verification.
func (m *RailsSessionMinter) MaskCSRFToken(rawCSRFToken string) (string, error) {
	if rawCSRFToken == "" {
		return "", errors.New("rack: empty raw CSRF token")
	}
	rawBytes, err := decodeBase64Flexible(rawCSRFToken)
	if err != nil {
		return "", fmt.Errorf("rack: decode raw CSRF token: %w", err)
	}
	if len(rawBytes) != 32 {
		return "", fmt.Errorf("rack: unexpected raw CSRF token length %d", len(rawBytes))
	}
	var pad [32]byte
	if err := readCryptoRand(pad[:]); err != nil {
		return "", err
	}
	var maskedRaw [64]byte
	copy(maskedRaw[:32], pad[:])
	for i := 0; i < 32; i++ {
		maskedRaw[32+i] = pad[i] ^ rawBytes[i]
	}
	var maskedBuf [88]byte
	base64.StdEncoding.Encode(maskedBuf[:], maskedRaw[:])
	return string(maskedBuf[:]), nil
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
