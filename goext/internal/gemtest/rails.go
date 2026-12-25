package gemtest

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby/rt"
)

// railsGems are what ActiveRecord loads that is not in the runtime.
var railsGems = map[string]string{
	"activerecord-8.1.4.1":  "lib",
	"activesupport-8.1.4.1": "lib",
	"activemodel-8.1.4.1":   "lib",
	"i18n-*":                "lib",
	"tzinfo-*":              "lib",
	"concurrent-ruby-*":     "lib/concurrent-ruby",
	"connection_pool-*":     "lib",
	"logger-*":              "lib",
}

// RailsPrelude is Ruby that loads ActiveRecord 8.1 from the installed Ruby's
// gems; the test is skipped without them.
func RailsPrelude(t *testing.T) string {
	t.Helper()
	home, _ := os.UserHomeDir()
	lib := filepath.Join(home, ".local/share/mise/installs/ruby/4.0.10/lib/ruby")
	code := ""
	for gem, sub := range railsGems {
		if rt.Pure && gem == "concurrent-ruby-*" {
			continue // the runtime's own: the gem's Map deadlocks on engines it does not know
		}
		found, _ := filepath.Glob(filepath.Join(lib, "gems/4.0.0/gems", gem))
		if len(found) == 0 {
			t.Skipf("gem %s is not installed", gem)
		}
		code += fmt.Sprintf("$LOAD_PATH << %q\n", filepath.Join(found[len(found)-1], sub))
	}
	if !rt.Pure {
		return code + fmt.Sprintf("$LOAD_PATH << %q\nrequire 'rubygems'\nrequire 'active_record'\n", filepath.Join(lib, "4.0.0"))
	}
	// one library of Ruby's own is missing on pure, and RubyGems, which a
	// compiled app gets from the compiler
	std := t.TempDir()
	src, err := os.ReadFile(filepath.Join(lib, "4.0.0/ipaddr.rb"))
	if err == nil {
		err = os.WriteFile(filepath.Join(std, "ipaddr.rb"), src, 0o600)
	}
	if err != nil {
		t.Skip(err)
	}
	return code + fmt.Sprintf("$LOAD_PATH << %q\n", std) + `
module Gem
  class Version
    include Comparable
    def self.new(v) = v.is_a?(self) ? v : super
    def initialize(v) = @segments = v.to_s.split(".").map(&:to_i)
    attr_reader :segments
    def to_s = @segments.join(".")
    def <=>(other) = @segments <=> Version.new(other).segments
  end
  def self.path = []
  def self.dir = ""
  def self.default_dir = ""
  def self.loaded_specs = {}
end
def gem(*) = true
require "active_record"
`
}

//go:embed activerecord.rb
var activeRecordTest string

// ActiveRecord runs activerecord.rb, the behavior every adapter must have, on
// the database db ("sqlite", "postgres", "mysql") that config, a Ruby Hash
// literal, connects to; feature is the driver gem.
func ActiveRecord(t *testing.T, feature, db, config string) {
	t.Helper()
	Run(t, RailsPrelude(t)+fmt.Sprintf("require %q\nDB = %q\nCONFIG = %s\n", feature, db, config)+activeRecordTest)
}

//go:embed connection.rb
var connectionTest string

// Connection runs connection.rb, the behavior every GoSQL connection must
// have, on the database db that config, a Ruby Hash literal, connects to.
func Connection(t *testing.T, feature, db, config string) {
	t.Helper()
	Run(t, fmt.Sprintf("require %q\nDB = %q\nCONFIG = %s\n", feature, db, config)+connectionTest)
}

//go:embed pool.rb
var poolTest string

// Pool runs pool.rb, the behavior of a GoSQL::Pool, on the database db that
// config, a Ruby Hash literal, connects to.
func Pool(t *testing.T, feature, db, config string) {
	t.Helper()
	Run(t, fmt.Sprintf("require %q\nDB = %q\nCONFIG = %s\n", feature, db, config)+poolTest)
}
