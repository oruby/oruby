# Process.kill as MRI's rb_f_kill: the signal is an Integer, or a name
# (String, Symbol, #to_str) where a leading "-" signals process groups. A
# signal this process sends to itself is handled before kill returns.
module Process
  def self.respond_to?(name, include_all = false)
    s = name.to_sym
    return false if s == :daemon || s == :_fork
    # rb_f_notimplement on this platform (process_windows.go)
    return false if defined?(NOT_IMPLEMENTED) && NOT_IMPLEMENTED.include?(s)
    super
  end

  def self.kill(sig, *pids)
    raise ArgumentError, "wrong number of arguments (given 1, expected 2+)" if pids.empty?
    signo = Integer === sig ? sig : Signal.__oruby_signo(sig, true, false)
    pids = pids.map { |pid| Integer === pid ? pid : Signal.send(:__int, pid) }
    i = 0
    while i < pids.size # a block's frame would show in the handler's backtrace
      to_self = __oruby_kill__(signo, pids[i])
      Signal.__oruby_deliver__(signo.abs) if to_self && signo != 0
      i += 1
    end
    pids.size
  end
end
