# Signed and encrypted cookies (pure/cookie_fast.go). What is written is
# random, so each message is read back by Ruby's own encryptor too.
require "action_controller"
require "active_support/all"
require "action_dispatch"
ActionDispatch::Request; ActionDispatch::Cookies
require "active_support/key_generator"
require "active_support/messages/rotation_configuration"
Time.zone = "UTC"
LINES = []
def show(l) = LINES << "#{l} #{begin; r = yield; "#{r.class} #{r.inspect}"; rescue => e; "#{e.class}: #{e.message}"; end}"
GEN = ActiveSupport::CachingKeyGenerator.new(ActiveSupport::KeyGenerator.new("secret" * 6, iterations: 10))
ROT = ActiveSupport::Messages::RotationConfiguration.new
ROT.rotate :encrypted, GEN.generate_key("old enc", 32), cipher: "aes-256-gcm"
ROT.rotate :signed, GEN.generate_key("old sig"), digest: "SHA256"
BASE = { "REQUEST_METHOD" => "GET", "HTTP_HOST" => "www.example.com", "rack.url_scheme" => "http", "action_dispatch.key_generator" => GEN,
  "action_dispatch.signed_cookie_salt" => "signed cookie", "action_dispatch.encrypted_cookie_salt" => "encrypted cookie",
  "action_dispatch.encrypted_signed_cookie_salt" => "signed encrypted cookie", "action_dispatch.authenticated_encrypted_cookie_salt" => "authenticated encrypted cookie",
  "action_dispatch.use_authenticated_cookie_encryption" => true, "action_dispatch.encrypted_cookie_cipher" => nil, "action_dispatch.signed_cookie_digest" => nil,
  "action_dispatch.secret_key_base" => "x" * 64, "action_dispatch.cookies_serializer" => :json, "action_dispatch.cookies_digest" => nil,
  "action_dispatch.cookies_rotations" => ROT, "action_dispatch.cookies_same_site_protection" => ->(_) { :lax }, "action_dispatch.use_cookies_with_metadata" => true }
GC.start
def request(env = {}, cookies = nil)
  req = ActionDispatch::Request.new(BASE.merge(env))
  req.set_header("HTTP_COOKIE", cookies.map { |k, v| "#{k}=#{Rack::Utils.escape(v)}" }.join("; ")) if cookies
  req
end
def raw(jar) = jar.instance_variable_get(:@cookies)
# the envelope, read by the encryptor itself
def inside(jar, kind, name)
  message = raw(jar)[name.to_s]
  text = kind == :signed ? message.split("--").first.unpack1("m") : jar.encrypted.send(:encryptor).send(:decrypt, message)
  [message.encoding, message.frozen?, message.size, text, text.encoding.to_s.size > 0]
rescue => e
  e.class
