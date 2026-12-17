require "bundler/setup"
# oruby's bundle runtime has no Kernel#gem (gem activation); the adapter only asks for the gem
unless Kernel.private_method_defined?(:gem)
  module Kernel
    private

    def gem(*) = true
  end
end
# In-process request benchmark: boots the app, seeds SQLite, then calls the
# Rack app directly (no sockets), so it measures the framework and the app only.
#   ruby bench.rb               (BENCH_N=requests per endpoint, default 1000)
ENV["RAILS_ENV"] ||= "production"
require "tmpdir"
ENV["BENCH_DB"] ||= File.join(ENV["BENCH_TMP"] || Dir.tmpdir, "rails-bench-#{Process.pid}.sqlite3")
ENV["DATABASE_URL"] ||= "sqlite3://#{ENV["BENCH_DB"]}"
if ENV["BENCH_DEBUG"]
  require "erubi"
  puts "erubi #{Erubi::VERSION} engine methods: #{Erubi::Engine.instance_methods(false).sort.first(12).inspect} #{Erubi::Engine.method(:new).owner rescue nil}"
  puts "erubi loaded from: #{$LOADED_FEATURES.grep(/erubi/).first(3).inspect}"
end
t_boot = Process.clock_gettime(Process::CLOCK_MONOTONIC)
require_relative "config/environment"
require "rack/mock_request"

ActiveRecord::Schema.verbose = false
ActiveRecord::Schema.define do
  create_table :posts, force: true do |t|
    t.string :title, null: false
    t.text :body, null: false
    t.timestamps
  end
  create_table :comments, force: true do |t|
    t.references :post, null: false, foreign_key: true
    t.text :body, null: false
    t.timestamps
  end
end
50.times do |i|
  post = Post.create!(title: "Post number #{i + 1}", body: "Body of post #{i + 1}.\nSecond line with <b>html</b> & entities.")
  5.times { |j| post.comments.create!(body: "Comment #{j + 1} on post #{i + 1}") }
end
boot_ms = ((Process.clock_gettime(Process::CLOCK_MONOTONIC) - t_boot) * 1000).round

if ENV["BENCH_DEBUG"]
  [Object, String, Array, Hash, ActiveRecord::Relation].each do |k|
    puts "#{k}: to_json owner #{k.instance_method(:to_json).owner}; ancestors #{k.ancestors.first(4).inspect}"
  end
  puts "json: #{$LOADED_FEATURES.grep(/json/).first(4).inspect} #{JSON::VERSION}"
end
app = Rails.application
N = (ENV["BENCH_N"] || 1000).to_i
JSON_HDR = { "CONTENT_TYPE" => "application/json", "HTTP_ACCEPT" => "application/json" }

def call(app, method, path, headers = {}, body = nil)
  env = Rack::MockRequest.env_for(path, { method: method, "HTTP_HOST" => "localhost", input: body }.merge(headers))
  status, _h, resp = app.call(env)
  out = +""
  resp.each { |chunk| out << chunk }
  resp.close if resp.respond_to?(:close)
  [status, out]
end

# Build-time parity probe. Exercise the same compiled template with inputs
# that cannot be inferred from the training response.
if (directory = ENV["BENCH_HTML_VERIFY"])
  FileUtils.mkdir_p(directory)
  def verify_index(app, directory, name, headers, expected)
    if ENV["BENCH_COUNT_SQL"]
      # Warm template compilation and schema discovery before counting reads.
      call(app, "GET", "/posts", headers)
      reads = []
      listener = ->(*args) do
        payload = args.last
        reads << payload[:sql] if !payload[:cached] && payload[:sql].start_with?("SELECT")
      end
      status, body = ActiveSupport::Notifications.subscribed(listener, "sql.active_record") do
        call(app, "GET", "/posts", headers)
      end
      grouped = reads.count { |sql| sql.include?("GROUP BY") }
      puts "SQL #{name}: #{reads.size} reads, #{grouped} grouped"
      expected_reads = { "seeded" => 21, "mounted" => 21, "helper" => 21, "scoped" => 21, "override" => 1, "empty" => 1 }.fetch(name)
      batch = ENV["BENCH_COUNT_SQL"] == "batch" && %w[seeded mounted helper].include?(name)
      raise "unexpected SQL for #{name}: #{reads.inspect}" unless reads.size == (batch ? 2 : expected_reads) && grouped == (batch ? 1 : 0)
    else
      status, body = call(app, "GET", "/posts", headers)
    end
    raise "#{name}: #{status}" unless status == 200 && expected.all? { |s| body.include?(s) }
    File.binwrite(File.join(directory, name), body)
  end
  verify_index(app, directory, "seeded", {}, ["Post number 1"])
  post = Post.order(:id).first
  post.update!(title: 'A <tag> & "quoted"')
  post.comments.delete_all
  Post.order(:id).offset(1).first.comments.offset(1).delete_all
  verify_index(app, directory, "mounted", { "SCRIPT_NAME" => "/blog" },
               ["A &lt;tag&gt; &amp; &quot;quoted&quot;", "/blog/posts/new", "0 comments", "1 comment<"])
  ActionView::Helpers::UrlHelper.prepend(Module.new do
    def link_to(name = nil, *args, &block)
      super(name == "Home" ? "Home override" : name, *args, &block)
    end
  end)
  verify_index(app, directory, "helper", {}, ["Home override"])
  Post.has_many :comments, -> { where(body: "absent") }, dependent: :destroy
  verify_index(app, directory, "scoped", {}, ["0 comments"])
  Post.define_method(:comments) { Array.new(37) }
  verify_index(app, directory, "override", {}, ["37 comments"])
  Comment.delete_all
  Post.delete_all
  verify_index(app, directory, "empty", {}, ["<h1>Posts</h1>", "New post"])
  File.delete(ENV["BENCH_DB"]) if File.exist?(ENV["BENCH_DB"])
  exit
