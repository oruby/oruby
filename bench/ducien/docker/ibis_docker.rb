# Entry of the Ducien pure binary. With no arguments (or "server") it serves
# the app; otherwise it runs what bin/rails would: db:prepare, db:migrate,
# db:seed, runner, routes, rake tasks, ... (`ducien db:prepare`).
if ARGV.empty? || ARGV.first == "server"
  ARGV.shift
  require "rack"
  require "oruby/rack"

  app = Rack::Builder.parse_file(File.expand_path("config.ru", __dir__))
  app = app.first if app.is_a?(Array)
  Rack::Handler::ORuby.run(app, Host: ENV.fetch("HOST", "0.0.0.0"), Port: Integer(ENV.fetch("PORT", "3000")))
else
  APP_PATH = File.expand_path("config/application", __dir__)
  require_relative "config/boot"

  # The app's files are in the binary (__dir__ is its virtual root), and the
  # working directory cannot be there: without a Rakefile in the working
  # directory, Rake loads the bundled one.
  require "rake"
  bundled_rakefile = File.expand_path("Rakefile", __dir__)
  Rake::Application.prepend(Module.new do
    define_method(:find_rakefile_location) { super() || [bundled_rakefile, Dir.pwd] }
  end)

  require "rails/commands"
end
