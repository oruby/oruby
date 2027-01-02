package pure

// Signed and encrypted cookies: cookies.signed[name], cookies.encrypted[name]
// and their []=, which every request with a session goes through.
//
// Rails makes a new encryptor (or verifier) for each request, derives its
// keys through a cache, and passes the message through a dozen methods. Here
// the encryptor Rails made is read once for each configuration, and its key
// kept; the message is then taken apart, or put together, in one go.
//
// Only what Rails writes itself is done here: AES-GCM or HMAC over the JSON
// envelope with purpose and expiry, around JSON of plain values. Everything
// else is Ruby's from the start, with nothing changed: a message that does
// not verify (Ruby tries the rotated keys), an expired one, one for another
// cookie or without metadata, other serializers, a cookie that is too large.
//
// Port of: actionpack 8.1 and 8.2 middleware/cookies.rb#AbstractCookieJar,
// activesupport message_encryptor.rb, message_verifier.rb, messages/*.rb.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"strconv"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/oruby/oruby/ibis/railsparts"
)

const (
	cookieMaxSize   = 4096 // ActionDispatch::Cookies::MAX_COOKIE_SIZE
	cookieMaxCodecs = 64
	cookieMaxDepth  = 32
	gcmIVSize       = 12
	gcmTagSize      = 16
)

// cookieCounts: cookies read and written by Go, and those left to Ruby.
var cookieCounts struct{ reads, writes, ruby atomic.Uint64 }

// cookieEnv are the request's settings a codec is made from.
var cookieEnv = [...]string{
	"action_dispatch.key_generator", "action_dispatch.signed_cookie_salt", "action_dispatch.authenticated_encrypted_cookie_salt",
	"action_dispatch.use_authenticated_cookie_encryption", "action_dispatch.encrypted_cookie_cipher", "action_dispatch.signed_cookie_digest",
	"action_dispatch.cookies_serializer", "action_dispatch.use_cookies_with_metadata",
}

type cookieKey struct {
	encrypted bool
	env       [len(cookieEnv)]Value
}

// cookieCodec does what an encryptor or verifier does; neither: Ruby's.
type cookieCodec struct {
	aead    cipher.AEAD
	newHash func() hash.Hash
	secret  []byte
}

type cookieState struct {
	rackSerial uint32
	rackOK     bool
	rackUtils  *RClass // Rack::Utils' singleton class
	rackGuard  classGuard
	parseM     MrbSym
	unescapeM  MrbSym

	init        bool
	constSerial uint32
	ok          bool

	abstract, signedJar, encryptedJar, jar, request, requestMethods, encryptor, verifier, timeWithZone, timeCls *RClass
	nullSerializer, activeSupport                                                                               Value

	guard classGuard
	reqs  map[*RClass]relClass

	parseTimes, encryptorM, verifierM, asJSON, asetM, utc, iso8601, json, hybrid                                                    MrbSym
	ivVerifier, ivEncryptor, ivParent, ivCookies, ivRequest, ivEnv, ivSecret, ivCipher, ivDigest, ivSerializer, ivURLSafe, ivLegacy MrbSym
	value, expires                                                                                                                  Value
	requestMs                                                                                                                       []MrbSym

	codecs map[cookieKey]*cookieCodec
	keep   Value // an Array that keeps the objects in codecs' keys alive
}

