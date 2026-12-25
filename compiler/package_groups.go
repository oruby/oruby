package compiler

import (
	"bytes"
	"fmt"
	"go/format"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// A grouped package build puts the modules of a bundle into several Go
// packages of about GroupSize modules each, instead of one package. `go build`
// compiles packages in parallel and caches each one, so a bundle of thousands
// of files builds on all cores and only the packages whose modules changed
// are built again.
//
// Modules that refer to each other's compiled functions (`Mod_N_...`, a direct
// call to a unique top-level method) stay in one package, since a call across
// packages would need exported names; modules in different packages find each
// other through the require registry in the main package, as `require` does.
//
// Every group package holds a copy of the (stateless) helpers, its own symbol
// and string tables numbered from zero, an exported Init that fills them for a
// state, and RequireHook, which main points at its registry.

type rawModule struct {
	index int
	text  string // the whole file, not yet formatted, with global sym_N/str_N names
	gem   string // ORB gem directory, when generating the Ibis project layout
}

type groupPackage struct {
	name       string // Go package and import alias
	dir        string // relative Go package directory
	importPath string
	modules    []int // indexes into the bundle's modules
}

var (
	modRefRe      = regexp.MustCompile(`\bMod_(\d+)_`)
	symUseRe      = regexp.MustCompile(`\bsym_(\d+)\b`)
	strUseRe      = regexp.MustCompile(`\bstr_(\d+)\b`)
	icUseRe       = regexp.MustCompile(`\b_ic_(\d+)\b`)
	pkgLineRe     = regexp.MustCompile(`(?m)^package \w+$`)
	fileNameChars = regexp.MustCompile(`[^a-z0-9]+`)
	gemDirName    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
)

func sourceGemDir(path string) string {
	rest, ok := strings.CutPrefix(filepath.ToSlash(path), "gems/")
	if !ok {
		return ""
	}
	name, _, ok := strings.Cut(rest, "/")
	if !ok || !gemDirName.MatchString(name) {
		return ""
	}
	return "gems/" + name
}

func rewriteTableRefs(s string) string {
	s = symUseRe.ReplaceAllString(s, "_t.Syms[$1]")
	s = strUseRe.ReplaceAllString(s, "_t.Strs[$1]")
	s = icUseRe.ReplaceAllString(s, "_t.ICs[$1]")
	return dropUnusedPkgTables(s)
}

const pkgTablesPrologue = "\t_t := mrb.AotPkg(aotPkgID)\n\t_ = _t\n"

var pkgTablesUseRe = regexp.MustCompile(`\b_t\b`)

// localizeFnICs gives each top-level function in s its own block of inline
// caches, numbered by *fns: the function takes it at entry (FnICs, which
// makes it at the first call) and its sites index it. Most functions of a
// bundle never run (on a Rails app 85% of the sites are never used), so one
// table for the package would mostly be garbage that is never freed.
func localizeFnICs(s string, fns *int) string {
	var b strings.Builder
	b.Grow(len(s) + len(s)/64)
	for len(s) > 0 {
		chunk := nextTopLevelFunc(s)
		s = s[len(chunk):]
		local := map[string]int{}
		chunk = icUseRe.ReplaceAllStringFunc(chunk, func(ic string) string {
			k, ok := local[ic]
			if !ok {
				k = len(local)
				local[ic] = k
			}
			return "_ics[" + strconv.Itoa(k) + "]"
		})
		if len(local) > 0 {
			i := strings.Index(chunk, pkgTablesPrologue)
			if i < 0 {
				panic("compiler: a function with inline caches does not load its package tables")
			}
			i += len(pkgTablesPrologue)
			chunk = chunk[:i] + fmt.Sprintf("\t_ics := (*[%d]oruby.AotIC)(_t.FnICs(%d, %d))\n", len(local), *fns, len(local)) + chunk[i:]
			*fns++
		}
		b.WriteString(chunk)
	}
	return b.String()
}

// nextTopLevelFunc is the start of s up to its next top-level function: one
// function, or what precedes the first.
func nextTopLevelFunc(s string) string {
	end := strings.Index(s[1:], "\nfunc ")
	if end < 0 {
		return s
	}
	return s[:end+2]
}

// dropUnusedPkgTables removes the package-table load from the functions in
// s that read no symbol, string or cache from it, so a small method does
// not pay a load it never uses.
func dropUnusedPkgTables(s string) string {
	if !strings.Contains(s, pkgTablesPrologue) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		chunk := nextTopLevelFunc(s)
		s = s[len(chunk):]
		if i := strings.Index(chunk, pkgTablesPrologue); i >= 0 &&
			len(pkgTablesUseRe.FindAllStringIndex(chunk, 3)) == 2 {
			chunk = chunk[:i] + chunk[i+len(pkgTablesPrologue):]
		}
		b.WriteString(chunk)
	}
	return b.String()
}

