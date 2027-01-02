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

// classGuard watches the classes a shortcut stands in for: a gem or the
// application may define their methods again, or prepend to them, at any time.
type classGuard struct {
	watch []watchedClass
	clean bool // none was patched when last looked at
}

type watchedClass struct {
	c      *RClass
	serial uint32
	only   []MrbSym // the methods that matter; nil: all of the class's own
	// prepended: Rails itself prepends a module to the class
	prepended bool
}

// reset forgets the classes; until some are added nothing is unpatched.
func (g *classGuard) reset() { *g = classGuard{} }

// add watches classes, to be looked at before their first use.
func (g *classGuard) add(classes ...*RClass) {
	for _, c := range classes {
		g.watch = append(g.watch, watchedClass{c: c, serial: c.serial - 1})
	}
}

// addMethods watches a class of which only these methods matter. Rails itself
// defines others again, as when it deprecates them.
func (g *classGuard) addMethods(c *RClass, only ...MrbSym) {
	g.watch = append(g.watch, watchedClass{c: c, serial: c.serial - 1, only: only})
}

// addPrepended watches a class that Rails itself prepends a module to. Of
// another module prepended to it, this does not tell.
func (g *classGuard) addPrepended(c *RClass) {
	g.watch = append(g.watch, watchedClass{c: c, serial: c.serial - 1, prepended: true})
}

// changed reports whether a class has changed since look.
func (g *classGuard) changed() bool {
	for i := range g.watch {
		if w := &g.watch[i]; w.serial != w.c.serial {
			return true
		}
	}
	return false
}

// look judges the classes as they are now and returns one that is patched.
func (g *classGuard) look() (patched *RClass) {
	for i := range g.watch {
		w := &g.watch[i]
		w.serial = w.c.serial
		if w.patched() {
			patched = w.c
		}
	}
	g.clean = patched == nil
	return patched
}

// unpatched reports whether the classes are as their gem defines them.
func (g *classGuard) unpatched() bool {
	if g.changed() {
		g.look()
	}
	return g.clean
}

func (w *watchedClass) patched() bool {
	if w.prepended {
		return w.c.methodReplaced
	}
	if w.only == nil || w.c.flags&classIsPrepended != 0 {
		return classPatched(w.c)
	}
	for _, m := range w.only {
		if _, ok := w.c.replacedMethods[m]; ok {
			return true
		}
	}
	return false
}

// classPatched reports whether c is not as it was first defined.
func classPatched(c *RClass) bool {
	return c != nil && (c.methodReplaced || c.flags&classIsPrepended != 0)
}

// symName is a Symbol a shortcut uses, and its name.
type symName struct {
	p *MrbSym
	n string
}

func (mrb *MrbState) internAll(names []symName) {
	for _, s := range names {
		*s.p = mrb.Intern(s.n)
	}
}