func (st *cookieState) refresh(mrb *MrbState) {
	if !st.init {
		st.init = true
		var value, expires MrbSym
		mrb.internAll([]symName{
			{&st.parseTimes, "parse_json_times"}, {&st.encryptorM, "encryptor"}, {&st.verifierM, "verifier"}, {&st.asJSON, "as_json"},
			{&st.asetM, "[]="}, {&st.iso8601, "iso8601"}, {&st.json, "json"}, {&st.hybrid, "hybrid"},
			{&st.ivVerifier, "@verifier"}, {&st.ivEncryptor, "@encryptor"}, {&st.ivParent, "@parent_jar"}, {&st.ivCookies, "@cookies"}, {&st.ivRequest, "@request"}, {&st.ivEnv, "@env"},
			{&st.ivSecret, "@secret"}, {&st.ivCipher, "@cipher"}, {&st.ivDigest, "@digest"}, {&st.ivSerializer, "@serializer"},
			{&st.ivURLSafe, "@url_safe"}, {&st.ivLegacy, "@force_legacy_metadata_serializer"}, {&value, "value"}, {&expires, "expires"},
		})
		st.value, st.expires = SymbolValue(value), SymbolValue(expires)
		for _, n := range []string{"key_generator", "signed_cookie_salt", "authenticated_encrypted_cookie_salt", "use_authenticated_cookie_encryption",
			"encrypted_cookie_cipher", "signed_cookie_digest", "cookies_serializer", "use_cookies_with_metadata"} {
			st.requestMs = append(st.requestMs, mrb.Intern(n))
		}
	}
	if st.constSerial == mrb.constSerial {
		return
	}
	st.constSerial = mrb.constSerial
	st.ok = false
	st.guard.reset()
	version := mrb.railsVersion("ActionPack::VERSION")
	if _, ok := railsPart(railsparts.Cookies, version == 81); !ok {
		return
	}
	// 8.1 turns the Time of expires: itself into UTC
	st.utc = mrb.Intern("getutc")
	if version == 81 {
		st.utc = mrb.Intern("utc")
	}
	const ad, as = "ActionDispatch::", "ActiveSupport::"
	var signedMod, codec, metadata, rotator, withFallback, jsonFormat, asJSON, null, activeSupport *RClass
	for _, c := range []struct {
		p    **RClass
		n    string
		mode byte // g: watched, p: watched, and prepended to by Rails
	}{
		{&st.abstract, ad + "Cookies::AbstractCookieJar", 'g'}, {&signedMod, ad + "Cookies::SerializedCookieJars", 'g'},
		{&st.signedJar, ad + "Cookies::SignedKeyRotatingCookieJar", 'g'}, {&st.encryptedJar, ad + "Cookies::EncryptedKeyRotatingCookieJar", 'g'},
		{&st.jar, ad + "Cookies::CookieJar", 0}, {&st.request, ad + "Request", 0}, {&st.requestMethods, ad + "RequestCookieMethods", 'p'},
		{&st.encryptor, as + "MessageEncryptor", 'p'}, {&st.verifier, as + "MessageVerifier", 'p'}, {&codec, as + "Messages::Codec", 'g'},
		{&metadata, as + "Messages::Metadata", 'g'}, {&rotator, as + "Messages::Rotator", 'g'},
		{&withFallback, as + "Messages::SerializerWithFallback", 'g'}, {&jsonFormat, as + "Messages::SerializerWithFallback::JsonWithFallback", 'g'},
		{&asJSON, as + "JSON", 0}, {&null, as + "MessageEncryptor::NullSerializer", 0}, {&st.timeWithZone, as + "TimeWithZone", 0},
		{&st.timeCls, "Time", 0}, {&activeSupport, "ActiveSupport", 0},
	} {
		if *c.p, _ = resolveSnapshotOwner(mrb, c.n); *c.p == nil {
			return
		}
		switch c.mode {
		case 'g':
			st.guard.add(*c.p)
		case 'p':
			st.guard.addPrepended(*c.p)
		}
	}
	st.guard.add(mrb.singletonClassOf(&asJSON.RBasic))
	st.guard.addMethods(st.jar, mrb.Intern("[]"))
	for _, c := range []*RClass{mrb.stringClass, mrb.hashClass, mrb.arrayClass, mrb.integerClass, mrb.nilClass, mrb.trueClass, mrb.falseClass} {
		st.guard.addMethods(c, st.asJSON)
	}
	st.nullSerializer, st.activeSupport = null.Value(), activeSupport.Value()
	st.ok = true
}

