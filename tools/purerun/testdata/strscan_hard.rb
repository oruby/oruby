require "strscan"

# --- new / string / string= / concat / << / dup ---
t("new: initial state") {
  s = StringScanner.new("hello")
  [s.string, s.pos, s.eos?, s.bol?, s.matched?, s.rest]
}
t("new: empty string is eos") {
  s = StringScanner.new("")
  [s.eos?, s.rest_size, s.rest?]
}
t("string=: replaces string and resets pos") {
  s = StringScanner.new("abcdef")
  s.scan(/abc/)
  s.string = "xyz"
  [s.pos, s.matched?, s.rest]
}
t("concat: appends without resetting pos") {
  s = StringScanner.new("ab")
  s.scan(/a/)
  s.concat("cd")
  [s.pos, s.rest]
}
t("<<: alias for concat") {
  s = StringScanner.new("ab")
  s << "cd"
  s.string
}
t("dup: copies pos and match state") {
  s = StringScanner.new("abc123")
  s.scan(/[a-z]+/)
  d = s.dup
  [d.pos, d.matched, d.rest]
}

# --- scan / scan_until / skip / skip_until ---
t("scan: matches at pos and advances") {
  s = StringScanner.new("abc123")
  r = s.scan(/[a-z]+/)
  [r, s.pos, s.rest]
}
t("scan: non-matching at pos returns nil and does not advance") {
  s = StringScanner.new("abc123")
  r = s.scan(/\d+/)
  [r, s.pos, s.matched?]
}
t("scan: string literal pattern") {
  s = StringScanner.new("hello world")
  [s.scan("hello"), s.pos]
}
t("scan_until: matches ahead and returns prefix plus match") {
  s = StringScanner.new("abc123def")
  r = s.scan_until(/\d+/)
  [r, s.pos, s.matched, s.pre_match, s.post_match]
}
t("scan_until: miss returns nil and does not advance") {
  s = StringScanner.new("abcdef")
  r = s.scan_until(/\d+/)
  [r, s.pos]
}
t("skip: advances and returns byte length") {
  s = StringScanner.new("héllo")
  n = s.skip(/hé/)
  [n, s.pos, s.rest]
}
t("skip: miss returns nil") {
  s = StringScanner.new("abc")
  s.skip(/\d+/)
}
t("skip_until: advances and returns byte length") {
  s = StringScanner.new("abc123def")
  n = s.skip_until(/\d+/)
  [n, s.pos, s.rest]
}
t("skip_until: miss returns nil") {
  s = StringScanner.new("abc")
  s.skip_until(/\d+/)
}

# --- check / check_until / exist? / match? ---
t("check: returns match without advancing pos") {
  s = StringScanner.new("abc123")
  r = s.check(/[a-z]+/)
  [r, s.pos, s.matched]
}
t("check: miss returns nil") {
  s = StringScanner.new("abc")
  [s.check(/\d+/), s.matched?]
}
t("check_until: returns prefix+match without advancing") {
  s = StringScanner.new("abc123def")
  r = s.check_until(/\d+/)
  [r, s.pos, s.matched]
}
t("exist?: returns offset+len without advancing") {
  s = StringScanner.new("abc123")
  n = s.exist?(/\d+/)
  [n, s.pos, s.matched]
}
t("exist?: miss returns nil") {
  s = StringScanner.new("abc")
  s.exist?(/\d+/)
}
t("match?: returns byte len without advancing") {
  s = StringScanner.new("héllo")
  n = s.match?(/hé/)
  [n, s.pos, s.matched]
}
t("match?: miss returns nil") {
  s = StringScanner.new("abc")
  s.match?(/\d+/)
}

# --- getch / get_byte / peek / peek_byte ---
t("getch: UTF-8 returns full char") {
  s = StringScanner.new("aé🌍")
  [s.getch, s.getch, s.getch, s.getch]
}
t("get_byte: UTF-8 returns single bytes") {
  s = StringScanner.new("aé")
  [s.get_byte.bytes, s.get_byte.bytes, s.get_byte.bytes, s.get_byte]
}
t("peek: returns bytes without advancing") {
  s = StringScanner.new("abcdef")
  [s.peek(3), s.pos, s.peek(0), s.peek(20)]
}
t("peek: negative raises ArgumentError") {
  StringScanner.new("abc").peek(-1)
}
t("peek: at EOS returns empty string") {
  s = StringScanner.new("")
  s.peek(3)
}
t("peek_byte: returns byte integer without advancing") {
  s = StringScanner.new("AB")
  [s.peek_byte, s.pos]
}
t("peek_byte: at EOS returns nil") {
  StringScanner.new("").peek_byte
}