end
class Str2 < String; end
values = { str: "token", empty: "", quote: %q(a"b\c), utf8: "žena 日本", html: "<b>&", ctl: "a\nb\x00", del: "a\x7f", sep: "a\u2028b", bin: "\xff\xfe".b, latin: "caf\xe9".dup.force_encoding("ISO-8859-1"), ascii: "abc".b,
  int: 42, neg: -7, zero: 0, big: 12345678901234567890, big18: 999999999999999999, float: 1.5, t: true, f: false, null: nil, sym: :sym, time: Time.utc(2026, 1, 2), dur: 5.minutes, sub: Str2.new("x"),
  safe: "x".html_safe, arr: [1, "a", nil, [true]], ea: [], eh: {}, sess: { "session_id" => "a" * 32, "_csrf_token" => "b" * 43, "user" => 7, "flash" => { "discard" => [], "flashes" => { "notice" => "Hi there" } } },
  symk: { a: 1 }, mixed: { "a" => 1, a: 2 }, hwia: { a: { b: 1 } }.with_indifferent_access, intk: { 1 => 2 }, deep: 40.times.inject("x") { |a, _| [a] }, large: "x" * 2300, over: "y" * 4000, params: ActionController::Parameters.new(a: 1) }
envs = { json: {}, hybrid: { "action_dispatch.cookies_serializer" => :hybrid }, marshal: { "action_dispatch.cookies_serializer" => :marshal }, sha256: { "action_dispatch.signed_cookie_digest" => "SHA256" },
  sha512: { "action_dispatch.signed_cookie_digest" => "SHA512" }, nometa: { "action_dispatch.use_cookies_with_metadata" => false }, cbc: { "action_dispatch.use_authenticated_cookie_encryption" => false }, g128: { "action_dispatch.encrypted_cookie_cipher" => "aes-128-gcm" } }
at = Time.now + 3600
opts = { none: {}, http: { httponly: true, path: "/x" }, exp: { expires: at }, twz: { expires: at.in_time_zone("Belgrade") }, dur: { expires: 1.hour }, past: { expires: Time.now - 5 }, date: { expires: Date.new(2099, 1, 1) } }
def exp_of(t) = t.to_s.gsub(/"exp":"[^"]*"/) { |e| e.size.to_s }
GC.start
3.times do |round|
  envs.each do |en, env|
    %i[signed encrypted].each do |kind|
      values.each do |vn, v|
        written = nil
        show([round, en, kind, vn, :write]) do
          jar = request(env).cookie_jar
          given = { value: v }
          got = (jar.send(kind)[:c] = given)
          written = raw(jar)["c"]
          [got.equal?(given), inside(jar, kind, :c), given.keys, given[:value].equal?(written), jar.instance_variable_get(:@set_cookies).keys]
        end
        next unless written
        show([round, en, kind, vn, :read]) { j = request(env, { "c" => written }).cookie_jar; r = j.send(kind)["c"]; [r, r.class, r.frozen?, (r.encoding if r.is_a?(String)), (r.keys.map(&:frozen?) if r.is_a?(Hash)), j.instance_variable_get(:@set_cookies).keys] }
        show([round, en, kind, vn, :other]) { request(env, { "d" => written }).cookie_jar.send(kind)[:d] }
      end
    end
  end
  %i[signed encrypted].each do |kind|
    opts.each do |on, o|
      jar = request.cookie_jar
      show([kind, on]) { given = { value: "v" }.merge(o); jar.send(kind)["c"] = given; i = inside(jar, kind, :c); [exp_of(i[3]), i[3].to_s[/"exp":"([^"]*)"/, 1] == (o[:expires].respond_to?(:getutc) ? o[:expires].getutc.iso8601(3) : nil), given.except(:value, :expires), given[:expires].class, (given[:expires].utc? if given[:expires].is_a?(Time))] }
      show([kind, on, :back]) { request({}, { "c" => raw(jar)["c"] }).cookie_jar.send(kind)["c"] }
    end
    jar = request.cookie_jar
    show([kind, :plain]) { jar.send(kind)[:c] = "plain"; [jar.send(kind)[:c], inside(jar, kind, :c)] }
    show([kind, :strkey]) { jar.send(kind)[:s] = { "value" => "s" }; jar.send(kind)[:s] }
    show([kind, :frozen]) { jar.send(kind)[:z] = { value: 1 }.freeze }
    show([kind, :default]) { jar.send(kind)[:z] = Hash.new(5) ; jar.send(kind)[:z] }
    show([kind, :permanent]) { jar.permanent.send(kind)[:p] = "perm"; [jar.send(kind)[:p], jar.instance_variable_get(:@set_cookies)["p"][:expires].year] }
    show([kind, :perm2]) { jar.send(kind).permanent[:p] = "perm"; jar.send(kind)[:p] }
    show([kind, :missing]) { [jar.send(kind)[:nope], jar.send(kind)["nope"], jar.send(kind)[nil]] }
    show([kind, :names]) { ["a b", "a\"b", "ž", "a<b", ""].map { |n| jar.send(kind)[n] = "v"; [jar.send(kind)[n], inside(jar, kind, n)[3]] } }
    good = raw(jar)["c"]
    bad = { cut: good[0..-2], flip: good.sub(/\A./) { |c| c == "A" ? "B" : "A" }, tag: good[0..-3] + "AA", nosep: good.delete("-"), empty: "", sep: "--", junk: "hello", nl: good.sub("--", "\n--"), up: good.upcase, uni: good + "ž", pad: good + "==" , long: good * 2 }
    bad.each { |n, m| show([kind, :bad, n]) { request({}, { "c" => m }).cookie_jar.send(kind)[:c] } }
    # made with the older, rotated keys: read, and written anew
    show([kind, :rotated]) do
      o = kind == :signed ? ActiveSupport::MessageVerifier.new(GEN.generate_key("old sig"), digest: "SHA256", serializer: ActiveSupport::MessageEncryptor::NullSerializer) : ActiveSupport::MessageEncryptor.new(GEN.generate_key("old enc", 32), cipher: "aes-256-gcm", serializer: ActiveSupport::MessageEncryptor::NullSerializer)
      m = kind == :signed ? o.generate('"old"', purpose: "cookie.c") : o.encrypt_and_sign('"old"', purpose: "cookie.c")
      j = request({}, { "c" => m }).cookie_jar
      [j.send(kind)[:c], j.instance_variable_get(:@set_cookies).keys]
    end
    %w[[1,2.5] {"a":1}\  nul "\u0041" {"a":1,"a":2} [1,] /*c*/1 -0 01 1e3 [[]] ""].each do |text|
      show([kind, :json, text]) do
        r = request; e = r.cookie_jar.send(kind).send(kind == :signed ? :verifier : :encryptor)
        m = kind == :signed ? e.generate(text, purpose: "cookie.c") : e.encrypt_and_sign(text, purpose: "cookie.c")
        request({}, { "c" => m }).cookie_jar.send(kind)[:c]
      end
    end
    show([kind, :expired]) { j = request.cookie_jar; j.send(kind)[:c] = { value: 1, expires: Time.now + 0.05 }; a = request({}, { "c" => raw(j)["c"] }).cookie_jar.send(kind)[:c]; sleep 0.06; [a, request({}, { "c" => raw(j)["c"] }).cookie_jar.send(kind)[:c]] }
  end
  ActiveSupport.parse_json_times = round == 0
  show(:times) { j = request.cookie_jar; j.signed[:c] = "2026-01-02"; j.signed[:c] }
  ActiveSupport.parse_json_times = false
  ActiveSupport.escape_html_entities_in_json = !ActiveSupport.escape_html_entities_in_json
end
3.times do
  ["a=1", "a=1; b=2", "a=1;b=2;;  c=3 ; ", "a", "a; b=1", "=x", "=", "a=", "a==b=", "a=1; a=2", "a=%41+%e2%82%ac", "a=%zz; b=1", "a=%4", "a=100%", "a=%FF", " a=1", "a =1", "a=1,b=2", "a=\tx", "", ";", "ž=1", "a=\xff".b, "b=1".b, "a=1\n; b=2", nil,
   "%61=1", "a=1;\tb=2", "a=%c3%a9".encode("US-ASCII")].each do |h|
    show([:header, h]) { r = Rack::Utils.parse_cookies_header(h); [r, r.keys.map { |k| [k.encoding, k.frozen?] }, r.values.map { |v| v && [v.encoding, v.frozen?, v.valid_encoding?] }, r.default] }
  end
end
# the application changes what Rails does: Go must stop
class String; def as_json(*) = "json:#{self}"; end
show(:patched_as_json) { j = request.cookie_jar; j.signed[:c] = "x"; j.signed[:c] }
class ActiveSupport::MessageVerifier; def generate_digest(d) = "0" * 40; end
show(:patched_digest) { j = request.cookie_jar; j.signed[:c] = "x"; [raw(j)["c"][-40..], j.signed[:c]] }
class ActionDispatch::Request; def signed_cookie_digest = "SHA256"; end
class ActionDispatch::Cookies::EncryptedKeyRotatingCookieJar; def parse(*, **) = :mine; end
show(:patched_parse) { j = request.cookie_jar; j.encrypted[:c] = "x"; j.encrypted[:c] }
module Rack::Utils; def self.unescape(s, e = nil) = "mine"; end
show(:patched_unescape) { Rack::Utils.parse_cookies_header("a=1") }
puts LINES