// cookiePickable reports whether [] or []=, found on owner for class cls, is
// that of Rails' signed and encrypted jars.
func (mrb *MrbState) cookiePickable(cls, owner *RClass) bool {
	st := &mrb.cookies
	st.refresh(mrb)
	return st.ok && (cls == st.signedJar || cls == st.encryptedJar) && realOwner(owner) == st.abstract
}

// codecFor is the codec for jar's request, and the jar of plain cookies.
func (st *cookieState) codecFor(mrb *MrbState, jar Value) (codec *cookieCodec, parent Value) {
	st.refresh(mrb)
	if !st.ok || !st.guard.unpatched() {
		return nil, nilValue
	}
	parent = objIV(jar, st.ivParent)
	if parent.Type() != MrbTTObject || mrb.ClassOf(parent) != st.jar {
		return nil, nilValue
	}
	req := objIV(parent, st.ivRequest)
	if req.Type() != MrbTTObject || mrb.ClassOf(req) != st.request || !ownMethods(mrb, &st.reqs, st.request, []*RClass{st.requestMethods}, st.requestMs...) {
		return nil, nilValue
	}
	env := objIV(req, st.ivEnv)
	if env.Type() != MrbTTHash {
		return nil, nilValue
	}
	key := cookieKey{encrypted: mrb.ClassOf(jar) == st.encryptedJar}
	h := env.hash()
	if h.kind != hashStrs { // getStrBytes finds nothing in it
		return nil, nilValue
	}
	for i, name := range cookieEnv {
		v, ok := h.getStrBytes([]byte(name))
		if !ok {
			v = nilValue
		}
		if mrb.isNurseryVal(v) { // may be freed, and its place taken
			return nil, nilValue
		}
		key.env[i] = v
	}
	codec, ok := st.codecs[key]
	if !ok {
		if codec, ok = st.learn(mrb, jar, &key); !ok {
			return nil, nilValue
		}
	}
	if codec.aead == nil && codec.newHash == nil {
		return nil, nilValue
	}
	return codec, parent
}

// learn reads the encryptor or verifier Rails makes for jar.
func (st *cookieState) learn(mrb *MrbState, jar Value, key *cookieKey) (*cookieCodec, bool) {
	mid, iv, cls := st.verifierM, st.ivVerifier, st.verifier
	if key.encrypted {
		mid, iv, cls = st.encryptorM, st.ivEncryptor, st.encryptor
	}
	e := objIV(jar, iv)
	if e.IsNil() { // 8.2 makes it when it is first asked for
		var ok bool
		if e, ok = mrb.urlCall(jar, mid); !ok {
			return nil, false // Ruby raises it
		}
	}
	c := &cookieCodec{}
	serializer, metadata := key.env[6], key.env[7]
	secret := objIV(e, st.ivSecret)
	if mrb.ClassOf(e) == cls && secret.Type() == MrbTTString && objIV(e, st.ivSerializer) == st.nullSerializer && metadata.Truthy() &&
		(serializer == SymbolValue(st.json) || serializer == SymbolValue(st.hybrid)) &&
		!objIV(e, st.ivURLSafe).Truthy() && !objIV(e, st.ivLegacy).Truthy() {
		c.secret = bytes.Clone(secret.str().bytes())
		if key.encrypted {
			name := objIV(e, st.ivCipher)
			if name.Type() == MrbTTString && string(name.str().bytes()) == "aes-256-gcm" && len(c.secret) == 32 {
				if block, err := aes.NewCipher(c.secret); err == nil {
					c.aead, _ = cipher.NewGCM(block)
				}
			}
		} else if name := objIV(e, st.ivDigest); name.Type() == MrbTTString {
			switch string(name.str().bytes()) {
			case "SHA1":
				c.newHash = sha1.New
			case "SHA256":
				c.newHash = sha256.New
			case "SHA512":
				c.newHash = sha512.New
			}
		}
	}
	if st.codecs == nil || len(st.codecs) >= cookieMaxCodecs {
		st.codecs = map[cookieKey]*cookieCodec{}
		if st.keep != 0 {
			mrb.GCUnregister(st.keep)
		}
		st.keep = mrb.AryNew()
		mrb.GCRegister(st.keep)
	}
	for _, v := range key.env {
		mrb.AryPush(st.keep, v)
	}
	st.codecs[*key] = c
	return c, true
}

