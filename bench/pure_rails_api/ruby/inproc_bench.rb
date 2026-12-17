# In-process MRI baseline for the -inproc numbers of main.go: Rack::MockRequest
# straight into the app, no sockets; prints us and Ruby objects per request.
#   RUBY_YJIT_ENABLE=1 ruby -rrack -rrack/mock inproc_bench.rb .
# (MRI 4.0.10 from mise, where the Rails gems are installed; the SQLite
# database goes to a temporary directory.)
require "tmpdir"
ENV["RAILS_BENCH_DB"] = File.join(Dir.mktmpdir("rails-bench"), "db.sqlite3")
Dir.chdir(ARGV[0])
app = Rack::Builder.parse_file("config.ru")
app = app.first if app.is_a?(Array)
routes = [["GET", "/health"], ["GET", "/posts"], ["GET", "/posts/1"], ["GET", "/posts_html"], ["POST", "/posts"]]
body = '{"title":"bench","body":"hello"}'
mk = ->(m, p) { Rack::MockRequest.env_for(p, method: m, input: (m == "POST" ? body : nil), "CONTENT_TYPE" => "application/json") }
routes.each do |m, p|
  call = -> { s, h, b = app.call(mk.(m, p)); b.each { |_| }; b.close if b.respond_to?(:close); raise "#{p} #{s}" if s >= 400 }
  2000.times { call.() }
  GC.start
  a0 = GC.stat(:total_allocated_objects); n = 0
  t0 = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  while Process.clock_gettime(Process::CLOCK_MONOTONIC) - t0 < 3.0
    call.(); n += 1
  end
  dt = Process.clock_gettime(Process::CLOCK_MONOTONIC) - t0
  printf("%-4s %-9s %7.1fus/req  %6d objs/req  (%d reqs)\n", m, p, dt * 1e6 / n, (GC.stat(:total_allocated_objects) - a0) / n, n)
end