end

created = []
ENDPOINTS = [
  ["GET /health",             -> { call(app, "GET", "/health") },                                  200, "ok"],
  ["GET /posts (html)",       -> { call(app, "GET", "/posts") },                                   200, "Post number 1"],
  ["GET /posts.json",         -> { call(app, "GET", "/posts.json", JSON_HDR) },                    200, "Post number 1"],
  ["GET /posts/7 (html)",     -> { call(app, "GET", "/posts/7") },                                 200, "Comment 3 on post 7"],
  ["GET /posts/7.json",       -> { call(app, "GET", "/posts/7.json", JSON_HDR) },                  200, "Comment 3 on post 7"],
  ["PATCH /posts/7.json",     -> { call(app, "PATCH", "/posts/7.json", JSON_HDR, '{"post":{"title":"Edited","body":"B"}}') }, 200, "Edited"],
  ["POST /posts.json",        -> { r = call(app, "POST", "/posts.json", JSON_HDR, '{"post":{"title":"New","body":"Text"}}'); created << r[1][/"id":(\d+)/, 1]; r }, 201, "New"],
  ["POST comment .json",      -> { call(app, "POST", "/posts/3/comments.json", JSON_HDR, '{"comment":{"body":"hi"}}') }, 201, "hi"],
]

if ENV["BENCH_DEBUG"]
  puts "LP actionview: #{$LOAD_PATH.grep(/actionview/).inspect}"
  puts "LF template/error: #{$LOADED_FEATURES.grep(/action_view\/template\/error/).inspect}"
  puts "LF count #{$LOADED_FEATURES.size} LP count #{$LOAD_PATH.size}; first LP #{$LOAD_PATH.first(2).inspect}"
end
if (g = ENV["BENCH_GC"]) # e.g. off | gen | ratio=400
  GC.disable if g.include?("off")
  GC.generational_mode = true if g.include?("gen")
  if (m = g.match(/ratio=(\d+)/))
    GC.interval_ratio = m[1].to_i
    GC.step_ratio = m[1].to_i
  end
end
if ENV["BENCH_PROCIV"]
  n = 0
  seen = Hash.new(0)
  ObjectSpace.each_object(Proc) do |pr|
    n += 1
    iv = pr.instance_variables
    seen[iv.inspect + " " + (pr.source_location || ["?"]).join(":")] += 1 unless iv.empty?
  end
  puts "PROCS #{n} with ivars: #{seen.values.sum}"
  seen.sort_by { |_, c| -c }.first(15).each { |k, c| puts "  PROCIV #{c} #{k}" }
  exit