// cookieName is name.to_s where it needs no escaping in the envelope.
func cookieName(mrb *MrbState, name Value) (string, bool) {
	var s string
	switch {
	case name.IsSym():
		s = mrb.SymString(name.Symbol())
	case name.Type() == MrbTTString && mrb.ClassOf(name) == mrb.stringClass:
		s = string(name.str().bytes())
	default:
		return "", false
	}
	for i := range len(s) {
		if c := s[i]; c <= ' ' || c >= 0x7f || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return "", false
		}
	}
	return s, s != ""
}

// cookieRead is jar[name].
func (mrb *MrbState) cookieRead(jar, name Value) (Value, bool) {
	ai := mrb.GCArenaSave()
	v, ok := mrb.cookies.read(mrb, jar, name)
	mrb.GCArenaRestore(ai)
	if !ok {
		cookieCounts.ruby.Add(1)
		return nilValue, false
	}
	cookieCounts.reads.Add(1)
	mrb.GCProtect(v)
	return v, true
}

func (st *cookieState) read(mrb *MrbState, jar, name Value) (Value, bool) {
	n, ok := cookieName(mrb, name)
	if !ok {
		return nilValue, false
	}
	c, parent := st.codecFor(mrb, jar)
	if c == nil {
		return nilValue, false
	}
	cookies := objIV(parent, st.ivCookies)
	if cookies.Type() != MrbTTHash {
		return nilValue, false
	}
	h := cookies.hash()
	data, ok := h.getStrBytes([]byte(n))
	if !ok {
		return nilValue, !h.hasDefault() && (h.kind == hashStrs || h.nlive == 0)
	}
	if data.Type() != MrbTTString || !strPlain7(data.str()) {
		return nilValue, false
	}
	text, ok := c.open(data.str().bytes(), n)
	if !ok {
		return nilValue, false
	}
	if t, called := mrb.urlCall(st.activeSupport, st.parseTimes); !called || t.Truthy() {
		return nilValue, false
	}
	p := jsonCookie{mrb: mrb, b: text}
	v, ok := p.value(0)
	// nil is no value to Rails, which then looks for a cookie without purpose
	if !ok || p.i != len(text) || v.IsNil() {
		return nilValue, false
	}
	return v, true
}

func strictBase64(b []byte) ([]byte, bool) {
	if len(b)%4 != 0 || bytes.ContainsAny(b, "\r\n") {
		return nil, false
	}
	out := make([]byte, base64.StdEncoding.DecodedLen(len(b)))
	n, err := base64.StdEncoding.Strict().Decode(out, b)
	return out[:n], err == nil
}

