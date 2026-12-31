# $! in an ensure that a break, a return, a next or a throw passes through,
# ensures run by a break with no call before it, and rescue with its own ===
def outer_break
  r = []
  begin
    raise "o"
  rescue
    [1].each { begin; break; ensure; r << $!.class; end }
    r << $!.message
  end
  r << $!
end
t("break in a rescue") { outer_break }

def outer_return(r)
  raise "o"
rescue
  begin
    return 5
  ensure
    r << $!&.message
  end
end
t("return in a rescue") { r = []; [outer_return(r), r, $!] }

def block_return(r)
  [1].each { |x| begin; return x; ensure; r << $!; end }
end
t("return from a block") { r = []; [block_return(r), r, $!] }

def nested_return(r)
  raise "o"
rescue
  [1].each do
    begin
      [2].each { begin; return 3; ensure; r << $!&.message; end }
    ensure
      r << $!&.message
    end
  end
end
t("return through two ensures") { r = []; [nested_return(r), r, $!] }
t("while break") { r = []; while true; begin; break; ensure; r << $!; end; end; r }
t("throw") { r = []; [catch(:t) { begin; throw :t, 1; ensure; r << $!; end }, r, $!] }
t("throw in a rescue") { r = []; begin; raise "o"; rescue; catch(:t) { begin; throw :t; ensure; r << $!.message; end }; end; r }
t("next") { r = []; pr = proc { begin; next 1; ensure; r << $!; end }; pr.call; begin; raise "k"; rescue; pr.call; end; [r, $!] }
t("exception") { r = []; begin; begin; raise "in"; ensure; r << $!.message; end; rescue; end; [r, $!] }
t("cause after a break") { begin; [1].each { begin; break; ensure; begin; raise "x"; rescue => e; $kept = e.cause; end; end }; end; $kept }

def y1 = yield
t("bare break each") { r = []; [1].each { begin; break; ensure; r << 1; end }; r }
t("bare break map") { r = []; [1].map { begin; break; ensure; r << 1; end }; r }
t("bare break times") { r = []; 1.times { begin; break; ensure; r << 1; end }; r }
t("bare break yield") { r = []; y1 { begin; break; ensure; r << 1; end }; r }
t("bare break loop") { r = []; loop { begin; break; ensure; r << 1; end }; r }
t("bare break hash") { r = []; { a: 1 }.each { begin; break; ensure; r << 1; end }; r }
t("bare break value") { r = []; [[1].each { begin; break 5; ensure; r << 1; end }, r] }
t("bare break two ensures") { r = []; [1].each { begin; begin; break; ensure; r << 1; end; ensure; r << 2; end }; r }
t("bare break with rescue") { r = []; [1].each { begin; break; rescue; r << 0; ensure; r << 1; end }; r }
