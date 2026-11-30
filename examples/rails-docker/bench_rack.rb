require "json"
require "rack/mock"

app = Rails.application
expected = {"/health" => {"status" => "ok", "score" => 42}, "/posts" => []}
expected.each do |path, json|
  env = Rack::MockRequest.env_for(path, "HTTP_ACCEPT" => "application/json")
  request = lambda do
    status, headers, body = app.call(env.dup)
    output = +""
    begin
      body.each { |part| output << part }
    ensure
      body.close if body.respond_to?(:close)
    end
    raise "unexpected HTTP status #{status} for #{path}" unless status == 200
    output
  end

  raise "unexpected JSON for #{path}" unless JSON.parse(request.call) == json
  300.times { request.call }
  requests = 1_200
  batches = 5.times.map do
    start = Process.clock_gettime(Process::CLOCK_MONOTONIC)
    requests.times { request.call }
    (Process.clock_gettime(Process::CLOCK_MONOTONIC) - start) * 1_000 / requests
  end
  puts "#{RUBY_ENGINE} #{path}: #{batches.sort[2].round(4)} ms (median of five batch means)"
end
