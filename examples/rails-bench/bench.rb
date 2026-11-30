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