// planGroups packs the modules into packages of about size modules, keeping
// modules that refer to each other together (a larger group when they must).
func planGroups(raws []rawModule, size, maxBytes int, modulePath string) []groupPackage {
	n := len(raws)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	join := func(i, j int) {
		a, b := find(i), find(j)
		if a != b {
			parent[max(a, b)] = min(a, b)
		}
	}
	byGem := make(map[string]int)
	for _, r := range raws {
		if r.gem != "" && maxBytes == 0 {
			if first, ok := byGem[r.gem]; ok {
				join(r.index, first)
			} else {
				byGem[r.gem] = r.index
			}
		}
		for _, m := range modRefRe.FindAllStringSubmatch(r.text, -1) {
			j, err := strconv.Atoi(m[1])
			if err == nil && j != r.index && j >= 0 && j < n {
				join(r.index, j)
			}
		}
	}
	comps := make(map[int][]int)
	var order []int
	for i := 0; i < n; i++ {
		root := find(i)
		if _, ok := comps[root]; !ok {
			order = append(order, root)
		}
		comps[root] = append(comps[root], i)
	}
	if maxBytes > 0 {
		return planBoundedGroups(raws, comps, order, size, maxBytes, modulePath)
	}
	var groups []groupPackage
	var cur []int
	add := func(dir string, indices []int) {
		if len(indices) == 0 {
			return
		}
		name := fmt.Sprintf("g%03d", len(groups))
		if dir == "" {
			dir = name
		}
		groups = append(groups, groupPackage{name: name, dir: dir, importPath: modulePath + "/" + dir, modules: indices})
	}
	flush := func() {
		add("", cur)
		cur = nil
	}
	for _, root := range order {
		indices := comps[root]
		gem := componentGem(raws, indices)
		if gem != "" {
			flush()
			add(gem, indices)
			continue
		}
		cur = append(cur, indices...)
		if len(cur) >= size {
			flush()
		}
	}
	flush()
	return groups
}

func componentGem(raws []rawModule, indices []int) string {
	gem := raws[indices[0]].gem
	for _, i := range indices[1:] {
		if raws[i].gem != gem {
			return ""
		}
	}
	return gem
}

// Treat direct references as indivisible, then pack each gem's components
// independently. The budget measures emitted source before formatting.
func planBoundedGroups(raws []rawModule, comps map[int][]int, order []int, size, maxBytes int, modulePath string) []groupPackage {
	type batch struct {
		group int
		bytes int
	}
	var groups []groupPackage
	current := make(map[string]batch)
	for _, root := range order {
		indices := comps[root]
		gem := componentGem(raws, indices)
		var sourceBytes int
		for _, i := range indices {
			sourceBytes += len(raws[i].text)
		}
		b, ok := current[gem]
		if !ok || len(groups[b.group].modules)+len(indices) > size || b.bytes+sourceBytes > maxBytes {
			name := fmt.Sprintf("g%03d", len(groups))
			dir := name
			if gem != "" {
				dir = gem + "/" + name
			}
			b = batch{group: len(groups)}
			groups = append(groups, groupPackage{name: name, dir: dir, importPath: modulePath + "/" + dir})
		}
		groups[b.group].modules = append(groups[b.group].modules, indices...)
		b.bytes += sourceBytes
		current[gem] = b
	}
	return groups
}

// localizeTables renames the global sym_N/str_N names in texts to numbers
// local to the group (in order of first use). It returns the rewritten texts,
// the var block declaring the tables and the statements that fill them for a
// state.
func (g *CodeGen) localizeTables(texts []string) (out []string, vars, initBody string) {
	symLocal := map[int]int{}
	strLocal := map[int]int{}
	icLocal := map[int]int{}
	var symOrder, strOrder []int
	note := func(re *regexp.Regexp, local map[int]int, order *[]int, s string) {
		for _, m := range re.FindAllStringSubmatch(s, -1) {
			k, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			if _, ok := local[k]; !ok {
				local[k] = len(local)
				if order != nil {
					*order = append(*order, k)
				}
			}
		}
	}
	for _, t := range texts {
		note(symUseRe, symLocal, &symOrder, t)
		note(strUseRe, strLocal, &strOrder, t)
		note(icUseRe, icLocal, nil, t)
	}
	out = make([]string, len(texts))
	icFns := 0
	for i, t := range texts {
		if g.pure() {
			t = localizeFnICs(t, &icFns)
		}
		t = symUseRe.ReplaceAllStringFunc(t, func(s string) string {
			k, _ := strconv.Atoi(s[4:])
			return "_t.Syms[" + strconv.Itoa(symLocal[k]) + "]"
		})
		t = strUseRe.ReplaceAllStringFunc(t, func(s string) string {
			k, _ := strconv.Atoi(s[4:])
			return "_t.Strs[" + strconv.Itoa(strLocal[k]) + "]"
		})
		t = icUseRe.ReplaceAllStringFunc(t, func(s string) string {
			k, _ := strconv.Atoi(s[4:])
			return "_t.ICs[" + strconv.Itoa(icLocal[k]) + "]"
		})
		out[i] = dropUnusedPkgTables(t)
	}

	vars = "var aotPkgID = oruby.AotNextPkgID()\n\n"
	var b bytes.Buffer
	symsLit, strsLit := "nil", "nil"
	if len(symOrder) > 0 {
		var names []string
		for _, k := range symOrder {
			names = append(names, fmt.Sprintf("%q", g.symList[k]))
		}
		symsLit = "[]string{" + strings.Join(names, ", ") + "}"
	}
	if len(strOrder) > 0 {
		var strs []string
		for _, k := range strOrder {
			strs = append(strs, fmt.Sprintf("%q", g.strList[k]))
		}
		strsLit = "[]string{" + strings.Join(strs, ", ") + "}"
	}
	if g.pure() {
		fmt.Fprintf(&b, "\tmrb.AotInitPkgFns(aotPkgID, %s, %s, %d)\n", symsLit, strsLit, icFns)
	} else {
		fmt.Fprintf(&b, "\tmrb.AotInitPkg(aotPkgID, %s, %s, %d)\n", symsLit, strsLit, len(icLocal))
	}
	return out, vars, b.String()
}

