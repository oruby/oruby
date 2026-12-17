package stdlib

import "github.com/oruby/oruby"

// On Windows a platform gem (x64-mingw-ucrt) carries an extension built
// for MRI, linked against MRI's DLL: oruby does not load it (the C API's
// ABI marker), so RubyGems and Bundler take the gem's source (ruby
// platform) variant, as they do for TruffleRuby. Its extension is built
// against oruby's C API (gem/capi/winstub), or not at all where oruby's Go
// version stands in for it (ORubyEmbeddedBuild).
func init() {
	oruby.AfterLoad("rubygems/platform.rb", `
class Gem::Platform
  def self.match_gem?(platform, gem_name)
    raise "Not a string: #{gem_name.inspect}" unless String === gem_name
    match_platforms?(platform, [Gem::Platform::RUBY])
  end
end
`)
	oruby.AfterLoad("bundler/force_platform.rb", `
module Bundler
  module ForcePlatform
    def default_force_ruby_platform
      true
    end
  end
end
`)
}
