package nethttp

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

// -- OpenSSL::BN --------------------------------------------------------------

type osslBN struct {
	n *big.Int
}

func newBNValue(mrb *rt.MrbState, n *big.Int) rt.Value {
	cls := rb.ClassPath(mrb, "OpenSSL::BN")
	obj := mrb.ObjAlloc(rt.MrbTTCData, cls)
	cp := new(big.Int)
	if n != nil {
		cp.Set(n)
	}
	rb.Set(mrb, obj.Value(), &osslBN{n: cp})
	return obj.Value()
}

func coerceToBigInt(mrb *rt.MrbState, v rt.Value) (*big.Int, error) {
	if bn, ok := rb.Get[*osslBN](mrb, v); ok && bn.n != nil {
		return new(big.Int).Set(bn.n), nil
	}
	if v.IsInt() {
		return big.NewInt(v.Int64()), nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_i")) {
		iv, err := rt.Funcall(mrb, v, "to_i")
		if err == nil && iv.IsInt() {
			return big.NewInt(iv.Int64()), nil
		}
		if err == nil && mrb.RespondTo(iv, mrb.Intern("to_s")) {
			if sv, err2 := rt.Funcall(mrb, iv, "to_s"); err2 == nil {
				if bi, ok := new(big.Int).SetString(sv.String(), 10); ok {
					return bi, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("cannot convert %s to OpenSSL::BN", mrb.ClassOf(v).Name())
}

// -- OpenSSL::PKey::EC --------------------------------------------------------

type ecKey struct {
	priv      *ecdsa.PrivateKey
	pub       *ecdsa.PublicKey
	curve     elliptic.Curve
	curveName string
}

type ecGroup struct {
	curve     elliptic.Curve
	curveName string
}

type ecPoint struct {
	curve     elliptic.Curve
	curveName string
	x, y      *big.Int // nil = point at infinity
}

func lookupCurve(name string) (elliptic.Curve, string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "prime256v1", "secp256r1", "p-256", "p256", "nistp256":
		return elliptic.P256(), "prime256v1", nil
	case "secp384r1", "p-384", "p384", "nistp384":
		return elliptic.P384(), "secp384r1", nil
	case "secp521r1", "p-521", "p521", "nistp521":
		return elliptic.P521(), "secp521r1", nil
	case "secp224r1", "p-224", "p224", "nistp224":
		return elliptic.P224(), "secp224r1", nil
	default:
		return nil, "", fmt.Errorf("unknown curve name: %s", name)
	}
}

func canonicalCurveName(c elliptic.Curve) string {
	switch c {
	case elliptic.P256():
		return "prime256v1"
	case elliptic.P384():
		return "secp384r1"
	case elliptic.P521():
		return "secp521r1"
	case elliptic.P224():
		return "secp224r1"
	default:
		if c != nil && c.Params() != nil {
			return c.Params().Name
		}
		return ""
	}
}

func cryptoHashFromRuby(mrb *rt.MrbState, v rt.Value) (crypto.Hash, error) {
	name := ""
	if v.IsString() {
		name = v.String()
	} else if mrb.RespondTo(v, mrb.Intern("name")) {
		if nv, err := rt.Funcall(mrb, v, "name"); err == nil {
			name = nv.String()
		}
	}
	switch strings.ToUpper(strings.ReplaceAll(name, "-", "")) {
	case "MD5":
		return crypto.MD5, nil
	case "SHA1":
		return crypto.SHA1, nil
	case "SHA224":
		return crypto.SHA224, nil
	case "SHA256":
		return crypto.SHA256, nil
	case "SHA384":
		return crypto.SHA384, nil
	case "SHA512":
		return crypto.SHA512, nil
	default:
		return 0, fmt.Errorf("unsupported digest: %s", name)
	}
}

func digestBytes(h crypto.Hash, data []byte) []byte {
	hasher := h.New()
	hasher.Write(data)
	return hasher.Sum(nil)
}

func x509SigAlgoForKey(digestName string, key any) x509.SignatureAlgorithm {
	if _, isEC := key.(*ecdsa.PrivateKey); isEC {
		switch strings.ToUpper(strings.ReplaceAll(digestName, "-", "")) {
		case "SHA384":
			return x509.ECDSAWithSHA384
		case "SHA512":
			return x509.ECDSAWithSHA512
		default:
			return x509.ECDSAWithSHA256
		}
	}
	return x509SigAlgo(digestName)
}

func encodeUncompressedPoint(c elliptic.Curve, x, y *big.Int) []byte {
	if x == nil || y == nil {
		return []byte{0}
	}
	byteLen := (c.Params().BitSize + 7) / 8
	out := make([]byte, 1+2*byteLen)
	out[0] = 4
	x.FillBytes(out[1 : 1+byteLen])
	y.FillBytes(out[1+byteLen:])
	return out
}

func decodePointBytes(c elliptic.Curve, data []byte) (*big.Int, *big.Int, error) {
	if len(data) == 1 && data[0] == 0 {
		return nil, nil, nil
	}
	byteLen := (c.Params().BitSize + 7) / 8
	if len(data) == 1+2*byteLen && data[0] == 4 {
		x := new(big.Int).SetBytes(data[1 : 1+byteLen])
		y := new(big.Int).SetBytes(data[1+byteLen:])
		if !c.IsOnCurve(x, y) {
			return nil, nil, errors.New("point is not on curve")
		}
		return x, y, nil
	}
	// Compressed point (0x02 or 0x03)
	if len(data) == 1+byteLen && (data[0] == 2 || data[0] == 3) {
		x, y := elliptic.UnmarshalCompressed(c, data)
		if x == nil {
			return nil, nil, errors.New("invalid compressed EC point")
		}
		return x, y, nil
	}
	return nil, nil, errors.New("invalid EC point encoding")
}

func goTLSVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS10:
		return "TLSv1"
	case tls.VersionTLS11:
		return "TLSv1.1"
	case tls.VersionTLS12:
		return "TLSv1.2"
	case tls.VersionTLS13:
		return "TLSv1.3"
	default:
		return "UNKNOWN"
	}
}

// initOpenSSLExt registers OpenSSL::BN, OpenSSL::PKey.read, RSA sign/verify,
// OpenSSL::PKey::EC (+ Group, Point), and OpenSSL::SSL::{SSLContext, SSLSocket}.
func initOpenSSLExt(mrb *rt.MrbState, mod, osslErr, pkeyMod, pkeyErr, pkeyBase, rsaCls, certCls rt.RClass) {
	initOpenSSLBN(mrb, mod, osslErr)
	initOpenSSLPKeyExt(mrb, pkeyMod, pkeyErr, pkeyBase, rsaCls)
	initOpenSSLSSL(mrb, mod, osslErr)
}

func initOpenSSLBN(mrb *rt.MrbState, mod, osslErr rt.RClass) {
	bnErr := mrb.DefineClassUnder(mod, "BNError", osslErr)
	bnCls := rb.DataClass(mrb.DefineClassUnder(mod, "BN", mrb.ObjectClass()))
	mrb.IncludeModule(bnCls, mrb.ModuleGet("Comparable"))

	bnCls.DefineMethod("initialize", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		args := mrb.GetArgs().Slice()
		if len(args) == 0 {
			return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1..2)")
		}
		arg := args[0]
		base := 10
		if len(args) >= 2 && !args[1].IsNil() {
			base = int(args[1].Int64())
		}
		if bn, ok := rb.Get[*osslBN](mrb, arg); ok && bn.n != nil {
			rb.Set(mrb, self, &osslBN{n: new(big.Int).Set(bn.n)})
			return self
		}
		if arg.IsInt() {
			rb.Set(mrb, self, &osslBN{n: big.NewInt(arg.Int64())})
			return self
		}
		if arg.IsString() {
			raw := arg.Bytes()
			switch base {
			case 2:
				// OpenSSL::BN.new(bin, 2) interprets raw big-endian unsigned bytes
				n := new(big.Int).SetBytes(raw)
				rb.Set(mrb, self, &osslBN{n: n})
				return self
			case 0:
				// MPI format: 4-byte big-endian length + magnitude (MSB=sign)
				if len(raw) < 4 {
					return mrb.Raise(bnErr, "invalid MPI")
				}
				ln := int(binary.BigEndian.Uint32(raw[:4]))
				if len(raw) < 4+ln {
					return mrb.Raise(bnErr, "truncated MPI")
				}
				body := append([]byte(nil), raw[4:4+ln]...)
				neg := false
				if len(body) > 0 && body[0]&0x80 != 0 {
					neg = true
					body[0] &^= 0x80
				}
				n := new(big.Int).SetBytes(body)
				if neg {
					n.Neg(n)
				}
				rb.Set(mrb, self, &osslBN{n: n})
				return self
			case 10, 16:
				n, ok := new(big.Int).SetString(strings.TrimSpace(string(raw)), base)
				if !ok {
					return mrb.Raise(bnErr, "invalid BN string")
				}
				rb.Set(mrb, self, &osslBN{n: n})
				return self
			default:
				return mrb.Raise(mrb.EArgumentError(), fmt.Sprintf("invalid radix %d", base))
			}
		}
		// Fallback for Bignum/Integer-like objects via to_s
		if mrb.RespondTo(arg, mrb.Intern("to_i")) {
			if iv, err := rt.Funcall(mrb, arg, "to_i"); err == nil {
				if sv, err2 := rt.Funcall(mrb, iv, "to_s"); err2 == nil {
					if n, ok := new(big.Int).SetString(sv.String(), 10); ok {
						rb.Set(mrb, self, &osslBN{n: n})
						return self
					}
				}
			}
		}
		return mrb.Raise(mrb.ETypeError(), "Cannot convert into OpenSSL::BN")
	}, mrb.ArgsArg(1, 1))

	getBN := func(mrb *rt.MrbState, self rt.Value) *big.Int {
		bn, ok := rb.Get[*osslBN](mrb, self)
		if !ok || bn.n == nil {
			return big.NewInt(0)
		}
		return bn.n
	}

	bnCls.DefineMethod("to_s", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		n := getBN(mrb, self)
		base := 10
		if args := mrb.GetArgs().Slice(); len(args) >= 1 && !args[0].IsNil() {
			base = int(args[0].Int64())
		}
		switch base {
		case 10:
			return mrb.StrNew(n.Text(10))
		case 16:
			return mrb.StrNew(strings.ToUpper(n.Text(16)))
		case 2:
			b := n.Bytes()
			return mrb.Call(mrb.BytesValue(b), "force_encoding", mrb.StrNew("ASCII-8BIT"))
		case 0:
			b := n.Bytes()
			if len(b) > 0 && b[0]&0x80 != 0 {
				b = append([]byte{0}, b...)
			}
			if n.Sign() < 0 && len(b) > 0 {
				b[0] |= 0x80
			}
			out := make([]byte, 4+len(b))
			binary.BigEndian.PutUint32(out[:4], uint32(len(b)))
			copy(out[4:], b)
			return mrb.Call(mrb.BytesValue(out), "force_encoding", mrb.StrNew("ASCII-8BIT"))
		default:
			return mrb.Raise(mrb.EArgumentError(), fmt.Sprintf("invalid radix %d", base))
		}
	}, mrb.ArgsOpt(1))

	bnCls.DefineMethod("to_i", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		n := getBN(mrb, self)
		if n.IsInt64() {
			return mrb.Int64Value(n.Int64())
		}
		v, err := rt.Funcall(mrb, mrb.StrNew(n.Text(10)), "to_i")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsNone())
	bnCls.DefineAlias("to_int", "to_i")

	bnCls.DefineMethod("to_bn", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return self
	}, mrb.ArgsNone())

	bnCls.DefineMethod("num_bits", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return rt.Int(getBN(mrb, self).BitLen())
	}, mrb.ArgsNone())

	bnCls.DefineMethod("num_bytes", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return rt.Int((getBN(mrb, self).BitLen() + 7) / 8)
	}, mrb.ArgsNone())

	bnCls.DefineMethod("bit_set?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		idx := int(mrb.GetArgsFirst().Int64())
		if idx < 0 {
			return mrb.FalseValue()
		}
		return mrb.BoolValue(getBN(mrb, self).Bit(idx) == 1)
	}, mrb.ArgsReq(1))

	bnCls.DefineMethod("zero?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.BoolValue(getBN(mrb, self).Sign() == 0)
	}, mrb.ArgsNone())

	bnCls.DefineMethod("one?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.BoolValue(getBN(mrb, self).Cmp(big.NewInt(1)) == 0)
	}, mrb.ArgsNone())

	bnCls.DefineMethod("negative?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.BoolValue(getBN(mrb, self).Sign() < 0)
	}, mrb.ArgsNone())

	bnCls.DefineMethod("odd?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.BoolValue(getBN(mrb, self).Bit(0) == 1)
	}, mrb.ArgsNone())

	bnCls.DefineMethod("<=>", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		other, err := coerceToBigInt(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.NilValue()
		}
		return rt.Int(getBN(mrb, self).Cmp(other))
	}, mrb.ArgsReq(1))

	bnCls.DefineMethod("==", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		other, err := coerceToBigInt(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.FalseValue()
		}
		return mrb.BoolValue(getBN(mrb, self).Cmp(other) == 0)
	}, mrb.ArgsReq(1))
	bnCls.DefineAlias("eql?", "==")

	binOp := func(name string, op func(a, b *big.Int) (*big.Int, error)) {
		bnCls.DefineMethod(name, func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			other, err := coerceToBigInt(mrb, mrb.GetArgsFirst())
			if err != nil {
				return mrb.Raise(mrb.ETypeError(), err.Error())
			}
			res, err := op(getBN(mrb, self), other)
			if err != nil {
				return mrb.Raise(bnErr, err.Error())
			}
			return newBNValue(mrb, res)
		}, mrb.ArgsReq(1))
	}
	binOp("+", func(a, b *big.Int) (*big.Int, error) { return new(big.Int).Add(a, b), nil })
	binOp("-", func(a, b *big.Int) (*big.Int, error) { return new(big.Int).Sub(a, b), nil })
	binOp("*", func(a, b *big.Int) (*big.Int, error) { return new(big.Int).Mul(a, b), nil })
	binOp("%", func(a, b *big.Int) (*big.Int, error) {
		if b.Sign() == 0 {
			return nil, errors.New("division by zero")
		}
		return new(big.Int).Mod(a, b), nil
	})
	binOp("**", func(a, b *big.Int) (*big.Int, error) { return new(big.Int).Exp(a, b, nil), nil })
	binOp("gcd", func(a, b *big.Int) (*big.Int, error) { return new(big.Int).GCD(nil, nil, a, b), nil })
	binOp("mod_inverse", func(a, b *big.Int) (*big.Int, error) {
		r := new(big.Int).ModInverse(a, b)
		if r == nil {
			return nil, errors.New("no modular inverse")
		}
		return r, nil
	})

	bnCls.DefineMethod("/", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		other, err := coerceToBigInt(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.Raise(mrb.ETypeError(), err.Error())
		}
		if other.Sign() == 0 {
			return mrb.Raise(bnErr, "division by zero")
		}
		q, r := new(big.Int).QuoRem(getBN(mrb, self), other, new(big.Int))
		ary := mrb.AryNewCapa(2)
		mrb.AryPush(ary, newBNValue(mrb, q))
		mrb.AryPush(ary, newBNValue(mrb, r))
		return ary
	}, mrb.ArgsReq(1))

	bnCls.DefineMethod("<<", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		shift := uint(mrb.GetArgsFirst().Int64())
		return newBNValue(mrb, new(big.Int).Lsh(getBN(mrb, self), shift))
	}, mrb.ArgsReq(1))

	bnCls.DefineMethod(">>", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		shift := uint(mrb.GetArgsFirst().Int64())
		return newBNValue(mrb, new(big.Int).Rsh(getBN(mrb, self), shift))
	}, mrb.ArgsReq(1))

	bnCls.DefineMethod("mod_exp", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		args := mrb.GetArgs().Slice()
		exp, err := coerceToBigInt(mrb, args[0])
		if err != nil {
			return mrb.Raise(mrb.ETypeError(), err.Error())
		}
		modn, err := coerceToBigInt(mrb, args[1])
		if err != nil {
			return mrb.Raise(mrb.ETypeError(), err.Error())
		}
		return newBNValue(mrb, new(big.Int).Exp(getBN(mrb, self), exp, modn))
	}, mrb.ArgsReq(2))

	bnCls.DefineMethod("prime?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.BoolValue(getBN(mrb, self).ProbablyPrime(20))
	}, mrb.ArgsOpt(2))

	bnCls.DefineClassMethod("rand", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		bits := int(mrb.GetArgsFirst().Int64())
		if bits < 0 {
			return mrb.Raise(mrb.EArgumentError(), "bits must be non-negative")
		}
		if bits == 0 {
			return newBNValue(mrb, big.NewInt(0))
		}
		max := new(big.Int).Lsh(big.NewInt(1), uint(bits))
		r, err := rand.Int(rand.Reader, max)
		if err != nil {
			return mrb.Raise(bnErr, err.Error())
		}
		return newBNValue(mrb, r)
	}, mrb.ArgsArg(1, 2))

	bnCls.DefineClassMethod("generate_prime", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		bits := int(mrb.GetArgsFirst().Int64())
		if bits < 2 {
			return mrb.Raise(bnErr, "bits must be >= 2")
		}
		var p *big.Int
		var err error
		mrb.Blocking(func() {
			p, err = rand.Prime(rand.Reader, bits)
		})
		if err != nil {
			return mrb.Raise(bnErr, err.Error())
		}
		return newBNValue(mrb, p)
	}, mrb.ArgsArg(1, 3))
}

