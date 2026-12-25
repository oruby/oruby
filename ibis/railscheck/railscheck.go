// Package railscheck tells which of pure's Go shortcuts for Rails methods
// (pure/arel_fast.go, url_fast.go, relation_fast.go, i18n_fast.go) fit the
// gems of an application.
//
// A shortcut stands in for Ruby methods, so it is right only as long as they
// say what they said when it was written. Version numbers do not tell: Rails
// changes such methods in patch releases too. Each shortcut therefore names
// the methods it relies on (parts.go), and known.go lists the fingerprint of
// every text of them that was reviewed. oruby build fingerprints the gems it
// packs and turns off, by itself, a shortcut with a method it does not know;
// Ruby then runs that part.
//
// For a new release run cmd/ibis-railscheck, review the differences it
// prints, run the parity tests and add the fingerprints to known.go.
package railscheck

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/oruby/oruby/ibis/railsparts"
)

// Source is a gem's file and what is relied on in it: method names,
// constants (upper case) and "attr" for its attr_* lines. A name with
// several definitions in the file counts as all of them.
type Source struct {
	Gem, File string
	Names     []string
}

// Part is one shortcut.
type Part struct {
	Name    string // as in Result.Name
	Title   string // for the build's report
	Sources []Source
}

// Result is what Check found for a part.
type Result struct {
	Name, Title string
	OK          bool
	Variants    railsparts.Variant
	Unknown     []string // "file#name" without a reviewed fingerprint
	Missing     string   // a gem the application does not have; not a problem
}

var defLine = regexp.MustCompile(`^(\s*)(?:(?:private|protected|public|module_function)\s+)?def\s+\S`)

// Texts returns the normalized source of name in file src: every definition
// of it, in order, without comments on lines of their own, blank lines and
// indentation. A definition ends at the "end" indented as its def, which
// holds for the gems here; anywhere else the text would differ from the
// reviewed one, which only turns a shortcut off.
func Texts(src, name string) string {
	lines := strings.Split(src, "\n")
	var out strings.Builder
	add := func(l string) {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out.WriteString(l)
			out.WriteByte('\n')
		}
	}
	indentOf := func(l string) int { return len(l) - len(strings.TrimLeft(l, " \t")) }
	isConst := name[0] >= 'A' && name[0] <= 'Z'
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		switch {
		case name == "attr":
			if strings.HasPrefix(t, "attr_") || strings.HasPrefix(t, "alias") {
				add(l)
				for strings.HasSuffix(strings.TrimSpace(lines[i]), ",") && i+1 < len(lines) {
					i++
					add(lines[i])
				}
			}
			continue
		case isConst:
			if rest, ok := strings.CutPrefix(t, name); !ok || !strings.HasPrefix(strings.TrimLeft(rest, " "), "= ") {
				continue
			}
		default:
			if !defLine.MatchString(l) || defName(t) != name {
				continue
			}
		}
		add(l)
		n := indentOf(l)
		if !isConst && oneLine(t) {
			continue
		}
		for i+1 < len(lines) {
			next := lines[i+1]
			nt := strings.TrimSpace(next)
			if nt != "" && indentOf(next) <= n {
				if closes := strings.HasPrefix(nt, "end") || isConst && strings.ContainsRune("])}", rune(nt[0])); closes && (!isConst || indentOf(next) == n) {
					add(next)
					i++
				}
				break
			}
			add(next)
			i++
		}
	}
	return out.String()
}

// defName is the method a trimmed def line defines.
func defName(t string) string {
	_, t, _ = strings.Cut(t, "def ")
	t = strings.TrimPrefix(strings.TrimSpace(t), "self.")
	for _, op := range []string{"[]=", "[]", "==", "=~", "<<", "+", "|", "-", "&"} {
		if strings.HasPrefix(t, op) {
			return op
		}
	}
	end := strings.IndexFunc(t, func(r rune) bool {
		return !(r == '_' || r == '?' || r == '!' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	})
	if end < 0 {
		return t
	}
	if t[end] == '=' && end+1 < len(t) && (t[end+1] == '(' || t[end+1] != ' ' && t[end+1] != '=') {
		end++ // a writer: x=(v)
	}
	return t[:end]
}

var endless = regexp.MustCompile(`^(?:\w+\s+)?def\s+[^\s(]+(?:\([^)]*\))?\s+=\s`)

// oneLine reports whether a def line is the whole definition.
func oneLine(t string) bool {
	return strings.HasSuffix(t, "; end") || strings.HasSuffix(t, ";end") || endless.MatchString(t)
}

// Absent is the fingerprint of a name the file does not define.
const Absent = "absent"

// Fingerprint is the fingerprint of name's text in src.
func Fingerprint(src, name string) string {
	t := Texts(src, name)
	if t == "" {
		return Absent
	}
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:6])
}

// Check compares the application's gems (name to directory) with known.go.
func Check(gems map[string]string) []Result {
	var res []Result
	for _, p := range Parts {
		r := Result{Name: p.Name, Title: p.Title, OK: true}
		for _, s := range p.Sources {
			dir := gems[s.Gem]
			if dir == "" {
				r.OK, r.Missing = false, s.Gem
				break
			}
			src, _ := os.ReadFile(filepath.Join(dir, "lib", filepath.FromSlash(s.File))) // unreadable: all absent
			for _, n := range s.Names {
				key := s.File + "#" + n
				v, ok := known[key][Fingerprint(string(src), n)]
				if !ok {
					r.OK = false
					r.Unknown = append(r.Unknown, key)
				}
				r.Variants |= v
			}
		}
		slices.Sort(r.Unknown)
		res = append(res, r)
	}
	return res
}

// String is r as the build reports it.
func (r Result) String() string {
	switch {
	case r.OK:
		return r.Title + ": on"
	case r.Missing != "":
		return r.Title + ": off (no " + r.Missing + ")"
	}
	names, more := r.Unknown, ""
	if len(names) > 5 {
		names, more = names[:4], fmt.Sprintf(" and %d more", len(names)-4)
	}
	return r.Title + ": off, Ruby runs it (changed: " + strings.Join(names, ", ") + more + ")"
}