# --- pos / charpos / bytepos / bol? / eos? / rest ---
t("pos: UTF-8 byte pos vs charpos") {
  s = StringScanner.new("aé🌍z")
  s.scan(/aé/)
  [s.pos, s.charpos, s.rest]
}
t("pos=: negative raises RangeError") {
  s = StringScanner.new("abc")
  s.pos = -1
}
t("pos=: past end raises RangeError") {
  s = StringScanner.new("abc")
  s.pos = 10
}
t("pointer: alias for pos") {
  s = StringScanner.new("abcdef")
  s.pointer = 3
  [s.pointer, s.rest]
}
t("bol?: start and after newline") {
  s = StringScanner.new("ab\ncd")
  b0 = s.bol?
  s.scan(/ab/)
  b1 = s.bol?
  s.scan(/\n/)
  b2 = s.bol?
  [b0, b1, b2]
}
t("rest_size: decreases as pos advances") {
  s = StringScanner.new("abcdef")
  s.pos = 2
  [s.rest, s.rest_size, s.rest?]
}

# --- Match data: [] / captures / values_at / named_captures / size ---
t("[]: numbered captures") {
  s = StringScanner.new("foo=42!")
  s.scan(/(\w+)=(\d+)/)
  [s[0], s[1], s[2], s[-1], s[9]]
}
t("[]: named captures by symbol and string") {
  s = StringScanner.new("foo=42!")
  s.scan(/(?<k>\w+)=(?<v>\d+)/)
  [s[:k], s["v"], s[:missing]]
}
t("[]: unmatched optional capture is nil") {
  s = StringScanner.new("abc")
  s.scan(/(\w+)(?:-(\d+))?/)
  [s[1], s[2]]
}
t("[]: after failed scan returns nil") {
  s = StringScanner.new("abc")
  s.scan(/\w+/)
  s.scan(/\d+/)
  [s[0], s.matched]
}
t("captures: returns capture array") {
  s = StringScanner.new("12:34")
  s.scan(/(\d+):(\d+)/)
  s.captures
}
t("values_at: ints and named captures") {
  s = StringScanner.new("ab:12")
  s.scan(/(?<k>\w+):(?<v>\d+)/)
  s.values_at(0, :k, "v", -1)
}
t("named_captures: returns hash") {
  s = StringScanner.new("ab:12")
  s.scan(/(?<k>\w+):(?<v>\d+)/)
  s.named_captures
}
t("size: returns capture count including full match") {
  s = StringScanner.new("a1b2")
  s.scan(/([a-z])(\d)/)
  s.size
}
t("matched_size: returns byte length of match") {
  s = StringScanner.new("hé!")
  s.scan(/hé/)
  s.matched_size
}

# --- unscan / reset / terminate / clear ---
t("unscan: restores previous pos") {
  s = StringScanner.new("abc123")
  s.scan(/abc/)
  p1 = s.pos
  s.unscan
  [p1, s.pos, s.rest, s.matched?]
}
t("unscan: without previous match raises StringScanner::Error") {
  StringScanner.new("abc").unscan
}
t("unscan: called twice raises StringScanner::Error") {
  s = StringScanner.new("abc")
  s.scan(/a/)
  s.unscan
  s.unscan
}
t("reset: moves pos to 0 and clears match") {
  s = StringScanner.new("abc")
  s.scan(/ab/)
  s.reset
  [s.pos, s.matched?, s.rest]
}
t("terminate: moves pos to end") {
  s = StringScanner.new("abc")
  s.terminate
  [s.pos, s.eos?, s.rest, s.matched?]
}
t("clear: alias for terminate") {
  s = StringScanner.new("abc")
  s.clear
  s.eos?
}

# --- scan_full / search_full ---
t("scan_full: advance=true return_str=true") {
  s = StringScanner.new("abc123")
  [s.scan_full(/abc/, true, true), s.pos]
}
t("scan_full: advance=true return_str=false") {
  s = StringScanner.new("abc123")
  [s.scan_full(/abc/, true, false), s.pos]
}
t("scan_full: advance=false return_str=true") {
  s = StringScanner.new("abc123")
  [s.scan_full(/abc/, false, true), s.pos]
}
t("scan_full: advance=false return_str=false") {
  s = StringScanner.new("abc123")
  [s.scan_full(/abc/, false, false), s.pos]
}
t("search_full: advance=true return_str=true") {
  s = StringScanner.new("abc123def")
  [s.search_full(/\d+/, true, true), s.pos]
}
t("search_full: advance=false return_str=false") {
  s = StringScanner.new("abc123def")
  [s.search_full(/\d+/, false, false), s.pos]
}

# --- fixed_anchor? ---
t("fixed_anchor?: false by default") {
  StringScanner.new("abc").fixed_anchor?
}
t("fixed_anchor?: true respects start of string for \\A") {
  s = StringScanner.new("abc", fixed_anchor: true)
  s.pos = 1
  [s.fixed_anchor?, s.scan(/\Ab/)]
}
t("fixed_anchor?: false lets \\A match at pos") {
  s = StringScanner.new("abc", fixed_anchor: false)
  s.pos = 1
  s.scan(/\Ab/)
}

# --- Chained tokenizer loop ---
t("chain: tokenize mini expression") {
  s = StringScanner.new("foo = 123 + bar")
  tokens = []
  until s.eos?
    next if s.skip(/\s+/)
    if (m = s.scan(/[a-z]+/))
      tokens << [:id, m]
    elsif (m = s.scan(/\d+/))
      tokens << [:num, m.to_i]
    else
      tokens << [:op, s.getch]
    end
  end
  tokens
}