func initOpenSSLPKeyExt(mrb *rt.MrbState, pkeyMod, pkeyErr, pkeyBase, rsaCls rt.RClass) {
	// -- RSA extra methods: sign, verify, sign_pss, verify_pss, public_encrypt, private_decrypt, n/e/d --
	rsaCls.DefineMethod("n", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.NilValue()
		}
		return newBNValue(mrb, k.pub.N)
	}, mrb.ArgsNone())

	rsaCls.DefineMethod("e", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.NilValue()
		}
		return newBNValue(mrb, big.NewInt(int64(k.pub.E)))
	}, mrb.ArgsNone())

	rsaCls.DefineMethod("d", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.priv == nil {
			return mrb.NilValue()
		}
		return newBNValue(mrb, k.priv.D)
	}, mrb.ArgsNone())

	rsaCls.DefineMethod("sign", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.priv == nil {
			return mrb.Raise(pkeyErr, "private key is needed")
		}
		args := mrb.GetArgs().Slice()
		h, err := cryptoHashFromRuby(mrb, args[0])
		if err != nil {
			return mrb.Raise(pkeyErr, err.Error())
		}
		data, err := rb.Bytes(mrb, args[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		sig, err := rsa.SignPKCS1v15(rand.Reader, k.priv, h, digestBytes(h, data))
		if err != nil {
			return mrb.Raise(pkeyErr, err.Error())
		}
		return mrb.Call(mrb.BytesValue(sig), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsReq(2))

	rsaCls.DefineMethod("verify", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(pkeyErr, "public key is needed")
		}
		args := mrb.GetArgs().Slice()
		h, err := cryptoHashFromRuby(mrb, args[0])
		if err != nil {
			return mrb.Raise(pkeyErr, err.Error())
		}
		sig, err := rb.Bytes(mrb, args[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		data, err := rb.Bytes(mrb, args[2])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		err = rsa.VerifyPKCS1v15(k.pub, h, digestBytes(h, data), sig)
		return mrb.BoolValue(err == nil)
	}, mrb.ArgsReq(3))

	rsaCls.DefineMethod("sign_pss", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.priv == nil {
			return mrb.Raise(pkeyErr, "private key is needed")
		}
		args := mrb.GetArgs().Slice()
		h, err := cryptoHashFromRuby(mrb, args[0])
		if err != nil {
			return mrb.Raise(pkeyErr, err.Error())
		}
		data, err := rb.Bytes(mrb, args[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		sig, err := rsa.SignPSS(rand.Reader, k.priv, h, digestBytes(h, data), &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		if err != nil {
			return mrb.Raise(pkeyErr, err.Error())
		}
		return mrb.Call(mrb.BytesValue(sig), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsReq(2)|mrb.ArgsKey(0, 1))

	rsaCls.DefineMethod("verify_pss", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(pkeyErr, "public key is needed")
		}
		args := mrb.GetArgs().Slice()
		h, err := cryptoHashFromRuby(mrb, args[0])
		if err != nil {
			return mrb.Raise(pkeyErr, err.Error())
		}
		sig, err := rb.Bytes(mrb, args[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		data, err := rb.Bytes(mrb, args[2])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		err = rsa.VerifyPSS(k.pub, h, digestBytes(h, data), sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthAuto})
		return mrb.BoolValue(err == nil)
	}, mrb.ArgsReq(3)|mrb.ArgsKey(0, 1))

	rsaCls.DefineMethod("public_to_pem", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(pkeyErr, "RSA key not initialized")
		}
		der, err := x509.MarshalPKIXPublicKey(k.pub)
		if err != nil {
			return mrb.Raise(pkeyErr, err.Error())
		}
		return mrb.StrNew(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	}, mrb.ArgsNone())
	rsaCls.DefineAlias("to_s", "to_pem")
	rsaCls.DefineAlias("export", "to_pem")
	rsaCls.DefineMethod("to_text", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*rsaKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(pkeyErr, "RSA key not initialized")
		}
		bits := k.pub.N.BitLen()
		if k.priv != nil {
			return mrb.StrNew(fmt.Sprintf("RSA Private-Key: (%d bit, 2 primes)\nmodulus: %x\npublicExponent: %d\n", bits, k.pub.N, k.pub.E))
		}
		return mrb.StrNew(fmt.Sprintf("RSA Public-Key: (%d bit)\nModulus: %x\nExponent: %d\n", bits, k.pub.N, k.pub.E))
	}, mrb.ArgsNone())

	// -- OpenSSL::PKey::EC, EC::Group, EC::Point -------------------------------
	ecCls := rb.DataClass(mrb.DefineClassUnder(pkeyMod, "EC", pkeyBase))
	ecErr := mrb.DefineClassUnder(pkeyMod, "ECError", pkeyErr)
	groupCls := rb.DataClass(mrb.DefineClassUnder(ecCls, "Group", mrb.ObjectClass()))
	pointCls := rb.DataClass(mrb.DefineClassUnder(ecCls, "Point", mrb.ObjectClass()))
	mrb.DefineClassUnder(groupCls, "Error", pkeyErr)
	mrb.DefineClassUnder(pointCls, "Error", pkeyErr)

	wrapGroup := func(mrb *rt.MrbState, c elliptic.Curve, name string) rt.Value {
		obj := mrb.ObjAlloc(rt.MrbTTCData, groupCls)
		rb.Set(mrb, obj.Value(), &ecGroup{curve: c, curveName: name})
		return obj.Value()
	}
	wrapPoint := func(mrb *rt.MrbState, c elliptic.Curve, name string, x, y *big.Int) rt.Value {
		obj := mrb.ObjAlloc(rt.MrbTTCData, pointCls)
		var xc, yc *big.Int
		if x != nil && y != nil {
			xc = new(big.Int).Set(x)
			yc = new(big.Int).Set(y)
		}
		rb.Set(mrb, obj.Value(), &ecPoint{curve: c, curveName: name, x: xc, y: yc})
		return obj.Value()
	}

	// EC::Group
	groupCls.DefineMethod("initialize", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		arg := mrb.GetArgsFirst()
		if g, ok := rb.Get[*ecGroup](mrb, arg); ok {
			rb.Set(mrb, self, &ecGroup{curve: g.curve, curveName: g.curveName})
			return self
		}
		c, name, err := lookupCurve(arg.String())
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		rb.Set(mrb, self, &ecGroup{curve: c, curveName: name})
		return self
	}, mrb.ArgsReq(1))

	groupCls.DefineMethod("curve_name", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		g, _ := rb.Get[*ecGroup](mrb, self)
		if g == nil {
			return mrb.NilValue()
		}
		return mrb.StrNew(g.curveName)
	}, mrb.ArgsNone())

	groupCls.DefineMethod("degree", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		g, _ := rb.Get[*ecGroup](mrb, self)
		if g == nil || g.curve == nil {
			return rt.Int(int(0))
		}
		return rt.Int(g.curve.Params().BitSize)
	}, mrb.ArgsNone())

	groupCls.DefineMethod("order", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		g, _ := rb.Get[*ecGroup](mrb, self)
		if g == nil || g.curve == nil {
			return mrb.NilValue()
		}
		return newBNValue(mrb, g.curve.Params().N)
	}, mrb.ArgsNone())

	groupCls.DefineMethod("generator", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		g, _ := rb.Get[*ecGroup](mrb, self)
		if g == nil || g.curve == nil {
			return mrb.NilValue()
		}
		p := g.curve.Params()
		return wrapPoint(mrb, g.curve, g.curveName, p.Gx, p.Gy)
	}, mrb.ArgsNone())

	groupCls.DefineMethod("==", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		g1, ok1 := rb.Get[*ecGroup](mrb, self)
		g2, ok2 := rb.Get[*ecGroup](mrb, mrb.GetArgsFirst())
		return mrb.BoolValue(ok1 && ok2 && g1.curve == g2.curve)
	}, mrb.ArgsReq(1))
	groupCls.DefineAlias("eql?", "==")

	// EC::Point
	pointCls.DefineMethod("initialize", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		args := mrb.GetArgs().Slice()
		g, ok := rb.Get[*ecGroup](mrb, args[0])
		if !ok {
			if p, ok2 := rb.Get[*ecPoint](mrb, args[0]); ok2 {
				rb.Set(mrb, self, &ecPoint{curve: p.curve, curveName: p.curveName, x: new(big.Int).Set(p.x), y: new(big.Int).Set(p.y)})
				return self
			}
			return mrb.Raise(mrb.ETypeError(), "expected OpenSSL::PKey::EC::Group")
		}
		if len(args) == 1 {
			rb.Set(mrb, self, &ecPoint{curve: g.curve, curveName: g.curveName})
			return self
		}
		var raw []byte
		if bn, ok := rb.Get[*osslBN](mrb, args[1]); ok && bn.n != nil {
			raw = bn.n.Bytes()
		} else if args[1].IsString() {
			raw = args[1].Bytes()
		} else {
			return mrb.Raise(mrb.ETypeError(), "expected OpenSSL::BN or String")
		}
		x, y, err := decodePointBytes(g.curve, raw)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		rb.Set(mrb, self, &ecPoint{curve: g.curve, curveName: g.curveName, x: x, y: y})
		return self
	}, mrb.ArgsArg(1, 1))

	pointCls.DefineMethod("group", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		p, _ := rb.Get[*ecPoint](mrb, self)
		if p == nil {
			return mrb.NilValue()
		}
		return wrapGroup(mrb, p.curve, p.curveName)
	}, mrb.ArgsNone())

	pointCls.DefineMethod("infinity?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		p, _ := rb.Get[*ecPoint](mrb, self)
		return mrb.BoolValue(p == nil || p.x == nil || p.y == nil)
	}, mrb.ArgsNone())

	pointCls.DefineMethod("on_curve?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		p, _ := rb.Get[*ecPoint](mrb, self)
		if p == nil || p.x == nil || p.y == nil {
			return mrb.TrueValue()
		}
		return mrb.BoolValue(p.curve.IsOnCurve(p.x, p.y))
	}, mrb.ArgsNone())

	pointCls.DefineMethod("to_octet_string", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		p, _ := rb.Get[*ecPoint](mrb, self)
		if p == nil {
			return mrb.Raise(ecErr, "point not initialized")
		}
		form := "uncompressed"
		if args := mrb.GetArgs().Slice(); len(args) >= 1 && !args[0].IsNil() {
			form = mrb.String(args[0])
		}
		var out []byte
		if form == "compressed" && p.x != nil && p.y != nil {
			out = elliptic.MarshalCompressed(p.curve, p.x, p.y)
		} else {
			out = encodeUncompressedPoint(p.curve, p.x, p.y)
		}
		return mrb.Call(mrb.BytesValue(out), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsOpt(1))

	pointCls.DefineMethod("to_bn", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		p, _ := rb.Get[*ecPoint](mrb, self)
		if p == nil {
			return mrb.Raise(ecErr, "point not initialized")
		}
		out := encodeUncompressedPoint(p.curve, p.x, p.y)
		return newBNValue(mrb, new(big.Int).SetBytes(out))
	}, mrb.ArgsOpt(1))

	pointCls.DefineMethod("==", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		p1, ok1 := rb.Get[*ecPoint](mrb, self)
		p2, ok2 := rb.Get[*ecPoint](mrb, mrb.GetArgsFirst())
		if !ok1 || !ok2 || p1.curve != p2.curve {
			return mrb.FalseValue()
		}
		if p1.x == nil || p2.x == nil {
			return mrb.BoolValue(p1.x == nil && p2.x == nil)
		}
		return mrb.BoolValue(p1.x.Cmp(p2.x) == 0 && p1.y.Cmp(p2.y) == 0)
	}, mrb.ArgsReq(1))
	pointCls.DefineAlias("eql?", "==")

	// EC key helpers
	parseECBytes := func(b []byte) (*ecKey, error) {
		der := b
		if block, _ := pem.Decode(b); block != nil {
			der = block.Bytes
		}
		if priv, err := x509.ParseECPrivateKey(der); err == nil {
			return &ecKey{priv: priv, pub: &priv.PublicKey, curve: priv.Curve, curveName: canonicalCurveName(priv.Curve)}, nil
		}
		if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
			if priv, ok := k.(*ecdsa.PrivateKey); ok {
				return &ecKey{priv: priv, pub: &priv.PublicKey, curve: priv.Curve, curveName: canonicalCurveName(priv.Curve)}, nil
			}
		}
		if k, err := x509.ParsePKIXPublicKey(der); err == nil {
			if pub, ok := k.(*ecdsa.PublicKey); ok {
				return &ecKey{pub: pub, curve: pub.Curve, curveName: canonicalCurveName(pub.Curve)}, nil
			}
		}
		return nil, errors.New("Neither PUB key nor PRIV key")
	}

	ecCls.DefineClassMethod("generate", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		arg := mrb.GetArgsFirst()
		var c elliptic.Curve
		var name string
		if g, ok := rb.Get[*ecGroup](mrb, arg); ok {
			c, name = g.curve, g.curveName
		} else {
			var err error
			c, name, err = lookupCurve(arg.String())
			if err != nil {
				return mrb.Raise(ecErr, err.Error())
			}
		}
		priv, err := ecdsa.GenerateKey(c, rand.Reader)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		obj := mrb.ObjAlloc(rt.MrbTTCData, ecCls)
		rb.Set(mrb, obj.Value(), &ecKey{priv: priv, pub: &priv.PublicKey, curve: c, curveName: name})
		return obj
	}, mrb.ArgsReq(1))

	ecCls.DefineMethod("initialize", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		args := mrb.GetArgs().Slice()
		if len(args) == 0 {
			rb.Set(mrb, self, &ecKey{})
			return self
		}
		if other, ok := rb.Get[*ecKey](mrb, args[0]); ok {
			cp := *other
			rb.Set(mrb, self, &cp)
			return self
		}
		if g, ok := rb.Get[*ecGroup](mrb, args[0]); ok {
			rb.Set(mrb, self, &ecKey{curve: g.curve, curveName: g.curveName})
			return self
		}
		b, err := rb.Bytes(mrb, args[0])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		// Try curve name first if short ASCII identifier without PEM header
		if len(b) < 32 && !strings.Contains(string(b), "-----") {
			if c, name, err := lookupCurve(string(b)); err == nil {
				rb.Set(mrb, self, &ecKey{curve: c, curveName: name})
				return self
			}
		}
		ek, err := parseECBytes(b)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		rb.Set(mrb, self, ek)
		return self
	}, mrb.ArgsArg(0, 2))

	ecCls.DefineMethod("generate_key!", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.curve == nil {
			return mrb.Raise(ecErr, "group is not set")
		}
		priv, err := ecdsa.GenerateKey(k.curve, rand.Reader)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		k.priv = priv
		k.pub = &priv.PublicKey
		return self
	}, mrb.ArgsNone())
	ecCls.DefineAlias("generate_key", "generate_key!")

	ecCls.DefineMethod("group", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.curve == nil {
			return mrb.NilValue()
		}
		return wrapGroup(mrb, k.curve, k.curveName)
	}, mrb.ArgsNone())

	ecCls.DefineMethod("private?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		return mrb.BoolValue(ok && k.priv != nil)
	}, mrb.ArgsNone())
	ecCls.DefineAlias("private_key?", "private?")

	ecCls.DefineMethod("public?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		return mrb.BoolValue(ok && k.pub != nil)
	}, mrb.ArgsNone())
	ecCls.DefineAlias("public_key?", "public?")

	ecCls.DefineMethod("private_key", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.priv == nil {
			return mrb.NilValue()
		}
		return newBNValue(mrb, k.priv.D)
	}, mrb.ArgsNone())

	ecCls.DefineMethod("public_key", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.NilValue()
		}
		return wrapPoint(mrb, k.curve, k.curveName, k.pub.X, k.pub.Y)
	}, mrb.ArgsNone())

	ecCls.DefineMethod("check_key", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.pub == nil || !k.curve.IsOnCurve(k.pub.X, k.pub.Y) {
			return mrb.Raise(ecErr, "invalid EC key")
		}
		return mrb.TrueValue()
	}, mrb.ArgsNone())

	ecCls.DefineMethod("sign", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.priv == nil {
			return mrb.Raise(ecErr, "private key is needed")
		}
		args := mrb.GetArgs().Slice()
		h, err := cryptoHashFromRuby(mrb, args[0])
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		data, err := rb.Bytes(mrb, args[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		sig, err := ecdsa.SignASN1(rand.Reader, k.priv, digestBytes(h, data))
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		return mrb.Call(mrb.BytesValue(sig), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsReq(2))

	ecCls.DefineMethod("verify", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(ecErr, "public key is needed")
		}
		args := mrb.GetArgs().Slice()
		h, err := cryptoHashFromRuby(mrb, args[0])
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		sig, err := rb.Bytes(mrb, args[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		data, err := rb.Bytes(mrb, args[2])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		return mrb.BoolValue(ecdsa.VerifyASN1(k.pub, digestBytes(h, data), sig))
	}, mrb.ArgsReq(3))

	ecCls.DefineMethod("dsa_sign_asn1", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.priv == nil {
			return mrb.Raise(ecErr, "private key is needed")
		}
		digest, err := rb.Bytes(mrb, mrb.GetArgsFirst())
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		sig, err := ecdsa.SignASN1(rand.Reader, k.priv, digest)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		return mrb.Call(mrb.BytesValue(sig), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsReq(1))

	ecCls.DefineMethod("dsa_verify_asn1", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(ecErr, "public key is needed")
		}
		args := mrb.GetArgs().Slice()
		digest, err := rb.Bytes(mrb, args[0])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		sig, err := rb.Bytes(mrb, args[1])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		return mrb.BoolValue(ecdsa.VerifyASN1(k.pub, digest, sig))
	}, mrb.ArgsReq(2))

	ecCls.DefineMethod("dh_compute_key", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.priv == nil {
			return mrb.Raise(ecErr, "private key is needed")
		}
		peerPt, ok := rb.Get[*ecPoint](mrb, mrb.GetArgsFirst())
		if !ok || peerPt.x == nil || peerPt.y == nil {
			return mrb.Raise(ecErr, "expected OpenSSL::PKey::EC::Point")
		}
		privECDH, err := k.priv.ECDH()
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		pubECDH, err := privECDH.Curve().NewPublicKey(encodeUncompressedPoint(peerPt.curve, peerPt.x, peerPt.y))
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		secret, err := privECDH.ECDH(pubECDH)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		return mrb.Call(mrb.BytesValue(secret), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsReq(1))

	ecCls.DefineMethod("to_der", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok {
			return mrb.Raise(ecErr, "EC key not initialized")
		}
		var der []byte
		var err error
		if k.priv != nil {
			der, err = x509.MarshalECPrivateKey(k.priv)
		} else if k.pub != nil {
			der, err = x509.MarshalPKIXPublicKey(k.pub)
		} else {
			return mrb.Raise(ecErr, "empty EC key")
		}
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		return mrb.Call(mrb.BytesValue(der), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsNone())

	ecCls.DefineMethod("to_pem", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok {
			return mrb.Raise(ecErr, "EC key not initialized")
		}
		if k.priv != nil {
			der, err := x509.MarshalECPrivateKey(k.priv)
			if err != nil {
				return mrb.Raise(ecErr, err.Error())
			}
			return mrb.StrNew(string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})))
		}
		if k.pub != nil {
			der, err := x509.MarshalPKIXPublicKey(k.pub)
			if err != nil {
				return mrb.Raise(ecErr, err.Error())
			}
			return mrb.StrNew(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
		}
		return mrb.Raise(ecErr, "empty EC key")
	}, mrb.ArgsNone())
	ecCls.DefineAlias("to_s", "to_pem")
	ecCls.DefineAlias("export", "to_pem")

	ecCls.DefineMethod("public_to_der", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(ecErr, "public key not initialized")
		}
		der, err := x509.MarshalPKIXPublicKey(k.pub)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		return mrb.Call(mrb.BytesValue(der), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsNone())

	ecCls.DefineMethod("public_to_pem", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		k, ok := rb.Get[*ecKey](mrb, self)
		if !ok || k.pub == nil {
			return mrb.Raise(ecErr, "public key not initialized")
		}
		der, err := x509.MarshalPKIXPublicKey(k.pub)
		if err != nil {
			return mrb.Raise(ecErr, err.Error())
		}
		return mrb.StrNew(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	}, mrb.ArgsNone())

	// -- OpenSSL::PKey.read(pem_or_der, pass = nil) ----------------------------
	pkeyMod.DefineClassMethod("read", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		args := mrb.GetArgs().Slice()
		b, err := rb.Bytes(mrb, args[0])
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		der := b
		if block, _ := pem.Decode(b); block != nil {
			der = block.Bytes
		}
		if priv, err := x509.ParsePKCS1PrivateKey(der); err == nil {
			obj := mrb.ObjAlloc(rt.MrbTTCData, rsaCls)
			rb.Set(mrb, obj.Value(), &rsaKey{priv: priv, pub: &priv.PublicKey})
			return obj
		}
		if priv, err := x509.ParseECPrivateKey(der); err == nil {
			obj := mrb.ObjAlloc(rt.MrbTTCData, ecCls)
			rb.Set(mrb, obj.Value(), &ecKey{priv: priv, pub: &priv.PublicKey, curve: priv.Curve, curveName: canonicalCurveName(priv.Curve)})
			return obj
		}
		if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
			switch kt := k.(type) {
			case *rsa.PrivateKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, rsaCls)
				rb.Set(mrb, obj.Value(), &rsaKey{priv: kt, pub: &kt.PublicKey})
				return obj
			case *ecdsa.PrivateKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, ecCls)
				rb.Set(mrb, obj.Value(), &ecKey{priv: kt, pub: &kt.PublicKey, curve: kt.Curve, curveName: canonicalCurveName(kt.Curve)})
				return obj
			case ed25519.PrivateKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, pkeyBase)
				rb.Set(mrb, obj.Value(), &rawPKey{alg: "ED25519", edPriv: kt, edPub: kt.Public().(ed25519.PublicKey)})
				return obj
			case *ecdh.PrivateKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, pkeyBase)
				rb.Set(mrb, obj.Value(), &rawPKey{alg: "X25519", ecdhPriv: kt, ecdhPub: kt.PublicKey()})
				return obj
			}
		}
		if k, err := x509.ParsePKIXPublicKey(der); err == nil {
			switch kt := k.(type) {
			case *rsa.PublicKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, rsaCls)
				rb.Set(mrb, obj.Value(), &rsaKey{pub: kt})
				return obj
			case *ecdsa.PublicKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, ecCls)
				rb.Set(mrb, obj.Value(), &ecKey{pub: kt, curve: kt.Curve, curveName: canonicalCurveName(kt.Curve)})
				return obj
			case ed25519.PublicKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, pkeyBase)
				rb.Set(mrb, obj.Value(), &rawPKey{alg: "ED25519", edPub: kt})
				return obj
			case *ecdh.PublicKey:
				obj := mrb.ObjAlloc(rt.MrbTTCData, pkeyBase)
				rb.Set(mrb, obj.Value(), &rawPKey{alg: "X25519", ecdhPub: kt})
				return obj
			}
		}
		return mrb.Raise(pkeyErr, "Could not parse PKey")
	}, mrb.ArgsArg(1, 1))
}
