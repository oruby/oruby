require "rack"
require "oruby/rack"

app = Rack::Builder.parse_file(File.expand_path("config.ru", __dir__))
app = app.first if app.is_a?(Array)
require "ibis/snapshot_methods" if ENV["IBIS_SNAPSHOT_METHODS"] == "1"
Rack::Handler::ORuby.run(app, Host: "127.0.0.1", Port: Integer(ENV.fetch("PORT")))
