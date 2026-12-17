//go:build !oruby_pure

package stdlib

import "github.com/oruby/oruby"

// A platform gem (x86_64-linux, arm64-darwin, x64-mingw-ucrt ...) carries
// an extension built for MRI: oruby does not load it (the C API's ABI
// marker), so RubyGems and Bundler take the gem's source (ruby platform)
// variant, as they do for TruffleRuby. Its extension is built against
// oruby's C API, or not at all where oruby's Go version stands in for it
// (ORubyEmbeddedBuild).
//
// Gem::Platform::ORUBY_REUSE_AS_BINARY are the gems whose platform variants
// hold no MRI extension, only a native program the gem runs (TruffleRuby's
// REUSE_AS_BINARY_ON_TRUFFLERUBY, and the CLI wrappers of Rails apps): for
// them the platform variant is still taken, as their source variant has no
// program or fetches it.
func init() {
	oruby.AfterLoad("rubygems/platform.rb", `
class Gem::Platform
  ORUBY_REUSE_AS_BINARY = %w[
    libv8 libv8-node sorbet-static sorbet-static-and-runtime
    tailwindcss-ruby tailwindcss-rails sass-embedded
  ]

  def self.match_gem?(platform, gem_name)
    raise "Not a string: #{gem_name.inspect}" unless String === gem_name
    if ORUBY_REUSE_AS_BINARY.include?(gem_name)
      match_platforms?(platform, [Gem::Platform::RUBY, Gem::Platform.local])
    else
      match_platforms?(platform, [Gem::Platform::RUBY])
    end
  end
end
`)
	oruby.AfterLoad("bundler/force_platform.rb", `
module Bundler
  module ForcePlatform
    def default_force_ruby_platform
      !Gem::Platform::ORUBY_REUSE_AS_BINARY.include?(name)
    end
  end
end
`)
}
