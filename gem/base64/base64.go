package base64

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	oruby "github.com/oruby/oruby/rt"
)

func init() {
	oruby.Gem("base64", func(mrb *oruby.MrbState) interface{} {
		bas64 := mrb.DefineModule("Base64")

		bas64.Const("VERSION", "0.3.0")
		one := mrb.ArgsReq(1)
		bas64.DefineModuleFunction("decode64", base64Decode, one)
		bas64.DefineModuleFunction("encode64", base64Encode, one)
		bas64.DefineModuleFunction("strict_decode64", base64StrictDecode, one)
		bas64.DefineModuleFunction("strict_encode64", base64StrictEncode, one)
		bas64.DefineModuleFunction("urlsafe_decode64", base64UrlSafeDecode, one)
		bas64.DefineModuleFunction("urlsafe_encode64", base64UrlSafeEncode, one|mrb.ArgsKey(0, 1))

		return nil
	})
}

// arity raises for a call without exactly one argument.
func arity(mrb *oruby.MrbState) oruby.MrbValue {
	if n := mrb.GetArgsCount(); n != 1 {
		return mrb.Raise(mrb.EArgumentError(), fmt.Sprintf("wrong number of arguments (given %d, expected 1)", n))
	}
	return nil
}

// binArg is the argument of an encoder, as pack takes it.
func binArg(mrb *oruby.MrbState) (string, oruby.MrbValue) {
	if exc := arity(mrb); exc != nil {
		return "", exc
	}
	s, err := rb.Str(mrb, mrb.GetArgsFirst())
	if err != nil {
		return "", rb.TypeError(mrb, err)
	}
	return s, nil
}

// base64Decode returns the Base64-decoded version of str. This method complies with RFC 2045.
// Characters outside the base alphabet are ignored.
func base64Decode(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	if exc := arity(mrb); exc != nil {
		return exc
	}
	arg := mrb.GetArgsFirst()
	if !arg.IsString() {
		return mrb.Call(arg, "unpack1", "m") // Ruby's: what has no unpack1 raises
	}
	data := decodeBase64Permissive(mrb.String(arg))
	return stringWithEncoding(mrb, mrb.BytesValue(data), "ASCII-8BIT")
}

// base64Encode returns the Base64-encoded version of bin. This method complies with RFC 2045.
// Line feeds are added to every 60 encoded characters.
func base64Encode(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	str, exc := binArg(mrb)
	if exc != nil {
		return exc
	}
	data := base64.StdEncoding.EncodeToString([]byte(str))
	if data == "" {
		// pack("m") of "" is "": no line at all
		return stringWithEncoding(mrb, mrb.StringValue(""), "US-ASCII")
	}
	var wrapped strings.Builder
	for len(data) > 60 {
		wrapped.WriteString(data[:60])
		wrapped.WriteByte('\n')
		data = data[60:]
	}
	wrapped.WriteString(data)
	wrapped.WriteByte('\n')
	return stringWithEncoding(mrb, mrb.StringValue(wrapped.String()), "US-ASCII")
}

func stringWithEncoding(mrb *oruby.MrbState, value oruby.MrbValue, encoding string) oruby.MrbValue {
	if mrb.RespondTo(value.Value(), mrb.Intern("force_encoding")) {
		return mrb.Call(value, "force_encoding", encoding)
	}
	return value
}

func decodeBase64Permissive(str string) []byte {
	var result []byte
	var bits uint32
	bitCount := uint(0)
	validChars := 0

	for i := 0; i < len(str); i++ {
		if str[i] == '=' {
			if validChars >= 2 {
				break
			}
			continue
		}
		var value byte
		switch c := str[i]; {
		case c >= 'A' && c <= 'Z':
			value = c - 'A'
		case c >= 'a' && c <= 'z':
			value = c - 'a' + 26
		case c >= '0' && c <= '9':
			value = c - '0' + 52
		case c == '+':
			value = 62
		case c == '/':
			value = 63
		default:
			continue
		}
		validChars++

		bits = (bits << 6) | uint32(value)
		bitCount += 6
		if bitCount >= 8 {
			bitCount -= 8
			result = append(result, byte(bits>>bitCount))
			bits &= (1 << bitCount) - 1
		}
	}

	return result
}

