package pure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/railsparts"
)

// miniCookies is Rails' signed and encrypted cookie jars in small, with the
// cryptography given by the test (Crypto). The gems themselves are tested in
// cmd/orubyc (testdata/rails_shortcuts/cookies.rb).
const miniCookies = `
class Time; def utc = self; def getutc = self; def iso8601(n) = "2099-01-01T00:00:00.000Z"; end
class String; def as_json(*) = self; end
class Hash; def as_json(*) = self; end
class Array; def as_json(*) = self; end
class Integer; def as_json(*) = self; end
class NilClass; def as_json(*) = self; end
class TrueClass; def as_json(*) = self; end
class FalseClass; def as_json(*) = self; end
module Rack; module Utils
  def self.unescape(s, e = nil) = Crypto.unescape(s)
  def self.parse_cookies_header(value)
    return {} unless value
    value.split(";").map(&:lstrip).each_with_object({}) do |cookie, cookies|
      next if cookie.empty?
      key, value = cookie.split("=", 2)
      cookies[key] = (unescape(value) rescue value) unless cookies.key?(key)
    end
  end
end; end
module ActionPack; module VERSION; MAJOR = 8; MINOR = 1; end; end
module ActiveSupport
  class TimeWithZone; end
  def self.parse_json_times = false
  module JSON
    def self.decode(s, **) = Crypto.json(s)
    def self.encode(v) = case v
      when Hash then "{" + v.map { |k, x| encode(k.to_s) + ":" + encode(x) }.join(",") + "}"
      when Array then "[" + v.map { |x| encode(x) }.join(",") + "]"
      when nil then "null"
      when Symbol then encode(v.to_s)
      when String then '"' + v.gsub("\\") { "\\\\" }.gsub('"') { "\\\"" } + '"'
      else v.to_s
      end
  end
  module Messages
    module Rotator; def read_message(m, **o) = super; end
    module Metadata; end
    module SerializerWithFallback
      module JsonWithFallback; def self.load(s) = ActiveSupport::JSON.decode(s); def self.dump(v) = ActiveSupport::JSON.encode(v); end
    end
    class Codec
      include Metadata
      def envelope(text, exp, pur) = %({"_rails":{"message":"#{[text].pack("m0")}","exp":#{exp ? %("#{exp}") : "null"},"pur":"#{pur}"}})
      def inside(e, pur)
        h = ActiveSupport::JSON.decode(e)["_rails"]
        h["message"].unpack1("m") if h["pur"] == pur
      end
    end
  end
  class MessageEncryptor < Messages::Codec
    prepend Messages::Rotator
    module NullSerializer; end
    def initialize(secret, cipher) = (@secret, @cipher, @serializer = secret, cipher, NullSerializer)
    def encrypt_and_sign(t, exp, pur) = Crypto.seal(@secret, envelope(t, exp, pur))
    def decrypt_and_verify(m, pur) = (e = Crypto.open(@secret, m)) && inside(e, pur)
  end
  class MessageVerifier < Messages::Codec
    prepend Messages::Rotator
    def initialize(secret, digest) = (@secret, @digest, @serializer = secret, digest, MessageEncryptor::NullSerializer)
    def generate(t, exp, pur) = (d = [envelope(t, exp, pur)].pack("m0")) + "--" + Crypto.hmac(@secret, d)
    def verified(m, pur) = (d, s = m.split("--"); s == Crypto.hmac(@secret, d) ? inside(d.unpack1("m"), pur) : nil)
  end
end
module ActionDispatch
  module RequestCookieMethods
    def get(k) = @env["action_dispatch." + k]
    def key_generator = get("key_generator")
    def signed_cookie_salt = get("signed_cookie_salt")
    def authenticated_encrypted_cookie_salt = get("authenticated_encrypted_cookie_salt")
    def use_authenticated_cookie_encryption = get("use_authenticated_cookie_encryption")
    def encrypted_cookie_cipher = get("encrypted_cookie_cipher")
    def signed_cookie_digest = get("signed_cookie_digest")
    def cookies_serializer = get("cookies_serializer")
    def use_cookies_with_metadata = get("use_cookies_with_metadata")
  end
  class Request; include RequestCookieMethods; def initialize(env) = @env = env; end
  class Cookies
    class CookieJar
      attr_reader :request
      def initialize(request, cookies = {}) = (@request, @cookies = request, cookies)
      def [](name) = @cookies[name.to_s]
      def []=(name, options)
        raise "refused" if name.to_s == "refused"
        @cookies[name.to_s] = options[:value]
      end
      def raw = @cookies
    end
    class AbstractCookieJar
      def initialize(parent) = @parent_jar = parent
      def [](name)
        if data = @parent_jar[name.to_s]
          parse(name, data, purpose: "cookie.#{name}")
        end
      end
      def []=(name, options)
        options = { value: options } unless options.is_a?(Hash)
        commit(name, options)
        @parent_jar[name] = options
      end
      def request = @parent_jar.request
      def exp(o) = o[:expires]&.getutc&.iso8601(3)
    end
    module SerializedCookieJars
      J = ActiveSupport::Messages::SerializerWithFallback::JsonWithFallback
    end
    class SignedKeyRotatingCookieJar < AbstractCookieJar
      include SerializedCookieJars
      def initialize(parent) = (super; @verifier = ActiveSupport::MessageVerifier.new(request.key_generator.call(request.signed_cookie_salt), request.signed_cookie_digest || "SHA1"))
      def parse(name, m, purpose:) = (t = @verifier.verified(m, purpose)) && J.load(t)
      def commit(name, o) = o[:value] = @verifier.generate(J.dump(o[:value]), exp(o), "cookie.#{name}")
    end
    class EncryptedKeyRotatingCookieJar < AbstractCookieJar
      include SerializedCookieJars
      def initialize(parent) = (super; @encryptor = ActiveSupport::MessageEncryptor.new(request.key_generator.call(request.authenticated_encrypted_cookie_salt), "aes-256-gcm"))
      def parse(name, m, purpose:) = (t = @encryptor.decrypt_and_verify(m, purpose)) && J.load(t)
      def commit(name, o) = o[:value] = @encryptor.encrypt_and_sign(J.dump(o[:value]), exp(o), "cookie.#{name}")
    end
  end
end
ENV_ = { "action_dispatch.key_generator" => ->(s) { (s * 32)[0, 32] }, "action_dispatch.signed_cookie_salt" => "ab", "action_dispatch.authenticated_encrypted_cookie_salt" => "cd",
  "action_dispatch.use_authenticated_cookie_encryption" => true, "action_dispatch.cookies_serializer" => :json, "action_dispatch.use_cookies_with_metadata" => true }
JARS = [ActionDispatch::Cookies::SignedKeyRotatingCookieJar, ActionDispatch::Cookies::EncryptedKeyRotatingCookieJar]
out = []
session = { "session_id" => "a" * 32, "n" => [1, -2, nil, true, false, {}], "q" => "a\"b\\", "u" => "žena" }
run = lambda do |env|
  JARS.each do |cls|
    jar = ActionDispatch::Cookies::CookieJar.new(ActionDispatch::Request.new(env))
    j = cls.new(jar)
    out << [cls.name, :missing, j[:c], j["d"]].inspect
    [session, "x", 7, "", [], "x" * 300].each do |v|
      r = (j[:c] = { value: v })
      out << [jar.raw["c"].size, j[:c], j["c"], j[:c].frozen?].inspect
      other = ActionDispatch::Cookies::CookieJar.new(ActionDispatch::Request.new(env), { "d" => jar.raw["c"], "c" => (jar.raw["c"][0] == "e" ? "f" : "e") + jar.raw["c"][1..] })
      out << [cls.new(other)[:d], cls.new(other)[:c]].inspect
    end
    j[:e] = { value: "x", expires: Time.new }
    out << [jar.raw["e"].size, j[:e]].inspect
    out << (begin; j[:refused] = 1; rescue => e; e.message; end)
  end
end
3.times { run.(ENV_); run.(ENV_.merge("action_dispatch.signed_cookie_salt" => "xy", "action_dispatch.authenticated_encrypted_cookie_salt" => "zz")) }
["a=1; b=2;;c=%41+x", "a=1; a=2", "a=; =b", "a=%zz", "a=1;b= 2 "].each { |h| 2.times { out << Rack::Utils.parse_cookies_header(h).inspect } }
# what the application changes is Ruby's again
class ActionDispatch::Cookies::SignedKeyRotatingCookieJar; def parse(*, **) = :mine; end
run.(ENV_)
out.join("\n")
`

