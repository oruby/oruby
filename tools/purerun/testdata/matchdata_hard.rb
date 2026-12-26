# Hard cases for MatchData (no # class: header)

MD_BASIC = /(?<word>[a-z]+)-(?<num>\d+)/.match("pre foo-42 post")
MD_OPT = /(?<a>\w+)(?:-(?<b>\w+))?/.match("hello")
MD_UTF8 = /(?<x>é+)/.match("aéébé")
MD_DUP = /(?<v>\d)|(?<v>[a-z])/.match("x")

# --- [] / captures / values_at ---
t("[]: index 0 is full match") { MD_BASIC[0] }
t("[]: positive group index") { MD_BASIC[1] }
t("[]: index 2") { MD_BASIC[2] }
t("[]: negative index") { MD_BASIC[-1] }
t("[]: out of range returns nil") { MD_BASIC[10] }
t("[]: start and length") { MD_BASIC[1, 2] }
t("[]: inclusive range") { MD_BASIC[0..1] }
t("[]: exclusive range") { MD_BASIC[0...2] }
t("[]: endless range") { MD_BASIC[1..] }
t("[]: beginless range") { MD_BASIC[..1] }
t("[]: symbol named capture") { MD_BASIC[:word] }
t("[]: string named capture") { MD_BASIC["num"] }
t("[]: unknown name raises IndexError") { MD_BASIC[:nope] }
t("[]: unmatched optional capture is nil") { MD_OPT[:b] }
t("[]: duplicate named capture returns matched one") { MD_DUP[:v] }
t("captures: excludes full match") { MD_BASIC.captures }
t("captures: unmatched optional is nil") { MD_OPT.captures }
t("values_at: int and negative") { MD_BASIC.values_at(0, -1) }
t("values_at: symbol and string names") { MD_BASIC.values_at(:num, "word") }
t("values_at: range") { MD_BASIC.values_at(1..2) }
t("values_at: unmatched optional") { MD_OPT.values_at(1, 2) }

# --- named_captures / names / deconstruct / deconstruct_keys ---
t("names: returns capture names") { MD_BASIC.names }
t("named_captures: string keys by default") { MD_BASIC.named_captures }
t("named_captures: symbolize_names true") { MD_BASIC.named_captures(symbolize_names: true) }
t("named_captures: unmatched optional is nil") { MD_OPT.named_captures }
t("deconstruct: returns captures array") { MD_BASIC.deconstruct }
t("deconstruct_keys: nil returns all named") { MD_BASIC.deconstruct_keys(nil) }
t("deconstruct_keys: subset of keys") { MD_BASIC.deconstruct_keys([:word]) }
t("deconstruct_keys: unknown key ignored") { MD_BASIC.deconstruct_keys([:word, :missing]) }
t("pattern: array match") {
  case MD_BASIC
  in [w, n] then "#{w}=#{n}"
  end
}
t("pattern: hash match") {
  case MD_BASIC
  in { word: w, num: "42" } then w
  end
}

# --- begin / end / offset / match / match_length ---
t("begin: group 0 and 1 and 2") { [MD_BASIC.begin(0), MD_BASIC.begin(1), MD_BASIC.begin(2)] }
t("begin: named capture symbol") { MD_BASIC.begin(:num) }
t("end: group 0 and 1 and 2") { [MD_BASIC.end(0), MD_BASIC.end(1), MD_BASIC.end(2)] }
t("end: named capture string") { MD_BASIC.end("word") }
t("offset: returns [begin, end]") { MD_BASIC.offset(0) }
t("offset: named capture") { MD_BASIC.offset(:num) }
t("begin: unmatched optional returns nil") { MD_OPT.begin(2) }
t("end: unmatched optional returns nil") { MD_OPT.end(:b) }
t("offset: unmatched optional returns [nil, nil]") { MD_OPT.offset(:b) }
t("match: by index and name") { [MD_BASIC.match(1), MD_BASIC.match(:num)] }
t("match: unmatched optional returns nil") { MD_OPT.match(:b) }
t("match_length: by index and name") { [MD_BASIC.match_length(1), MD_BASIC.match_length(:num)] }
t("match_length: unmatched optional returns nil") { MD_OPT.match_length(:b) }

# --- UTF-8 char offsets vs byte offsets ---
t("utf8: begin and end are char offsets") { [MD_UTF8.begin(0), MD_UTF8.end(0)] }
t("utf8: offset char positions") { MD_UTF8.offset(:x) }
t("utf8: bytebegin and byteend are byte offsets") { [MD_UTF8.bytebegin(0), MD_UTF8.byteend(0)] }
t("utf8: byteoffset named capture") { MD_UTF8.byteoffset(:x) }
t("utf8: pre_match and post_match") { [MD_UTF8.pre_match, MD_UTF8.post_match] }

# --- pre_match / post_match / string / to_a / to_s / length / size / regexp ---
t("pre_match: basic") { MD_BASIC.pre_match }
t("post_match: basic") { MD_BASIC.post_match }
t("string: returns frozen copy") { s = MD_BASIC.string; [s, s.frozen?] }
t("to_a: full match plus captures") { MD_BASIC.to_a }
t("to_s: equals full match") { MD_BASIC.to_s }
t("length: equals size") { [MD_BASIC.length, MD_BASIC.size] }
t("regexp: returns source regexp") { MD_BASIC.regexp.source }

# --- == / eql? / hash / inspect / dup / clone ---
t("==: two matches of same string and regexp equal") {
  r = /(\w+)/
  r.match("abc") == r.match("abc")
}
t("eql?: equal matches") {
  r = /(\w+)/
  r.match("abc").eql?(r.match("abc"))
}
t("hash: equal matches share hash") {
  r = /(\w+)/
  r.match("abc").hash == r.match("abc").hash
}
t("==: different strings not equal") {
  r = /(\w+)/
  r.match("abc") == r.match("xyz")
}
t("==: different offsets not equal") {
  r = /a/
  r.match("aba", 0) == r.match("aba", 2)
}
t("inspect: starts with #<MatchData") { MD_BASIC.inspect.start_with?("#<MatchData") }
t("dup: equals original") { d = MD_BASIC.dup; d == MD_BASIC }
t("clone: preserves frozen") { MD_BASIC.dup.freeze.clone.frozen? }
t("chain: match named_captures transform_keys") {
  /(?<a>\d+)-(?<b>\d+)/.match("12-34").named_captures(symbolize_names: true).transform_values(&:to_i)
}
