# Scans at one position: \K, and what an assertion sees of the text before it.
require "strscan"
[false,true].each{|fa| [[/a\Kb/,0],[/a\Kb/,1],[/(a)\K(b)?/,0],[/\Gb/,1],[/^b/,1],[/\Ab/,1],[/(?<=a)b/,1],[/\bb/,1],[/a\K/,0],[/(?=b)/,1]].each{|r,pos|
 %i[scan skip check match? scan_until].each{|m| s=StringScanner.new("xabcb",fixed_anchor: fa); s.string="abcb"; s.pos=pos
 v=begin s.send(m,r); rescue=>e; e.class; end; p [fa,r,pos,m,v,s.pos,s.matched,s.pre_match,s.post_match,s.matched_size,s[1]]}}}
["abc", "xabc", "éab", ""].each do |s|
  [/a/, /ab?/, /\Aa/, /^a/, /b/, /(?<n>a)(b)?/, /é/, //, /$/, /\b/, /a\Kb/, /(?=a)/, /(?<=x)a/, /.*b/].each do |r|
    "zz" =~ /z/
    p [s, r, s.start_with?(r), $~&.to_a, $~&.begin(0)]
  end
end
p "abc".start_with?("z", /b/, /a(b)/), $1
p "abc".start_with?(/b/, "a"), $~
