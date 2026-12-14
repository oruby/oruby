# Browser-side record of system tests (bench/ducien/tests), loaded on MRI by
# the jsonlog minitest plugin and on pure by ibis_test.rb when BROWSER_DEBUG is
# set: a regexp of the test names to record ("." for all).
#
# For each such test it writes $BROWSER_DEBUG_DIR/<engine>/<test>.txt
# (default tmp/browser-debug under the working directory) holding the
# console messages and JS exceptions, Turbo's fetch/frame events with their
# timing, and every request whose URL matches BROWSER_DEBUG_URL (default
# "preview") with its request and response headers and the response body as
# Chrome got it; then, at teardown, BROWSER_DEBUG_JS (a JS expression) if
# set. A failing test also leaves its last page as <test>.html. Comparing
# the two engines' files shows what differs browser-side.
require "minitest"
require "fileutils"
require "json"

module BrowserDebug
  TURBO_JS = <<~JS
    (() => {
      if (window.__bd) return;
      window.__bd = [];
      const t0 = performance.now();
      const log = (kind, detail) => window.__bd.push(`${(performance.now() - t0).toFixed(1)}ms ${kind} ${detail}`);
      const frameOf = (e) => (e.target && e.target.id) ? `#${e.target.id}` : (e.target && e.target.tagName) || "";
      ["turbo:before-fetch-request", "turbo:before-fetch-response", "turbo:fetch-request-error",
       "turbo:frame-missing", "turbo:before-frame-render", "turbo:frame-render", "turbo:frame-load",
       "turbo:before-stream-render", "turbo:load", "turbo:visit", "turbo:submit-start", "turbo:submit-end"].forEach((name) => {
        document.addEventListener(name, (e) => {
          let extra = "";
          try {
            const d = e.detail || {};
            if (d.url) extra += ` url=${d.url}`;
            if (d.fetchOptions) extra += ` headers=${JSON.stringify(d.fetchOptions.headers)}`;
            if (d.fetchResponse) {
              const r = d.fetchResponse.response;
              extra += ` status=${r.status} type=${r.headers.get("content-type")} redirected=${r.redirected} url=${r.url}`;
            }
            if (d.response) extra += ` status=${d.response.status} type=${d.response.headers.get("content-type")}`;
            if (d.error) extra += ` error=${d.error}`;
          } catch (err) { extra += ` (detail: ${err})`; }
          log(name, `${frameOf(e)}${extra}`);
        }, true);
      });
      window.addEventListener("error", (e) => log("error", `${e.message} at ${e.filename}:${e.lineno}`));
      window.addEventListener("unhandledrejection", (e) => log("unhandledrejection", `${e.reason && (e.reason.stack || e.reason)}`));
    })();
  JS

  def self.dir
    File.join(ENV["BROWSER_DEBUG_DIR"] || File.join(Dir.pwd, "tmp", "browser-debug"), RUBY_ENGINE)
  end

  def browser_debug?
    return @browser_debug unless @browser_debug.nil?
    @browser_debug = defined?(ActionDispatch::SystemTestCase) && is_a?(ActionDispatch::SystemTestCase) &&
                     "#{self.class.name}##{name}".match?(Regexp.new(ENV["BROWSER_DEBUG"]))
  end

  def before_setup
    super
    return unless browser_debug?
    @bd_lines = []
    t0 = Process.clock_gettime(Process::CLOCK_MONOTONIC)
    stamp = -> { format("%8.1fms", (Process.clock_gettime(Process::CLOCK_MONOTONIC) - t0) * 1000) }
    page = Capybara.current_session.driver.browser.page
    page.evaluate_on_new_document(TURBO_JS)
    page.on("Runtime.consoleAPICalled") do |params|
      args = params["args"].map { |a| a["value"] || a["description"] || a["type"] }.join(" ")
      @bd_lines << "#{stamp.()} console.#{params["type"]} #{args}"
    end
    page.on("Runtime.exceptionThrown") do |params|
      d = params["exceptionDetails"]
      @bd_lines << "#{stamp.()} exception #{d.dig("exception", "description") || d["text"]}"
    end
    url_re = Regexp.new(ENV["BROWSER_DEBUG_URL"] || "preview")
    @bd_requests = {}
    page.on("Network.requestWillBeSent") do |params|
      next unless params.dig("request", "url") =~ url_re
      @bd_requests[params["requestId"]] = { url: params["request"]["url"], method: params["request"]["method"], sent: stamp.(), request_headers: params["request"]["headers"] }
    end
    page.on("Network.responseReceived") do |params|
      r = @bd_requests[params["requestId"]] or next
      r[:received] = stamp.()
      r[:status] = params["response"]["status"]
      r[:response_headers] = params["response"]["headers"]
    end
    page.on("Network.loadingFinished") do |params|
      r = @bd_requests[params["requestId"]] or next
      r[:finished] = stamp.()
      r[:length] = params["encodedDataLength"]
      begin
        body = page.command("Network.getResponseBody", requestId: params["requestId"])
        r[:body] = body["base64Encoded"] ? body["body"].unpack1("m") : body["body"]
      rescue StandardError => e
        r[:body] = "(getResponseBody: #{e.class}: #{e.message})"
      end
    end
    page.on("Network.loadingFailed") do |params|
      r = @bd_requests[params["requestId"]] or next
      r[:failed] = "#{stamp.()} #{params["errorText"]} canceled=#{params["canceled"]}"
    end
  rescue StandardError => e
    warn "browser_debug: setup: #{e.class}: #{e.message}"
  end

  def before_teardown
    if browser_debug?
      begin
        page = Capybara.current_session.driver.browser.page
        turbo = page.evaluate("window.__bd || []") rescue ["(window.__bd: #{$!.message})"]
        extra = (page.evaluate(ENV["BROWSER_DEBUG_JS"]) rescue "(#{$!.class}: #{$!.message})") if ENV["BROWSER_DEBUG_JS"]
        FileUtils.mkdir_p(BrowserDebug.dir)
        file = File.join(BrowserDebug.dir, "#{self.class.name}##{name}".gsub(/[^\w#.-]+/, "_")[0, 180] + ".txt")
        File.open(file, "w") do |io|
          io.puts "#{self.class.name}##{name} on #{RUBY_ENGINE} #{RUBY_VERSION}: #{passed? ? "pass" : failure&.message.to_s.lines.first}"
          io.puts "\n== console and exceptions", @bd_lines
          io.puts "\n== turbo events (page time)", turbo
          @bd_requests.each_value do |r|
            io.puts "\n== #{r[:method]} #{r[:url]}"
            io.puts "sent #{r[:sent]} received #{r[:received]} finished #{r[:finished]} length #{r[:length]} status #{r[:status]}#{" FAILED #{r[:failed]}" if r[:failed]}"
            io.puts "request headers: #{JSON.generate(r[:request_headers])}"
            io.puts "response headers: #{JSON.generate(r[:response_headers])}"
            io.puts "-- body (#{r[:body].to_s.bytesize} bytes)", r[:body]
          end
          io.puts "\n== BROWSER_DEBUG_JS", extra if ENV["BROWSER_DEBUG_JS"]
        end
        # a failing test's last page, to see what it showed instead
        unless passed?
          html = (Capybara.current_session.html rescue "(#{$!.class}: #{$!.message})")
          File.write(file.sub(/\.txt\z/, ".html"), "<!-- #{Capybara.current_session.current_url rescue nil} -->\n#{html}")
        end
      rescue StandardError => e
        warn "browser_debug: teardown: #{e.class}: #{e.message}"
      end
    end
    super
  end
end

Minitest::Test.prepend(BrowserDebug) if ENV["BROWSER_DEBUG"]
