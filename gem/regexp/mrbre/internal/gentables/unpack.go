package main

import (
	"fmt"
	"log"
	"regexp"
	"strings"
)

// mruby packs its tables by the byte. The Go port searches flat ones, where an
// entry is (first codepoint << bits) | value and a run ends where the next
// begins.

type run struct{ start, value int }

func numbers(source, name string) []int {
	tokens := entries(source, name)
	out := make([]int, len(tokens))
	for i, t := range tokens {
		out[i] = number(t)
	}
	return out
}

// strings of a C literal: NUL-terminated ones, or of width bytes each
func names(source, name string, width int) []string {
	m := regexp.MustCompile(`(?s)\b` + name + `\[\]\s*=\s*(.*?);`).FindStringSubmatch(source)
	if m == nil {
		log.Fatalf("missing C strings %s", name)
	}
	var all strings.Builder
	for _, s := range regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(m[1], -1) {
		all.WriteString(s[1])
	}
	if width == 0 {
		return strings.Split(strings.TrimSuffix(all.String(), `\0`), `\0`)
	}
	var out []string
	for s := all.String(); s != ""; s = s[width:] {
		out = append(out, s[:width])
	}
	return out
}

// varint reads a ULEB128 number and returns the bytes after it.
func varint(b []int) (n int, rest []int) {
	for shift := 0; ; shift += 7 {
		n |= (b[0] & 0x7f) << shift
		more := b[0]&0x80 != 0
		b = b[1:]
		if !more {
			return n, b
		}
	}
}

func joined(runs []run) []run {
	out := runs[:0:0]
	for _, r := range runs {
		if len(out) == 0 || out[len(out)-1].value != r.value {
			out = append(out, r)
		}
	}
	return out
}

// lengths decodes runs of (length, value) from U+0000 to the last codepoint.
// next takes one off the front; alternating values are expanded by expand.
func lengths(b []int, next func([]int) (length, value int, rest []int), expand func(cp, value int) int) []run {
	var runs []run
	cp := 0
	for len(b) > 0 {
		var n, value int
		n, value, b = next(b)
		if expand(0, value) == value {
			runs = append(runs, run{cp, value})
		} else {
			for i := range n {
				runs = append(runs, run{cp + i, expand(i, value)})
			}
		}
		cp += n
	}
	if cp != 0x110000 {
		log.Fatalf("runs end at %#x", cp)
	}
	return joined(runs)
}

func plain(_, value int) int { return value }

// inline is a run whose byte has its length above the value, or 0 and the
// length after it.
func inline(bits int) func([]int) (int, int, []int) {
	return func(b []int) (int, int, []int) {
		n, value := b[0]>>bits, b[0]&(1<<bits-1)
		b = b[1:]
		if n == 0 {
			n, b = varint(b)
		}
		return n, value, b
	}
}

func goRuns(name string, runs []run, bits int) string {
	var body strings.Builder
	fmt.Fprintf(&body, "\nvar %s = [...]uint32{\n", name)
	for _, r := range runs {
		fmt.Fprintf(&body, "0x%08X,\n", r.start<<bits|r.value)
	}
	body.WriteString("}\n")
	return body.String()
}

func goNames(name string, list []string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "\nvar %s = [...]string{\n", name)
	for _, s := range list {
		fmt.Fprintf(&body, "%q,\n", s)
	}
	body.WriteString("}\n")
	return body.String()
}

func constants(source string, list ...string) string {
	var body strings.Builder
	for _, name := range list {
		fmt.Fprintf(&body, "const %s = %s\n", camel(name), constant(source, name))
	}
	return body.String()
}

