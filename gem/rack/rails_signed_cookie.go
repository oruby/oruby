package rack

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"strings"
	"time"
)

const (
	defaultRailsSignedCookieSalt       = "signed cookie"
	defaultRailsSignedCookieIterations = 1000
)

// RailsSignedCookieConfig configures a Rails 8.x ActiveSupport::MessageVerifier
// compatible cookie verifier (e.g. cookies.signed[:session_id]).
type RailsSignedCookieConfig struct {
	SecretKeyBase string
	Salt          string
	Iterations    int
}

// RailsSignedCookieVerifier verifies Rails 8.x signed cookies without Ruby VM
// involvement.
type RailsSignedCookieVerifier struct {
	key []byte
}

// NewRailsSignedCookieVerifier derives the 64-byte HMAC key once from SecretKeyBase.
func NewRailsSignedCookieVerifier(cfg RailsSignedCookieConfig) (*RailsSignedCookieVerifier, error) {
	if cfg.SecretKeyBase == "" {
		return nil, errors.New("rack: SecretKeyBase is required")
	}
	salt := cfg.Salt
	if salt == "" {
		salt = defaultRailsSignedCookieSalt
	}
	iter := cfg.Iterations
	if iter <= 0 {
		iter = defaultRailsSignedCookieIterations
	}
	key, err := pbkdf2.Key(sha256.New, cfg.SecretKeyBase, []byte(salt), iter, 64)
	if err != nil {
		return nil, fmt.Errorf("rack: derive signed cookie key: %w", err)
	}
	return &RailsSignedCookieVerifier{key: key}, nil
}

// VerifyRaw verifies a Rails 8.x signed cookie value and returns the decoded JSON
// message payload inside the _rails envelope (or the raw decoded payload if not
// wrapped in _rails).
func (v *RailsSignedCookieVerifier) VerifyRaw(cookieVal, cookieName string) (json.RawMessage, error) {
	if v == nil || len(v.key) == 0 {
		return nil, errors.New("rack: signed cookie verifier not initialized")
	}
	decoded, err := url.QueryUnescape(cookieVal)
	if err != nil {
		decoded = cookieVal
	}
	sep := strings.LastIndex(decoded, "--")
	if sep <= 0 {
		return nil, errors.New("rack: invalid signed cookie format")
	}
	data := decoded[:sep]
	sigHex := decoded[sep+2:]
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return nil, fmt.Errorf("rack: invalid signature hex: %w", err)
	}
	var newHash func() hash.Hash
	switch len(sig) {
	case sha1.Size:
		newHash = sha1.New
	case sha256.Size:
		newHash = sha256.New
	default:
		return nil, fmt.Errorf("rack: unsupported HMAC digest length %d", len(sig))
	}
	mac := hmac.New(newHash, v.key)
	_, _ = mac.Write([]byte(data))
	if !hmac.Equal(mac.Sum(nil), sig) {
		return nil, errors.New("rack: signed cookie signature mismatch")
	}

	payload, err := decodeBase64Flexible(data)
	if err != nil {
		return nil, fmt.Errorf("rack: decode signed cookie payload: %w", err)
	}

	var env railsEnvelope
	if err := json.Unmarshal(payload, &env); err == nil && env.Rails.Message != "" {
		if cookieName != "" && env.Rails.Pur != "" && env.Rails.Pur != "cookie."+cookieName {
			return nil, fmt.Errorf("rack: signed cookie purpose mismatch: %q", env.Rails.Pur)
		}
		if env.Rails.Exp != nil && *env.Rails.Exp != "" {
			exp, err := time.Parse(time.RFC3339Nano, *env.Rails.Exp)
			if err != nil {
				return nil, fmt.Errorf("rack: parse signed cookie exp: %w", err)
			}
			if time.Now().After(exp) {
				return nil, errors.New("rack: signed cookie expired")
			}
		}
		msgBytes, err := decodeBase64Flexible(env.Rails.Message)
		if err != nil {
			return nil, fmt.Errorf("rack: decode signed cookie message: %w", err)
		}
		return json.RawMessage(msgBytes), nil
	}
	return json.RawMessage(payload), nil
}

// VerifyInt64 verifies a Rails 8.x signed cookie whose payload is an integer ID.
func (v *RailsSignedCookieVerifier) VerifyInt64(cookieVal, cookieName string) (int64, error) {
	raw, err := v.VerifyRaw(cookieVal, cookieName)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := json.Unmarshal(raw, &id); err != nil {
		return 0, fmt.Errorf("rack: parse signed cookie int64: %w", err)
	}
	return id, nil
}
