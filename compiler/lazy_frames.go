package compiler

import (
	"fmt"
	"strconv"
	"strings"
)

// lazySourceTables gives a generated Go file with lazy source frames its
// line tables: for every function with line marks (lazyLineMark), the
// pairs (Go line of the mark, Ruby line) the runtime maps a Go stack frame's
// line through (oruby.AotSourceFuncs). It runs on the file as written, after
// formatting, and appends an init function, so no line moves.
func lazySourceTables(src string) string {
	if !strings.Contains(src, lazyLineMark) {
		return src
	}
	type fnLines struct {
		name, meta string
		lines      []string
	}
	var fns []*fnLines
	var cur *fnLines
	curName, lastMeta := "", ""
	line := 0
	for rest := src; rest != ""; {
		line++
		var text string
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			text, rest = rest[:i], rest[i+1:]
		} else {
			text, rest = rest, ""
		}
		switch {
		case strings.HasPrefix(text, "var ") && strings.Contains(text, "_src = oruby.AotSourceMeta("):
			lastMeta = strings.TrimPrefix(text[:strings.Index(text, " = ")], "var ")
		case strings.HasPrefix(text, "func ") && !strings.HasPrefix(text, "func ("):
			name := text[len("func "):]
			if i := strings.IndexAny(name, "(["); i >= 0 {
				name = name[:i]
			}
			curName, cur = name, nil
		default:
			t := strings.TrimLeft(text, " \t")
			if !strings.HasPrefix(t, lazyLineMark) || curName == "" || lastMeta == "" {
				continue
			}
			rb, err := strconv.Atoi(strings.TrimSpace(t[len(lazyLineMark):]))
			if err != nil {
				continue
			}
			if cur == nil {
				cur = &fnLines{name: curName, meta: lastMeta}
				fns = append(fns, cur)
			}
			cur.lines = append(cur.lines, strconv.Itoa(line), strconv.Itoa(rb))
		}
	}
	if len(fns) == 0 {
		return src
	}
	var b strings.Builder
	b.Grow(len(src) + 64*len(fns))
	b.WriteString(src)
	if !strings.HasSuffix(src, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("\n// the line tables of the compiled frames (lazy source frames)\nfunc init() {\n\toruby.AotSourceFuncs([]oruby.AotSourceFunc{\n")
	for _, f := range fns {
		fmt.Fprintf(&b, "\t\t{Fn: %s, Meta: %s, Lines: []int32{%s}},\n", f.name, f.meta, strings.Join(f.lines, ", "))
	}
	b.WriteString("\t})\n}\n")
	return b.String()
}