end
puts "runtime: #{RUBY_ENGINE} #{RUBY_VERSION}  rails #{Rails.version}  boot+seed #{boot_ms} ms  N=#{N}"
results = {}
ENDPOINTS.each do |name, fn, want_status, want_text|
  next if ENV["BENCH_ONLY"] && !name.include?(ENV["BENCH_ONLY"])
  begin
    status, body = fn.call
  rescue Exception => e # a failing endpoint is reported, not fatal
    puts "!! #{name}: #{e.class}: #{e.message[0, 200]}"
    puts e.backtrace.first(8).map { |l| "     #{l}" } if ENV["BENCH_DEBUG"]
    if e.respond_to?(:template) && e.template && ENV["BENCH_DEBUG_SRC"]
      puts e.template.send(:compiled_source).lines.each_with_index.map { |l, i| format("%3d %s", i + 1, l) }.first(40)
    end
    next
  end
  unless status == want_status && body.include?(want_text)
    puts "!! #{name}: got #{status}: #{body[0, 200].inspect}"
    next
  end
  File.binwrite(ENV.fetch("BENCH_BODY"), body) if ENV["BENCH_BODY"] && name == "GET /posts (html)"
  if ENV["BENCH_COUNT"]
    # work per request: Ruby calls, C-function calls, block calls, lines, allocated objects
    20.times { fn.call }
    a0 = GC.stat(:total_allocated_objects)
    20.times { fn.call }
    allocs = (GC.stat(:total_allocated_objects) - a0) / 20
    cnt = Hash.new(0)
    owners = Hash.new(0)
    evs = (ENV["BENCH_COUNT_EV"] || "call,c_call,b_call,line").split(",").map(&:to_sym)
    puts "COUNT #{name}: allocs=#{allocs}"
    if ENV["BENCH_COUNT"] == "gc"
      a = GC.stat
      100.times { fn.call }
      b = GC.stat
      puts "  GC before: #{a.inspect}"
      puts "  GC delta/100 req: #{b.map { |k, v| [k, v.is_a?(Integer) && a[k].is_a?(Integer) ? v - a[k] : v] }.to_h.inspect}"
      puts "  objects: #{ObjectSpace.count_objects.inspect}"
      next
    end
    if ENV["BENCH_COUNT"] == "types"
      GC.start
      GC.disable
      b = ObjectSpace.count_objects.dup
      fn.call
      a = ObjectSpace.count_objects
      GC.enable
      d = a.map { |k, v| [k, v - b[k].to_i] }.reject { |k, v| v == 0 || k == :TOTAL || k == :FREE }
      puts "  TYPES " + d.sort_by { |_, v| -v }.map { |k, v| "#{k}=#{v}" }.join(" ")
      next
    end
    next if ENV["BENCH_COUNT"] == "alloc"
    tp = TracePoint.new(*evs) do |t|
      cnt[t.event] += 1
      owners["#{t.event} #{t.defined_class}##{t.method_id}"] += 1 if t.event == :call || t.event == :c_call
    end
    tp.enable
    fn.call
    tp.disable
    puts "COUNT #{name}: calls=#{cnt[:call]} c_calls=#{cnt[:c_call]} blocks=#{cnt[:b_call]} lines=#{cnt[:line]} allocs=#{allocs}"
    owners.sort_by { |_, n| -n }.first((ENV["BENCH_COUNT_TOP"] || 25).to_i).each { |k, n| puts format("  TOP %6d %s", n, k) }
    next
  end
  50.times { fn.call }
  prof = ENV["BENCH_PROFILE"] && Kernel.respond_to?(:__oruby_cpuprofile)
  Kernel.__oruby_cpuprofile("#{ENV["BENCH_PROFILE"]}/#{name.gsub(/[^a-z0-9]+/i, "_")}.prof") if prof
  t = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  N.times { fn.call }
  dt = Process.clock_gettime(Process::CLOCK_MONOTONIC) - t
  Kernel.__oruby_cpuprofile(nil) if prof
  results[name] = dt
  puts format("%-22s %8.0f req/s  %7.0f us/req", name, N / dt, dt / N * 1_000_000)
end
if ENV["ORUBY_TRACE_REQUIRE"] && Kernel.respond_to?(:__oruby_require_stats)
  Kernel.__oruby_require_stats.sort_by { |_, n| -n }.first(25).each { |f, n| puts format("require-search %7d  %s", n, f) }
end
if ENV["BENCH_DEBUG"]
  puts "END LF template/error: #{$LOADED_FEATURES.grep(/template\/error/).inspect}; LF size #{$LOADED_FEATURES.size}"
  puts "END LF schema_defs: #{$LOADED_FEATURES.grep(/abstract\/schema_definitions/).inspect}"
  puts "defined: #{defined?(ActionView::Template::Error).inspect} #{defined?(ActiveRecord::ConnectionAdapters::Table).inspect}"
  puts "src loc: #{ActionView::Template.const_source_location(:Error).inspect}"
  r1 = require("action_view/template/error"); r2 = require("action_view/template/error")
  puts "require twice: #{r1.inspect} #{r2.inspect}; LF now #{$LOADED_FEATURES.grep(/template\/error/).inspect}"
  puts "autoload?: #{ActionView::Template.autoload?(:Error).inspect} #{ActionView.autoload?(:Template).inspect}"
end
puts "TOTAL #{(results.values.sum * 1000).round} ms for #{results.size} endpoints"
File.delete(ENV["BENCH_DB"]) rescue nil
