# String#count, tr, tr!, tr_s, tr_s! range validation and huge ranges

p ["abc".count("a-c"), "abc".count("a\\-c"), "a-c".count("a\\-c"), "abc".count("^a-b")]
p ["abc".tr("a-c", "x-z"), "abc".tr("a-c", "z"), "a-c".tr("a\\-c", "xyz")]
p ["aabbcc".tr_s("a-c", "x-z"), "aabbcc".tr_s("a-c", "x")]
p ["abc".tr("a-c", "x\u0000-\u{10ffff}")]
p ["abc".count("\u0000-\u{10ffff}")]

s = "abc".dup
p [s.tr!("a-c", "x-z"), s]
s2 = "aabbcc".dup
p [s2.tr_s!("a-c", "x-z"), s2]

# Invalid ranges raise ArgumentError
[
  -> { "abc".count("c-a") },
  -> { "abc".count("^c-a") },
  -> { "abc".tr("c-a", "x") },
  -> { "abc".tr("^c-a", "x") },
  -> { "abc".tr("a-c", "z-a") },
  -> { "abc".dup.tr!("c-a", "x") },
  -> { "abc".tr_s("c-a", "x") },
  -> { "abc".tr_s("a-c", "z-a") },
  -> { "abc".dup.tr_s!("c-a", "x") },
  -> { "abc".delete("c-a") },
].each_with_index do |fn, i|
  begin
    fn.call
    puts "#{i}: no error"
  rescue ArgumentError => e
    puts "#{i}: #{e.class}: #{e.message}"
  end
end
