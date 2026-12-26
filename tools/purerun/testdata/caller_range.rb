# caller, caller_locations, Thread#backtrace, Thread#backtrace_locations with Range

def f3; f2; end
def f2; f1; end
def f1
  all = caller(0)
  n = all.length
  p [:caller_1_2, caller(1..2) == all[1..2], caller(1..2).length]
  p [:caller_1_excl_2, caller(1...2) == all[1...2], caller(1...2).length]
  p [:caller_1_1, caller(1..1) == all[1..1], caller(1..1).length]
  p [:caller_1_excl_1, caller(1...1) == all[1...1], caller(1...1).length]
  p [:caller_endless, caller(2..) == all[2..-1]]
  p [:caller_beginless, caller(..2).length, caller(...2).length, caller(nil..nil).length == n]
  p [:caller_neg_end, caller(1..-1) == all[1..-1], caller(1..-2) == all[1..-2]]
  p [:caller_neg_beg, caller(-2..-1) == all[-2..-1], caller(-1..2), caller(-100..-1)]
  p [:caller_past, caller(100..-1), caller(100..200)]
  p [:caller_exact, caller(n), caller(n..n), caller(n..-1), caller(n..)]
  p [:caller_default, caller == caller(1..-1)]
  p [:caller_float, caller(1.1..1.1) == all[1..1]]
  p [:caller_range_nil, caller(1..2, nil) == all[1..2]]

  all_loc = caller_locations(0).map(&:to_s)
  p [:loc_1_2, caller_locations(1..2).map(&:to_s) == all_loc[1..2]]
  p [:loc_endless, caller_locations(2..).map(&:to_s) == all_loc[2..-1]]
  p [:loc_beginless, caller_locations(..2).length, caller_locations(...2).length]
  p [:loc_neg, caller_locations(1..-1).map(&:to_s) == all_loc[1..-1], caller_locations(1..-2).map(&:to_s) == all_loc[1..-2]]
  p [:loc_past, caller_locations(100..-1), caller_locations(n..n)]
  p [:loc_default, caller_locations.map(&:to_s) == caller_locations(1..-1).map(&:to_s)]
  p [:loc_float, caller_locations(1.1..1.1).map(&:to_s) == all_loc[1..1]]

  # Thread#backtrace and Thread#backtrace_locations with Range
  tb = Thread.current.backtrace(0)
  p [:tbt_range, Thread.current.backtrace(2..3) == tb[2..3], Thread.current.backtrace(2..-1) == tb[2..-1]]
  tbl = Thread.current.backtrace_locations(0).map(&:to_s)
  p [:tbtl_range, Thread.current.backtrace_locations(2..3).map(&:to_s) == tbl[2..3], Thread.current.backtrace_locations(2..).map(&:to_s) == tbl[2..-1]]

  # Errors
  [
    -> { caller(1..2, 1) },
    -> { caller("a".."b") },
    -> { caller(-1) },
    -> { caller(0, -1) },
  ].each do |fn|
    begin
      fn.call
      puts "no error"
    rescue Exception => e
      puts "#{e.class}: #{e.message}"
    end
  end
end

f3
