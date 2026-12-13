# Entry of the Ducien test binary (bench/ducien/tests): runs what bin/rails
# would (`ducien-test test test/models`, `ducien-test db:test:prepare`).
# The app and its tests are in the binary, under __dir__; the working
# directory is the app copy on disk, where tmp/, log/ and storage/ live.
APP_PATH = File.expand_path("config/application", __dir__)
require_relative "config/boot"

require "rake"
bundled_rakefile = File.expand_path("Rakefile", __dir__)
Rake::Application.prepend(Module.new do
  define_method(:find_rakefile_location) { super() || [bundled_rakefile, Dir.pwd] }
end)

if ARGV.first == "test"
  # test paths name the bundled tests, not the working directory's
  ARGV[1..] = ARGV[1..].map { |a| a.start_with?("test/") || a == "test" ? File.join(__dir__, a) : a }
  require_relative "json_reporter"
end

begin
  require "rails/commands"
rescue SystemExit
  raise
rescue Exception => e
  # the error with its backtrace, as MRI prints an uncaught one
  warn e.full_message(highlight: false)
  exit 1
end