func TestCookieJarParity(t *testing.T) {
	bin := compile(t, miniCookies, false)
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Cookies: 0, railsparts.CookieHeader: 0})
	run := func(off bool) string {
		saved := idiomsOff
		idiomsOff = off
		defer func() { idiomsOff = saved }()
		mrb := Open()
		defer mrb.Close()
		defineTestCrypto(mrb)
		v, err := mrb.LoadIrepBytes(bin)
		if err != nil {
			t.Fatal(err)
		}
		return mrb.String(v)
	}
	before := cookieCounts.reads.Load() + cookieCounts.writes.Load()
	ruby := run(true)
	if n := cookieCounts.reads.Load() + cookieCounts.writes.Load() - before; n != 0 {
		t.Fatalf("%d cookies by Go with the catalog off", n)
	}
	fast := run(false)
	sameLines(t, ruby, fast)
	if n := cookieCounts.reads.Load() + cookieCounts.writes.Load() - before; n < 200 {
		t.Errorf("only %d cookies by Go", n)
	}
	for _, want := range []string{`"session_id"`, ":mine", "refused", `"c" => "A x"`} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the results", want)
		}
	}
}

// defineTestCrypto defines the module Crypto of miniCookies.
func defineTestCrypto(mrb *MrbState) {
	m := mrb.DefineModule("Crypto")
	str := func(b []byte) Value { return mrb.StrNew(string(b)) }
	arg := func(mrb *MrbState, i int) []byte { return []byte(mrb.String(mrb.GetArgs().Item(i))) }
	gcm := func(key []byte) cipher.AEAD {
		block, _ := aes.NewCipher(key)
		a, _ := cipher.NewGCM(block)
		return a
	}
	m.DefineClassMethodV("hmac", func(mrb *MrbState, _ Value) Value {
		h := hmac.New(sha1.New, arg(mrb, 0))
		h.Write(arg(mrb, 1))
		return str([]byte(hex.EncodeToString(h.Sum(nil))))
	}, ArgsReq(2))
	m.DefineClassMethodV("seal", func(mrb *MrbState, _ Value) Value {
		iv := make([]byte, 12)
		rand.Read(iv)
		text := arg(mrb, 1)
		s := gcm(arg(mrb, 0)).Seal(nil, iv, text, nil)
		return str([]byte(b64(s[:len(text)]) + "--" + b64(iv) + "--" + b64(s[len(text):])))
	}, ArgsReq(2))
	m.DefineClassMethodV("open", func(mrb *MrbState, _ Value) Value {
		p := strings.Split(string(arg(mrb, 1)), "--")
		data, _ := strictBase64([]byte(p[0]))
		iv, _ := strictBase64([]byte(p[1]))
		tag, _ := strictBase64([]byte(p[2]))
		out, err := gcm(arg(mrb, 0)).Open(nil, iv, append(data, tag...), nil)
		if err != nil {
			return nilValue
		}
		return str(out)
	}, ArgsReq(2))
	m.DefineClassMethodV("json", func(mrb *MrbState, _ Value) Value {
		p := jsonCookie{mrb: mrb, b: arg(mrb, 0)}
		v, _ := p.value(0)
		return v
	}, ArgsReq(1))
	m.DefineClassMethodV("unescape", func(mrb *MrbState, _ Value) Value {
		b, ok := formUnescape(arg(mrb, 0))
		if !ok {
			return mrb.Raise(mrb.EArgumentError(), "invalid %-encoding")
		}
		return str(b)
	}, ArgsReq(1))
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