// open verifies message and returns what it holds if it is for cookie name
// and has not expired.
func (c *cookieCodec) open(message []byte, name string) ([]byte, bool) {
	var envelope []byte
	if c.aead != nil {
		// data--iv--tag, each in Base64
		const iv, tag = 16, 24
		n := len(message) - iv - tag - 4
		if n <= 0 || string(message[n:n+2]) != "--" || string(message[n+2+iv:n+4+iv]) != "--" {
			return nil, false
		}
		data, ok1 := strictBase64(message[:n])
		nonce, ok2 := strictBase64(message[n+2 : n+2+iv])
		mac, ok3 := strictBase64(message[n+4+iv:])
		if !ok1 || !ok2 || !ok3 || len(nonce) != gcmIVSize || len(mac) != gcmTagSize {
			return nil, false
		}
		var err error
		data = append(data, mac...)
		if envelope, err = c.aead.Open(data[:0], nonce, data, nil); err != nil {
			return nil, false
		}
	} else {
		mac := hmac.New(c.newHash, c.secret)
		n := len(message) - 2*mac.Size() - 2
		if n <= 0 || string(message[n:n+2]) != "--" {
			return nil, false
		}
		mac.Write(message[:n])
		if !hmac.Equal(hex.AppendEncode(nil, mac.Sum(nil)), message[n+2:]) {
			return nil, false
		}
		var ok bool
		if envelope, ok = strictBase64(message[:n]); !ok {
			return nil, false
		}
	}
	// {"_rails":{"message":"Base64","exp":null,"pur":"cookie.name"}}
	rest, ok := bytes.CutPrefix(envelope, []byte(`{"_rails":{"message":"`))
	if !ok {
		return nil, false
	}
	text, rest, ok := bytes.Cut(rest, []byte(`","exp":`))
	if !ok {
		return nil, false
	}
	if after, never := bytes.CutPrefix(rest, []byte("null")); never {
		rest = after
	} else {
		const layout = `"2006-01-02T15:04:05.000Z"`
		if len(rest) < len(layout) {
			return nil, false
		}
		exp, err := time.Parse(layout, string(rest[:len(layout)]))
		if err != nil || !time.Now().Before(exp) {
			return nil, false
		}
		rest = rest[len(layout):]
	}
	if string(rest) != `,"pur":"cookie.`+name+`"}}` {
		return nil, false
	}
	return strictBase64(text)
}

// seal is the message for cookie name that holds text.
func (c *cookieCodec) seal(text []byte, name string, exp []byte) []byte {
	enc := base64.StdEncoding
	e := make([]byte, 0, enc.EncodedLen(len(text))+len(name)+96)
	e = append(e, `{"_rails":{"message":"`...)
	e = enc.AppendEncode(e, text)
	e = append(e, `","exp":`...)
	if exp == nil {
		e = append(e, "null"...)
	} else {
		e = append(append(append(e, '"'), exp...), '"')
	}
	e = append(append(append(e, `,"pur":"cookie.`...), name...), `"}}`...)
	if c.aead == nil {
		out := enc.AppendEncode(make([]byte, 0, enc.EncodedLen(len(e))+2+2*64), e)
		mac := hmac.New(c.newHash, c.secret)
		mac.Write(out)
		return hex.AppendEncode(append(out, "--"...), mac.Sum(nil))
	}
	var iv [gcmIVSize]byte
	_, _ = rand.Read(iv[:])
	sealed := c.aead.Seal(make([]byte, 0, len(e)+gcmTagSize), iv[:], e, nil)
	data, mac := sealed[:len(e)], sealed[len(e):]
	out := enc.AppendEncode(make([]byte, 0, enc.EncodedLen(len(data))+48), data)
	out = enc.AppendEncode(append(out, "--"...), iv[:])
	return enc.AppendEncode(append(out, "--"...), mac)
}

// cookieWrite is jar[name] = options.
func (mrb *MrbState) cookieWrite(jar, name, options Value) (Value, bool) {
	st := &mrb.cookies
	ai := mrb.GCArenaSave()
	options, parent, ok := st.write(mrb, jar, name, options)
	if !ok {
		mrb.GCArenaRestore(ai)
		cookieCounts.ruby.Add(1)
		return nilValue, false
	}
	cookieCounts.writes.Add(1)
	_, err := mrb.FuncallArgv(parent, st.asetM, []Value{name, options}, nil)
	mrb.GCArenaRestore(ai)
	if err != nil {
		return mrb.raised(err)
	}
	mrb.GCProtect(options)
	return options, true
}

