# autoclose: false given to a constructor: the descriptor belongs to another
t("for_fd, new") {
  %i[for_fd new].map { |m|
    r, w = IO.pipe
    x = IO.send(m, w.fileno, "w", autoclose: false)
    a = x.autoclose?
    x.close
    w.puts 1
    w.close
    [a, r.read]
  }
}
t("no mode") { r, w = IO.pipe; x = IO.for_fd(w.fileno, autoclose: false); x.close; w.stat; [x.closed?, w.closed?] }
t("mode in the options") { r, w = IO.pipe; x = IO.for_fd(w.fileno, mode: "w", autoclose: false); x.close; w.stat; w.closed? }
t("File") { r, w = IO.pipe; x = File.for_fd(w.fileno, "w", autoclose: false); a = x.autoclose?; x.close; w.stat; [a, w.closed?] }
t("true closes") { r, w = IO.pipe; w.autoclose = false; x = IO.for_fd(w.fileno, "w", autoclose: true); x.close; w.stat rescue $!.class }
t("coredump?") { system("exit 3"); [$?.coredump?, $?.exitstatus] }
t("collected") {
  r, w = IO.pipe
  n = w.fileno
  w.autoclose = false
  w = nil
  20.times { x = IO.for_fd(n, "w"); x.autoclose = false }
  5.times { GC.start; "x" * 5_000_000 }
  IO.for_fd(n, "w", autoclose: true).then { |i| i.write "still open"; i.close }
  r.read
}