// symTableMarker stands where a grouped build's main package gets its symbol
// table, which can be written only once the whole runtime text is known.
const symTableMarker = "/*ORUBY_SYMTABLE*/"

// pruneMainTable fills in the symbol table of the main package of a grouped
// build with the symbols and strings its own text uses; the group packages
// carry the rest.
func (g *CodeGen) pruneMainTable(src string) string {
	out, vars, initBody := g.localizeTables([]string{src})
	table := vars + "func initSymbols(mrb *oruby.MrbState) {\n" + initBody + "}\n\n"
	return strings.Replace(out[0], symTableMarker, table, 1)
}

// emitGroupPackages writes every group's files into files (keyed by relative
// path) and records the package of each module's root function in g.fnPkg.
func (g *CodeGen) emitGroupPackages(files map[string]string, modules []*ModuleUnit, raws []rawModule, groups []groupPackage) error {
	var helpers bytes.Buffer
	g.emitHelpers(&helpers)
	for gi, grp := range groups {
		g.opts.Progress.report("package", gi+1, len(groups), grp.name)
		texts := []string{"package " + grp.name + "\n\nimport (\n\t\"math\"\n\t\"unsafe\"\n\n" + g.runtimeImport() + ")\n" + helpers.String()}
		for _, mi := range grp.modules {
			texts = append(texts, pkgLineRe.ReplaceAllString(raws[mi].text, "package "+grp.name))
		}
		local, vars, initBody := g.localizeTables(texts)
		tables := "// Code generated by oruby-compiler. DO NOT EDIT.\n\npackage " + grp.name + "\n\nimport (\n" + g.runtimeImport() + ")\n\n" +
			vars + "// Init interns the group's symbols and strings in mrb.\nfunc Init(mrb *oruby.MrbState) {\n" + initBody + "}\n\n" + groupHook
		put := func(name, src string) error {
			path := grp.dir + "/" + name
			if g.opts.NoFormat {
				files[path] = g.finishFile(src)
				return nil
			}
			formatted, err := format.Source([]byte(src))
			if err != nil {
				return fmt.Errorf("formatting %s: %w\nSource:\n%s", path, err, src)
			}
			files[path] = g.finishFile(string(formatted))
			return nil
		}
		if err := put("aot_helpers.go", local[0]); err != nil {
			return err
		}
		if err := put("aot_tables.go", tables); err != nil {
			return err
		}
		for k, mi := range grp.modules {
			if err := put(g.moduleFileName(mi, modules[mi].RelPath), local[k+1]); err != nil {
				return err
			}
			g.fnPkg[g.info[modules[mi].Root].fn] = grp.name
		}
	}
	return nil
}

// qualFn is fn as the main package names it: with its group package's name
// when the module was put in one.
func (g *CodeGen) qualFn(fn string) string {
	if pkg, ok := g.fnPkg[fn]; ok {
		return pkg + "." + fn
	}
	return fn
}

// modFileName is the file of module i. A file name that ends in _GOARCH (or
// _GOOS_GOARCH) is built only for that architecture, and "386" is one: the
// plain name of module 386 would be silently left out of the package on every
// other platform.
func modFileName(i int) string {
	if i == 386 {
		return "aot_mod_386_.go"
	}
	return fmt.Sprintf("aot_mod_%03d.go", i)
}

func (g *CodeGen) moduleFileName(index int, rubyPath string) string {
	if !g.opts.SourceNames {
		return modFileName(index)
	}
	name := filepath.Base(rubyPath)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.Trim(fileNameChars.ReplaceAllString(strings.ToLower(name), "_"), "_")
	if name == "" {
		name = "source"
	}
	// The index distinguishes repeated basenames and avoids Go build suffixes.
	return fmt.Sprintf("ruby_%s_m%d.go", name, index)
}

const groupHook = `// RequireHook is set by the main package to its require registry.
var RequireHook func(mrb *oruby.MrbState, self, feature oruby.Value, dir string, kind int) (oruby.Value, error)

func doCompiledRequire(mrb *oruby.MrbState, self, feature oruby.Value, dir string, kind int) (oruby.Value, error) {
	return RequireHook(mrb, self, feature, dir, kind)
}
`
