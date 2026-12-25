// Command ibis-railscheck shows how the Ruby methods that Ibis's Go
// shortcuts rely on differ between unpacked gems (see ibis/railscheck).
//
//	ibis-railscheck DIR...            check each directory of gems
//	ibis-railscheck -parts DIR        its shortcuts as name:variants
//	ibis-railscheck -table DIR        the fingerprints of all of them, for known.go
//	ibis-railscheck -diff A B         the methods that differ, with both texts
//
// DIR holds directories named NAME-VERSION, each a gem (or its src/).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/railscheck"
)

type gem struct{ name, version, dir string }

func gems(dir string) (res []gem) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, e := range entries {
		i := strings.LastIndexByte(e.Name(), '-')
		d := filepath.Join(dir, e.Name())
		if info, err := os.Stat(d); i < 0 || err != nil || !info.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(d, "src", "lib")); err == nil {
			d = filepath.Join(d, "src")
		}
		res = append(res, gem{e.Name()[:i], e.Name()[i+1:], d})
	}
	slices.SortFunc(res, func(a, b gem) int {
		if a.name != b.name {
			return strings.Compare(a.name, b.name)
		}
		return compareVersions(a.version, b.version)
	})
	return res
}

func compareVersions(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m - n
		}
	}
	return len(x) - len(y)
}

func read(g gem, file string) string {
	b, _ := os.ReadFile(filepath.Join(g.dir, "lib", file))
	return string(b)
}

func each(f func(s railscheck.Source, name string)) {
	seen := map[string]bool{}
	for _, p := range railscheck.Parts {
		for _, s := range p.Sources {
			for _, n := range s.Names {
				if k := s.File + "#" + n; !seen[k] {
					seen[k] = true
					f(s, n)
				}
			}
		}
	}
}

func table(all []gem) {
	each(func(s railscheck.Source, name string) {
		var prints, from, to []string
		for _, g := range all {
			if g.name != s.Gem {
				continue
			}
			p := railscheck.Fingerprint(read(g, s.File), name)
			if n := len(prints); n > 0 && prints[n-1] == p {
				to[n-1] = g.version
				continue
			}
			prints, from, to = append(prints, p), append(from, g.version), append(to, g.version)
		}
		fmt.Printf("\t%q: {\n", s.File+"#"+name)
		done := map[string]bool{}
		for i, p := range prints {
			if done[p] {
				continue
			}
			done[p] = true
			fmt.Printf("\t\t%q: 0, // %s-%s\n", p, from[i], to[i])
		}
		fmt.Print("\t},\n")
	})
}

func diff(a, b string) {
	find := func(dir, name string) (g gem) {
		for _, x := range gems(dir) {
			if x.name == name {
				g = x // the newest
			}
		}
		return g
	}
	each(func(s railscheck.Source, name string) {
		x, y := railscheck.Texts(read(find(a, s.Gem), s.File), name), railscheck.Texts(read(find(b, s.Gem), s.File), name)
		if x == y {
			return
		}
		tmp, err := os.MkdirTemp("", "railscheck")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer os.RemoveAll(tmp)
		os.WriteFile(filepath.Join(tmp, "a"), []byte(x), 0o644)
		os.WriteFile(filepath.Join(tmp, "b"), []byte(y), 0o644)
		out, _ := exec.Command("diff", "-U3", filepath.Join(tmp, "a"), filepath.Join(tmp, "b")).Output()
		_, body, _ := strings.Cut(string(out), "\n@@")
		fmt.Printf("=== %s#%s\n@@%s\n", s.File, name, body)
	})
}

func main() {
	args := os.Args[1:]
	switch {
	case len(args) == 2 && args[0] == "-table":
		table(gems(args[1]))
	case len(args) == 2 && args[0] == "-parts":
		have := map[string]string{}
		for _, g := range gems(args[1]) {
			have[g.name] = g.dir
		}
		var on []string
		for _, r := range railscheck.Check(have) {
			if r.OK {
				on = append(on, fmt.Sprintf("%s:%d", r.Name, r.Variants))
			}
		}
		fmt.Println(strings.Join(on, ","))
	case len(args) == 3 && args[0] == "-diff":
		diff(args[1], args[2])
	case len(args) > 0 && args[0][0] != '-':
		for _, dir := range args {
			have := map[string]string{}
			for _, g := range gems(dir) {
				have[g.name] = g.dir
			}
			fmt.Println(dir)
			for _, r := range railscheck.Check(have) {
				fmt.Println("  " + r.String())
			}
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: ibis-railscheck DIR... | -parts DIR | -table DIR | -diff DIR DIR")
		os.Exit(2)
	}
}
