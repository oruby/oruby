# Minitest reporter for the Ducien test comparison (bench/ducien/tests):
# with TEST_JSON set, one JSON line per test (name, file, result, time,
# assertions, and for a failure or error its class, message and backtrace).
# Loaded the same way on MRI (RUBYOPT=-r) and on pure (ibis_test.rb).
require "minitest"
require "json"

module Minitest
  class JsonLogReporter < AbstractReporter
    def initialize(path)
      super()
      @io = File.open(path, "w")
      yjit = defined?(RubyVM::YJIT) && RubyVM::YJIT.enabled?
      @io.puts JSON.generate(meta: { engine: RUBY_ENGINE, version: RUBY_VERSION, yjit: !!yjit, pid: Process.pid })
    end

    def start
      super
      GC.begin_nursery if defined?(GC) && GC.respond_to?(:begin_nursery)
    end

    def record(r)
      h = { name: "#{r.klass}##{r.name}", file: r.source_location&.first&.sub(%r{\A.*?/test/}, "test/"),
            result: r.skipped? ? "skip" : r.error? ? "error" : r.passed? ? "pass" : "fail",
            time: r.time.round(6), assertions: r.assertions }
      if (f = r.failure) && !r.skipped?
        ex = f.respond_to?(:error) ? f.error : f
        h[:error_class] = ex.class.name
        h[:message] = ex.message.to_s[0, 600]
        h[:backtrace] = (ex.backtrace || []).first(12)
      end
      @io.puts JSON.generate(h)
      @io.flush
    end

    def report
      @io.close unless @io.closed?
    end
  end

  def self.plugin_jsonlog_init(_options)
    reporter << JsonLogReporter.new(ENV["TEST_JSON"]) if ENV["TEST_JSON"]
  end
end
Minitest.extensions << "jsonlog" unless Minitest.extensions.include?("jsonlog")