func generateCtype(header string) {
	source := read(header)
	masks := numbers(source, "re_ctype_masks")
	evenUpper, evenLower := number(constant(source, "RE_CTYPE_IDX_ALT_EVEN_UPPER")), number(constant(source, "RE_CTYPE_IDX_ALT_EVEN_LOWER"))
	upper, lower := number(constant(source, "RE_CTYPE_MASK_UPPER")), number(constant(source, "RE_CTYPE_MASK_LOWER"))
	shift := number(constant(source, "RE_CTYPE_PAGE_SHIFT"))
	var packed []run
	pages, low := numbers(source, "re_ctype_page"), numbers(source, "re_ctype_runs16")
	for p := range len(pages) - 1 {
		for _, e := range low[pages[p]:pages[p+1]] {
			packed = append(packed, run{p<<shift | e>>4, e & 0xf})
		}
	}
	for _, e := range numbers(source, "re_ctype_runs32") {
		packed = append(packed, run{e >> 4, e & 0xf})
	}
	first := number(constant(source, "RE_CTYPE_MIN"))
	var runs []run
	for i, r := range packed {
		start := r.start
		if i == 0 {
			start = first // page 0 has ASCII's part
		}
		switch r.value {
		case evenUpper, evenLower:
			// U is ((cp ^ idx) & 1), as re_utf8.c reads it
			for cp := start; cp < packed[i+1].start; cp++ {
				mask := lower
				if (cp^r.value)&1 != 0 {
					mask = upper
				}
				runs = append(runs, run{cp, mask})
			}
		default:
			runs = append(runs, run{start, masks[r.value]})
		}
	}
	const bits = "RE_CTYPE_MASK_BITS"
	write("tables_ctype.go", header, constants(source, bits, "RE_CTYPE_MIN", "RE_CTYPE_CNTRL_LO", "RE_CTYPE_CNTRL_HI")+
		goRuns("reCtypeRuns", joined(runs), number(constant(source, bits))))
}

func generateProp(header string) {
	source := read(header)
	gcBits, emojiBits := number(constant(source, "RE_PROP_GC_BITS")), number(constant(source, "RE_PROP_EMOJI_BITS"))
	upperLower, lowerUpper := number(constant(source, "RE_PROP_GC_ALT_UL")), number(constant(source, "RE_PROP_GC_ALT_LU"))
	gc := lengths(numbers(source, "re_prop_gc_runs"), inline(gcBits), func(i, value int) int {
		switch value { // Lu is 0 and Ll 1
		case upperLower:
			return i & 1
		case lowerUpper:
			return i&1 ^ 1
		}
		return value
	})
	emoji := lengths(numbers(source, "re_prop_emoji_runs"), inline(emojiBits), plain)
	write("tables_prop.go", header, constants(source, "RE_PROP_GC_BITS", "RE_PROP_EMOJI_BITS")+
		goNames("rePropGcNames", names(source, "re_prop_gc_names", 2))+goRuns("rePropGcRuns", gc, gcBits)+
		goNames("rePropEmojiNames", names(source, "re_prop_emoji_names", 0))+goRuns("rePropEmojiRuns", emoji, emojiBits))
}

func generateScript(header string) {
	source := read(header)
	var body strings.Builder
	body.WriteString("\nvar reScriptAliases = [...]struct {\nname string\nscript uint8\n}{\n")
	aliases := regexp.MustCompile(`\{\{'(.)','(.)','(.)','(.)'\},\s*(\d+)\}`).FindAllStringSubmatch(source, -1)
	if len(aliases) == 0 {
		log.Fatalf("%s: no script aliases", header)
	}
	for _, a := range aliases {
		fmt.Fprintf(&body, "{%q, %s},\n", strings.Join(a[1:5], ""), a[5])
	}
	body.WriteString("}\n")
	runs := lengths(numbers(source, "re_script_runs"), func(b []int) (int, int, []int) {
		n, rest := varint(b[1:])
		return n, b[0], rest
	}, plain)
	write("tables_script.go", header, constants(source, "RE_SCRIPT_BITS")+
		goNames("reScriptNames", names(source, "re_script_names", 0))+body.String()+
		goRuns("reScriptRuns", runs, number(constant(source, "RE_SCRIPT_BITS"))))
}