// write puts the message for the cookie into options, for the parent jar.
func (st *cookieState) write(mrb *MrbState, jar, name, options Value) (_, parent Value, ok bool) {
	n, ok := cookieName(mrb, name)
	if !ok {
		return nilValue, nilValue, false
	}
	c, parent := st.codecFor(mrb, jar)
	if c == nil {
		return nilValue, nilValue, false
	}
	value, expires := options, nilValue
	isHash := options.Type() == MrbTTHash
	if isHash {
		if mrb.ClassOf(options) != mrb.hashClass || options.hash().hasDefault() || options.hash().frozen {
			return nilValue, nilValue, false
		}
		value = nilValue
		for _, e := range mrb.hashEntries(options.hash()) {
			switch {
			case e.k.IsUndef():
			case !e.k.IsSym():
				return nilValue, nilValue, false
			case e.k == st.value:
				value = e.v
			case e.k == st.expires:
				expires = e.v
			}
		}
	}
	text, ok := appendCookieJSON(mrb, make([]byte, 0, 256), value, 0)
	if !ok {
		return nilValue, nilValue, false
	}
	var exp []byte
	if !expires.IsNil() {
		if cls := mrb.ClassOf(expires); cls != st.timeCls && cls != st.timeWithZone {
			return nilValue, nilValue, false
		}
		t, ok1 := mrb.urlCall(expires, st.utc)
		if !ok1 {
			return nilValue, nilValue, false
		}
		s, ok2 := mrb.urlCall(t, st.iso8601, IntValue(3))
		if !ok2 || s.Type() != MrbTTString {
			return nilValue, nilValue, false
		}
		exp = s.str().bytes()
	}
	message := c.seal(text, n, exp)
	if len(n)+len(message) > cookieMaxSize {
		return nilValue, nilValue, false // Ruby raises CookieOverflow
	}
	if !isHash {
		options = mrb.HashNew()
		mrb.GCProtect(options)
	}
	v := mrb.StrNew(string(message))
	v.str().flags |= strFlagUSASCII
	mrb.GCProtect(v)
	mrb.HashSet(options, st.value, v)
	return options, parent, true
}

// appendCookieJSON appends ActiveSupport::JSON.encode(v) for plain values.
func appendCookieJSON(mrb *MrbState, b []byte, v Value, depth int) ([]byte, bool) {
	if depth > cookieMaxDepth {
		return b, false
	}
	switch {
	case v.IsNil():
		return append(b, "null"...), true
	case v == trueValue:
		return append(b, "true"...), true
	case v == falseValue:
		return append(b, "false"...), true
	case v.IsInt():
		return strconv.AppendInt(b, v.Int(), 10), true
	case v.IsSym():
		return b, false
	}
	switch v.Type() {
	case MrbTTString:
		if mrb.ClassOf(v) != mrb.stringClass || v.str().flags&strEncodingMask != 0 && !strPlain7(v.str()) {
			return b, false
		}
		return appendCookieString(b, v.str().bytes())
	case MrbTTArray:
		if mrb.ClassOf(v) != mrb.arrayClass {
			return b, false
		}
		b = append(b, '[')
		for i, e := range v.ary().slice() {
			if i > 0 {
				b = append(b, ',')
			}
			var ok bool
			if b, ok = appendCookieJSON(mrb, b, e, depth+1); !ok {
				return b, false
			}
		}
		return append(b, ']'), true
	case MrbTTHash:
		if mrb.ClassOf(v) != mrb.hashClass {
			return b, false
		}
		b = append(b, '{')
		first := true
		for _, e := range mrb.hashEntries(v.hash()) {
			if e.k.IsUndef() {
				continue
			}
			if e.k.Type() != MrbTTString { // "a" and :a would be one key
				return b, false
			}
			if !first {
				b = append(b, ',')
			}
			first = false
			var ok bool
			if b, ok = appendCookieJSON(mrb, b, e.k, depth+1); !ok {
				return b, false
			}
			if b, ok = appendCookieJSON(mrb, append(b, ':'), e.v, depth+1); !ok {
				return b, false
			}
		}
		return append(b, '}'), true
	}
	return b, false
}