// base64StrictDecode returns the Base64-decoded version of str. This method complies with RFC 4648.
// ArgumentError is raised if str is incorrectly padded or contains non-alphabet characters.
// Note that CR or LF are also rejected.
func base64StrictDecode(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	if exc := arity(mrb); exc != nil {
		return exc
	}
	arg := mrb.GetArgsFirst()
	if !arg.IsString() {
		return mrb.Call(arg, "unpack1", "m0")
	}
	return strictDecode(mrb, mrb.String(arg))
}

func strictDecode(mrb *oruby.MrbState, str string) oruby.MrbValue {
	data, err := base64.StdEncoding.Strict().DecodeString(str)
	if err != nil || strings.ContainsAny(str, "\r\n") { // which Go skips
		return mrb.Raise(mrb.EArgumentError(), "invalid base64")
	}
	return stringWithEncoding(mrb, mrb.BytesValue(data), "ASCII-8BIT")
}

// Returns the Base64-encoded version of bin. This method complies with RFC 4648. No line feeds are added.
func base64StrictEncode(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	str, exc := binArg(mrb)
	if exc != nil {
		return exc
	}
	data := base64.StdEncoding.Strict().EncodeToString([]byte(str))
	return stringWithEncoding(mrb, mrb.StringValue(data), "US-ASCII")
}

// Returns the Base64-decoded version of str. This method complies with “Base 64 Encoding with URL and Filename
//
//	Safe Alphabet'' in RFC 4648. The alphabet uses '-' instead of '+' and '_' instead of '/' The padding character
//
// is optional. This method accepts both correctly-padded and unpadded input.
// Note that it still rejects incorrectly-padded input.
func base64UrlSafeDecode(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	if exc := arity(mrb); exc != nil {
		return exc
	}
	arg := mrb.GetArgsFirst()
	if !arg.IsString() {
		// Ruby's first calls: what has not these raises
		if v := mrb.Call(arg, "end_with?", "="); mrb.HasExc() {
			return v
		}
		return mrb.Call(arg, "ljust", 0, "=")
	}
	str := mrb.String(arg)
	if n := len(str) % 4; n != 0 && !strings.HasSuffix(str, "=") {
		str += "==="[n-1:]
	}
	return strictDecode(mrb, urlToStd.Replace(str))
}

var urlToStd = strings.NewReplacer("-", "+", "_", "/")

// Returns the Base64-encoded version of bin. This method complies with “Base 64 Encoding with URL and Filename
// Safe Alphabet” in RFC 4648. The alphabet uses '-' instead of '+' and '_' instead of '/'.
// Note that the result can still contain '='. You can remove the padding by setting padding as false.
func base64UrlSafeEncode(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	str, exc := binArg(mrb)
	if exc != nil {
		return exc
	}
	kwargs := mrb.KeywordArgs()
	paddingKey := mrb.SymbolValue(mrb.Intern("padding"))
	if !kwargs.EmptyP() {
		keys := kwargs.Keys()
		for i := 0; i < oruby.RArrayLen(keys.Value()); i++ {
			if k := mrb.AryRef(keys.Value(), i); k.Type() != oruby.MrbTTSymbol || mrb.SymName(k.Symbol()) != "padding" {
				return mrb.Raise(mrb.EArgumentError(), "unknown keyword: "+mrb.Call(k, "inspect").String())
			}
		}
	}
	padding := !kwargs.KeyP(paddingKey) || kwargs.Get(paddingKey).Bool()
	var b64 *base64.Encoding

	if !padding {
		b64 = base64.RawURLEncoding
	} else {
		b64 = base64.URLEncoding
	}

	data := b64.EncodeToString([]byte(str))
	return stringWithEncoding(mrb, mrb.StringValue(data), "US-ASCII")
}
