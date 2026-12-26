require "uri"

# --- URI.parse ---
t("parse: full http URL") {
  u = URI.parse("http://user:pass@example.com:8080/a/b?x=1&y=2#frag")
  [u.scheme, u.user, u.password, u.host, u.port, u.path, u.query, u.fragment]
}
t("parse: https default port 443") {
  u = URI.parse("https://example.com/path")
  [u.scheme, u.port, u.default_port, u.class]
}
t("parse: ftp default port 21") {
  u = URI.parse("ftp://files.example.com/pub")
  [u.scheme, u.port, u.default_port]
}
t("parse: mailto URI") {
  u = URI.parse("mailto:alice@example.com?subject=Hi")
  [u.scheme, u.to, u.query]
}
t("parse: IPv6 host and hostname") {
  u = URI.parse("http://[::1]:3000/test")
  [u.host, u.hostname, u.port]
}
t("parse: IPv4 host") {
  u = URI.parse("http://127.0.0.1:9000/")
  [u.host, u.hostname, u.port]
}
t("parse: relative path") {
  u = URI.parse("/a/b?q=1#top")
  [u.class, u.scheme, u.path, u.query, u.fragment, u.relative?, u.absolute?]
}
t("parse: empty string returns generic URI") {
  u = URI.parse("")
  [u.path, u.relative?, u.to_s]
}
t("parse: empty query and fragment preserved") {
  u = URI.parse("http://example.com?#")
  [u.query, u.fragment, u.to_s]
}
t("parse: invalid space raises InvalidURIError") { URI.parse("http://exa mple.com") }
t("parse: invalid port raises InvalidURIError") { URI.parse("http://example.com:abc/") }
t("parse: nil raises InvalidURIError") { URI.parse(nil) }
t("parse: userinfo without password") {
  u = URI.parse("http://alice@example.com/")
  [u.userinfo, u.user, u.password]
}
t("parse: hierarchical? http vs mailto") {
  [URI.parse("http://example.com").hierarchical?, URI.parse("mailto:a@b.com").hierarchical?]
}

# --- URI.split ---
t("split: full URL returns 9 elements") {
  URI.split("http://u:p@example.com:8080/a/b?q=1#f")
}
t("split: relative URL") { URI.split("/only/path?x=2") }
t("split: opaque mailto") { URI.split("mailto:a@b.com") }
t("split: invalid raises InvalidURIError") { URI.split("bad uri") }

# --- URI.join ---
t("join: base plus relative file") { URI.join("http://example.com/a/b", "c").to_s }
t("join: base plus dot slash") { URI.join("http://example.com/a/b", "./c").to_s }
t("join: base plus parent dotdot") { URI.join("http://example.com/a/b/c", "../d").to_s }
t("join: base plus absolute path") { URI.join("http://example.com/a/b", "/root").to_s }
t("join: base plus query only") { URI.join("http://example.com/a/b", "?q=1").to_s }
t("join: base plus fragment only") { URI.join("http://example.com/a/b?q=1", "#sec").to_s }
t("join: full URL overrides base") { URI.join("http://example.com/a", "https://other.org/z").to_s }
t("join: multiple segments") { URI.join("http://example.com/", "a/", "b/", "c.html").to_s }

# --- www_form / uri_component encoding ---
t("encode_www_form: hash pairs") { URI.encode_www_form({ a: 1, b: "hello world" }) }
t("encode_www_form: repeated keys") { URI.encode_www_form([["a", "1"], ["a", "2"]]) }
t("encode_www_form: nil value emits bare key") { URI.encode_www_form([["flag", nil], ["k", "v"]]) }
t("encode_www_form: empty value emits equals") { URI.encode_www_form([["k", ""]]) }
t("encode_www_form: UTF-8 percent-encoded") { URI.encode_www_form([["q", "café"]]) }
t("decode_www_form: spaces from plus and percent") { URI.decode_www_form("a=hello+world&b=x%20y") }
t("decode_www_form: bare key and empty value") { URI.decode_www_form("flag&k=") }
t("decode_www_form: empty string returns []") { URI.decode_www_form("") }
t("encode_www_form_component: space is plus") { URI.encode_www_form_component("a b/c+d") }
t("decode_www_form_component: plus is space") { URI.decode_www_form_component("a+b%2Bc%2Fd") }
t("encode_uri_component: space is %20") { URI.encode_uri_component("a b/c+d") }
t("decode_uri_component: plus stays plus") { URI.decode_uri_component("a%20b+c%2Fd") }

# --- Instance methods / build / setters / normalize / merge / route ---
t("build: HTTP from hash") {
  URI::HTTP.build(host: "example.com", port: 8080, path: "/hi", query: "a=1", fragment: "top").to_s
}
t("build: HTTPS omits default port 443") {
  URI::HTTPS.build(host: "example.com", port: 443, path: "/").to_s
}
t("request_uri: path and query") {
  [URI.parse("http://example.com").request_uri, URI.parse("http://example.com/a?b=1").request_uri]
}
t("origin: scheme host and non-default port") {
  [URI.parse("https://example.com/a").origin, URI.parse("http://example.com:8080/a").origin]
}
t("normalize: lowercases scheme and host and adds slash") {
  URI.parse("HTTP://EXAMPLE.COM").normalize.to_s
}
t("normalize: drops default port") {
  URI.parse("http://example.com:80/a").normalize.to_s
}
t("merge: relative path") {
  (URI.parse("http://example.com/a/b") + "c").to_s
}
t("route_from: sibling path") {
  URI.parse("http://example.com/a/b").route_from("http://example.com/a/c").to_s
}
t("route_from: parent directory") {
  URI.parse("http://example.com/x/y").route_from("http://example.com/a/b/c").to_s
}
t("route_to: returns relative path") {
  URI.parse("http://example.com/a/b").route_to("http://example.com/a/d").to_s
}
t("select: picks requested components") {
  URI.parse("http://example.com:8080/p?q=1#f").select(:scheme, :host, :port, :fragment)
}
t("==: equal URIs with same normalized fields") {
  URI.parse("http://example.com/a") == URI.parse("http://EXAMPLE.COM:80/a")
}
t("eql?: equal URIs") {
  URI.parse("http://example.com/a").eql?(URI.parse("http://example.com/a"))
}
t("hash: equal URIs share hash") {
  URI.parse("http://example.com/a").hash == URI.parse("http://example.com/a").hash
}
t("==: different paths not equal") {
  URI.parse("http://example.com/a") == URI.parse("http://example.com/b")
}
t("setter: host= updates URL") {
  u = URI.parse("http://old.com/a")
  u.host = "new.com"
  u.to_s
}
t("setter: port= updates URL") {
  u = URI.parse("http://example.com/a")
  u.port = 9090
  u.to_s
}
t("setter: path= updates URL") {
  u = URI.parse("http://example.com/a")
  u.path = "/b/c"
  u.to_s
}
t("setter: query= and fragment=") {
  u = URI.parse("http://example.com/a")
  u.query = "k=v"
  u.fragment = "end"
  u.to_s
}
t("setter: invalid path without leading slash raises InvalidComponentError") {
  u = URI.parse("http://example.com/a")
  u.path = "no_slash"
}
t("setter: invalid host raises InvalidComponentError") {
  u = URI.parse("http://example.com/a")
  u.host = "bad host"
}
t("dup: independent copy") {
  u = URI.parse("http://example.com/a")
  d = u.dup
  d.path = "/b"
  [u.to_s, d.to_s]
}
t("chain: parse normalize join to_s") {
  URI.parse("HTTP://EXAMPLE.COM:80/app/").normalize.merge("users/1?active=true").to_s
}