// appendCookieString leaves to Ruby what a setting decides (<, > and &, the
// line separators of JavaScript) and what JSON cannot hold.
func appendCookieString(b, s []byte) ([]byte, bool) {
	if !utf8.Valid(s) || bytes.Contains(s, []byte("\u2028")) || bytes.Contains(s, []byte("\u2029")) {
		return b, false
	}
	b = append(b, '"')
	for _, c := range s {
		switch {
		case c < ' ' || c == 0x7f || c == '<' || c == '>' || c == '&':
			return b, false
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		default:
			b = append(b, c)
		}
	}
	return append(b, '"'), true
}

// jsonCookie reads the JSON appendCookieJSON writes; anything else (a
// Float, \u, white space, comments) is not ok, and JSON.parse's.
type jsonCookie struct {
	mrb *MrbState
	b   []byte
	i   int
}

func (p *jsonCookie) word(w string, v Value) (Value, bool) {
	if !bytes.HasPrefix(p.b[p.i:], []byte(w)) {
		return nilValue, false
	}
	p.i += len(w)
	return v, true
}

func (p *jsonCookie) next(c byte) bool {
	if p.i < len(p.b) && p.b[p.i] == c {
		p.i++
		return true
	}
	return false
}

func (p *jsonCookie) value(depth int) (Value, bool) {
	if p.i >= len(p.b) || depth > cookieMaxDepth {
		return nilValue, false
	}
	switch c := p.b[p.i]; {
	case c == '"':
		s, ok := p.str()
		if !ok {
			return nilValue, false
		}
		v := p.mrb.StrNew(s)
		p.mrb.GCProtect(v)
		return v, true
	case c == 'n':
		return p.word("null", nilValue)
	case c == 't':
		return p.word("true", trueValue)
	case c == 'f':
		return p.word("false", falseValue)
	case c == '-' || c >= '0' && c <= '9':
		return p.integer()
	case c == '[':
		p.i++
		a := p.mrb.AryNew()
		p.mrb.GCProtect(a)
		if p.next(']') {
			return a, true
		}
		for {
			v, ok := p.value(depth + 1)
			if !ok {
				return nilValue, false
			}
			p.mrb.AryPush(a, v)
			if p.next(']') {
				return a, true
			}
			if !p.next(',') {
				return nilValue, false
			}
		}
	case c == '{':
		p.i++
		h := p.mrb.HashNew()
		p.mrb.GCProtect(h)
		if p.next('}') {
			return h, true
		}
		for {
			k, ok := p.str()
			if !ok || !p.next(':') {
				return nilValue, false
			}
			key := p.mrb.StrNewFrozen(k)
			p.mrb.GCProtect(key)
			v, ok := p.value(depth + 1)
			if !ok {
				return nilValue, false
			}
			p.mrb.HashSet(h, key, v)
			if p.next('}') {
				return h, true
			}
			if !p.next(',') {
				return nilValue, false
			}
		}
	}
	return nilValue, false
}

func (p *jsonCookie) integer() (Value, bool) {
	start := p.i
	neg := p.next('-')
	digits := p.i
	var n int64
	for p.i < len(p.b) && p.b[p.i] >= '0' && p.b[p.i] <= '9' {
		n = n*10 + int64(p.b[p.i]-'0')
		p.i++
	}
	if k := p.i - digits; k == 0 || k > 18 || k > 1 && p.b[digits] == '0' || neg && n == 0 {
		return nilValue, false
	}
	if p.i < len(p.b) {
		if c := p.b[p.i]; c != ',' && c != ']' && c != '}' {
			return nilValue, false
		}
	}
	if p.b[start] == '-' {
		n = -n
	}
	return p.mrb.IntValue(n), true
}

