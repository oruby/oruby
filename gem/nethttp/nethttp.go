// Package nethttp has Ruby's net/http and openssl. net/http is the release's
// own Ruby code (mri/, scripts/gen_release_libs.rb), as is the Ruby part of
// OpenSSL::SSL; the rest of openssl, what MRI's extension has in C, is here
// over Go's crypto packages.
package nethttp

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"embed"
	"hash"
	"io"
	"math"
	"strings"

	_ "github.com/oruby/oruby/gem/digest"
	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

//go:embed mri/*.rb
var releaseRb embed.FS

//go:embed openssl.rb
var opensslRb []byte

func loadRelease(mrb *rt.MrbState, name string) error {
	src, err := releaseRb.ReadFile("mri/" + name)
	if err != nil {
		return err
	}
	return rb.LoadRubyE(mrb, name, src)
}

func init() {
	for feature, file := range map[string]string{
		"net/protocol": "protocol.rb", "net/http": "http.rb", "net/http/status": "status.rb",
	} {
		rt.LazyGem(feature, func(mrb *rt.MrbState) interface{} {
			if err := loadRelease(mrb, file); err != nil {
				return err
			}
			return nil
		})
	}
	rt.LazyGem("net/https", func(mrb *rt.MrbState) interface{} {
		for _, dep := range []string{"net/http", "openssl"} {
			if _, err := mrb.Resolve(dep); err != nil {
				return err
			}
		}
		return nil
	})
	// mri/http.rb has them all
	for _, part := range []string{"exceptions", "header", "generic_request", "request", "requests", "response", "responses", "proxy_delta"} {
		rt.GemAlias("net/http/"+part, "net/http")
	}

	rt.LazyGem("openssl", func(mrb *rt.MrbState) interface{} {
		for _, dep := range []string{"digest", "socket"} {
			if _, err := mrb.Resolve(dep); err != nil {
				return err
			}
		}
		mod := mrb.DefineModule("OpenSSL")
		mod.DefineClassMethod("__hmac", hmacDigest, mrb.ArgsReq(3))
		mod.DefineClassMethod("__random_bytes", randomBytes, mrb.ArgsReq(1))
		mod.DefineClassMethod("__fixed_length_secure_compare", fixedLengthSecureCompare, mrb.ArgsReq(2))
		mod.DefineClassMethod("__secure_compare", secureCompare, mrb.ArgsReq(2))
		initOpenSSLGo(mrb, mod)
		rb.LoadRuby(mrb, "openssl.rb", opensslRb)
		for _, name := range []string{"buffering.rb", "ssl.rb"} {
			if err := loadRelease(mrb, name); err != nil {
				return err
			}
		}
		// ssl.rb gives a library that is not OpenSSL LibreSSL's defaults:
		// TLS 1.0, and ciphers Go has not
		if _, err := rt.Funcall(mrb, rb.ClassPath(mrb, "OpenSSL::SSL::SSLContext").Value(), "__own_defaults"); err != nil {
			return err
		}
		return nil
	})
}

const maxRandomBytes = 16 << 20

func randomBytes(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	var n int64
	switch arg.Type() {
	case rt.MrbTTInteger:
		n = arg.Int64()
	case rt.MrbTTFloat:
		f := arg.Float64()
		if math.IsNaN(f) || math.IsInf(f, 0) || f >= 0x1p63 || f < -0x1p63 {
			return mrb.Raise(mrb.ERangeError(), "float out of range of integer")
		}
		n = int64(f)
	case rt.MrbTTBigInt:
		return mrb.Raise(mrb.ERangeError(), "bignum too big to convert into 'long'")
	default:
		return mrb.Raise(mrb.ETypeError(), "no implicit conversion into Integer")
	}
	if n < 0 || n > maxRandomBytes {
		return mrb.Raise(mrb.EArgumentError(), "random byte count must be between 0 and 16777216")
	}
	data := make([]byte, int(n))
	if _, err := io.ReadFull(rand.Reader, data); err != nil {
		return rb.Raise(mrb, "OpenSSL::Random::RandomError", "%s", err)
	}
	return mrb.Call(mrb.BytesValue(data), "force_encoding", mrb.StrNew("ASCII-8BIT"))
}

// OpenSSL.__hmac(algorithm, key, data) -> binary digest
func hmacDigest(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	a := mrb.GetArgs().Slice()
	var h func() hash.Hash
	switch strings.ToUpper(strings.ReplaceAll(a[0].String(), "-", "")) {
	case "MD5":
		h = md5.New
	case "SHA1":
		h = sha1.New
	case "SHA224":
		h = sha256.New224
	case "SHA256":
		h = sha256.New
	case "SHA384":
		h = sha512.New384
	case "SHA512":
		h = sha512.New
	default:
		return rb.Raise(mrb, "RuntimeError", "Unsupported digest algorithm (%s)", a[0].String())
	}
	key, err := rb.Bytes(mrb, a[1])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	data, err := rb.Bytes(mrb, a[2])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	m := hmac.New(h, key)
	m.Write(data)
	v := mrb.BytesValue(m.Sum(nil))
	return mrb.Call(v, "force_encoding", mrb.StrNew("ASCII-8BIT"))
}

func fixedLengthSecureCompare(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	a, err := rb.Bytes(mrb, args[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	b, err := rb.Bytes(mrb, args[1])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if len(a) != len(b) {
		return mrb.Raise(mrb.EArgumentError(), "inputs must be of equal length")
	}
	return mrb.BoolValue(subtle.ConstantTimeCompare(a, b) == 1)
}

func secureCompare(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	a, err := rb.Bytes(mrb, args[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	b, err := rb.Bytes(mrb, args[1])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	ha := sha256.Sum256(a)
	hb := sha256.Sum256(b)
	if subtle.ConstantTimeCompare(ha[:], hb[:]) != 1 {
		return mrb.FalseValue()
	}
	eq, err := rt.Funcall(mrb, args[0], "==", args[1])
	if err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.BoolValue(eq.Bool())
}
