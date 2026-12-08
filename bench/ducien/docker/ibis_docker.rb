require "rack"
require "oruby/rack"

app = Rack::Builder.parse_file(File.expand_path("config.ru", __dir__))
app = app.first if app.is_a?(Array)
Rack::Handler::ORuby.run(app, Host: ENV.fetch("HOST", "0.0.0.0"), Port: Integer(ENV.fetch("PORT", "3000")))