func (p *jsonCookie) str() (string, bool) {
	if !p.next('"') {
		return "", false
	}
	start := p.i
	var out []byte
	for p.i < len(p.b) {
		switch c := p.b[p.i]; {
		case c == '"':
			s := p.b[start:p.i]
			if out != nil {
				s = append(out, s...)
			}
			p.i++
			return string(s), utf8.Valid(s)
		case c == '\\':
			if p.i+1 >= len(p.b) || p.b[p.i+1] != '"' && p.b[p.i+1] != '\\' {
				return "", false
			}
			out = append(append(out, p.b[start:p.i]...), p.b[p.i+1])
			p.i += 2
			start = p.i
		case c < ' ':
			return "", false
		default:
			p.i++
		}
	}
	return "", false
}

// cookieHeaderPickable reports whether parse_cookies_header, found on owner,
// is Rack::Utils' own, called on the module.
func (mrb *MrbState) cookieHeaderPickable(owner *RClass) bool {
	st := &mrb.cookies
	if st.rackSerial != mrb.constSerial {
		st.rackSerial = mrb.constSerial
		st.rackOK = false
		st.rackGuard.reset()
		if _, ok := railsPart(railsparts.CookieHeader, true); ok {
			if utils, _ := resolveSnapshotOwner(mrb, "Rack::Utils"); utils != nil {
				st.parseM, st.unescapeM = mrb.Intern("parse_cookies_header"), mrb.Intern("unescape")
				st.rackUtils = mrb.singletonClassOf(&utils.RBasic)
				st.rackGuard.addMethods(st.rackUtils, st.parseM, st.unescapeM)
				st.rackOK = true
			}
		}
	}
	return st.rackOK && owner == st.rackUtils
}

// cookieHeader is Rack::Utils.parse_cookies_header(header), for a header of
// name=value pairs in ASCII whose escapes are right.
func (mrb *MrbState) cookieHeader(_, header Value) (Value, bool) {
	st := &mrb.cookies
	if header.Type() != MrbTTString || !strPlain7(header.str()) || !st.rackGuard.unpatched() {
		return nilValue, false
	}
	enc := header.str().flags & strEncodingMask
	b := bytes.Clone(header.str().bytes())
	ai := mrb.GCArenaSave()
	out := mrb.HashNew()
	mrb.GCProtect(out)
	h := out.hash()
	for len(b) > 0 {
		var pair []byte
		pair, b, _ = bytes.Cut(b, []byte(";"))
		b = bytes.TrimLeft(b, " ")
		if len(pair) == 0 {
			continue
		}
		name, value, ok := bytes.Cut(pair, []byte("="))
		if !ok {
			mrb.GCArenaRestore(ai)
			return nilValue, false
		}
		if _, seen := h.getStrBytes(name); seen {
			continue
		}
		if value, ok = formUnescape(value); !ok {
			mrb.GCArenaRestore(ai)
			return nilValue, false
		}
		k := mrb.StrNew(string(name))
		k.str().flags |= enc
		mrb.GCProtect(k)
		v := mrb.StrNew(string(value))
		mrb.GCProtect(v)
		mrb.HashSet(out, k.Freeze(), v)
	}
	mrb.GCArenaRestore(ai)
	mrb.GCProtect(out)
	return out, true
}

// formUnescape is URI.decode_www_form_component(b), which b may be changed
// for; not ok when that raises.
func formUnescape(b []byte) ([]byte, bool) {
	if bytes.IndexByte(b, '%') < 0 && bytes.IndexByte(b, '+') < 0 {
		return b, true
	}
	n := 0
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch c {
		case '+':
			c = ' '
		case '%':
			if i+2 >= len(b) {
				return nil, false
			}
			var x [1]byte
			if _, err := hex.Decode(x[:], b[i+1:i+3]); err != nil {
				return nil, false
			}
			c = x[0]
			i += 2
		}
		b[n] = c
		n++
	}
	return b[:n], true
}
