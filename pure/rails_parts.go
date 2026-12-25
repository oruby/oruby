package pure

import "github.com/oruby/oruby/ibis/railsparts"

// railsParts are the shortcuts for Rails methods that the build checked
// against the application's gems, with their variants. Without a check (nil:
// a program that is not an Ibis build, the tests) the shortcuts go by the
// version they were written for.
var railsParts map[string]railsparts.Variant

// SetRailsParts names the shortcuts that fit the application's gems; all
// others stay off. A generated program calls it before it opens a state.
func SetRailsParts(parts map[string]railsparts.Variant) {
	if parts == nil {
		parts = map[string]railsparts.Variant{}
	}
	railsParts = parts
}

// railsPart reports whether shortcut name may run, and its variants;
// written tells whether the gem has the version the shortcut was written for.
func railsPart(name string, written bool) (railsparts.Variant, bool) {
	if railsParts == nil {
		return 0, written
	}
	v, ok := railsParts[name]
	return v, ok
}

// railsVersion is a Rails gem's VERSION module as major.minor (81 for 8.1),
// or 0.
func (mrb *MrbState) railsVersion(module string) int64 {
	c, _ := resolveSnapshotOwner(mrb, module)
	if c == nil {
		return 0
	}
	major, _ := c.iv.get(mrb.Intern("MAJOR"))
	minor, _ := c.iv.get(mrb.Intern("MINOR"))
	if !major.IsInt() || !minor.IsInt() {
		return 0
	}
	return major.Int()*10 + minor.Int()
}
