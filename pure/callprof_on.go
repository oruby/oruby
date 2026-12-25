//go:build pure_callprof

// Per-method send counter for finding a program's hot Ruby methods
// (build with -tags pure_callprof; without it callprof_off.go compiles the
// counting out).
// Port of: (none; oruby profiling aid)

package pure

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const callProfEnabled = true

type callProfKey struct {
	cls     *RClass
	mid     MrbSym
	missing bool  // a send that found no method (prepareMissing)
	tag     uint8 // callProfKw / callProfOptHash: an argument-shape record, not a send
}

// Argument-shape records (callProfShape), reported apart from the sends.
const (
	callProfKw      uint8 = 1 + iota // keywords passed as a Hash
	callProfOptHash                  // last positional argument is a Hash
	// literal k: v pairs for a compiled callee that become a Hash:
	callProfVMPairs  // from bytecode, though the callee takes pairs
	callProfKwRest   // from compiled code, for a callee with **rest
	callProfVMKwRest // from bytecode, for a callee with **rest
)

// callProfVMKw records a bytecode call of mid with literal k: v pairs.
func (mrb *MrbState) callProfVMKw(cls *RClass, mid MrbSym) {
	m, _ := mrb.FindMethod(cls, mid)
	switch {
	case m.aot == nil:
	case m.aot.keywordPairs:
		mrb.callProfShape(cls, mid, callProfVMPairs)
	case strings.Contains(m.aot.params, "keyrest"):
		mrb.callProfShape(cls, mid, callProfVMKwRest)
	}
}

// callProfArgs records the argument shape of a call of mid on recv: kw
// (the last argument is the keyword Hash) or a Hash as last positional one.
func (mrb *MrbState) callProfArgs(recv Value, mid MrbSym, args []Value, kw bool) {
	if kw {
		mrb.callProfShape(mrb.ClassOf(recv), mid, callProfKw)
	} else if len(args) > 0 && args[len(args)-1].Type() == MrbTTHash {
		mrb.callProfShape(mrb.ClassOf(recv), mid, callProfOptHash)
	}
}

// callProfShape records one call of mid on cls with argument shape tag.
func (mrb *MrbState) callProfShape(cls *RClass, mid MrbSym, tag uint8) {
	mrb.callProfAdd(callProfKey{cls: cls, mid: mid, tag: tag})
}

type callProfEntry struct {
	mrb *MrbState
	n   uint64
}

var (
	callProfMu  sync.Mutex
	callProfTab = map[callProfKey]*callProfEntry{}
)

// callProfCount records one send of mid to an instance of cls.
func (mrb *MrbState) callProfCount(cls *RClass, mid MrbSym) {
	mrb.callProfAdd(callProfKey{cls: cls, mid: mid})
	mrb.callShapeTick()
}

// callProfMissing records one send of mid that found no method on cls.
func (mrb *MrbState) callProfMissing(cls *RClass, mid MrbSym) {
	mrb.callProfAdd(callProfKey{cls: cls, mid: mid, missing: true})
}

func (mrb *MrbState) callProfAdd(k callProfKey) {
	callProfMu.Lock()
	e := callProfTab[k]
	if e == nil {
		e = &callProfEntry{mrb: mrb}
		callProfTab[k] = e
	}
	e.n++
	callProfMu.Unlock()
}

var callProfNotes = map[string]uint64{}

// callProfNote counts one event by name (printed by CallProfileDump).
func callProfNote(name string) {
	callProfMu.Lock()
	callProfNotes[name]++
	callProfMu.Unlock()
}

// callProfEnvPop classifies an env whose frame returns: one with a lazy
// block that did not escape could have been reused.
func callProfEnvPop(e *REnv) {
	switch {
	case e.pe == nil:
		callProfNote("env pop: no lazy block")
	case e.flags&envEscaped != 0 || e.pe.p.flags&procEscaped != 0:
		callProfNote("env pop: lazy block, escaped")
	default:
		callProfNote("env pop: lazy block, recyclable")
	}
}

// CallProfileReset clears the send counts.
func CallProfileReset() {
	callProfMu.Lock()
	callProfTab = map[callProfKey]*callProfEntry{}
	callProfNotes = map[string]uint64{}
	callProfMu.Unlock()
}

// CallProfileDump writes the top sends as "count  Class#method", with
// counts divided by div (e.g. the number of requests); every MrbState's
// classes of the same name are merged.
func CallProfileDump(w io.Writer, top int, div uint64) {
	if div == 0 {
		div = 1
	}
	// naming a singleton class runs #inspect, which sends: snapshot the
	// table and stop counting first
	callProfMu.Lock()
	tab := callProfTab
	callProfTab = map[callProfKey]*callProfEntry{}
	notes := callProfNotes
	callProfNotes = map[string]uint64{}
	callProfMu.Unlock()
	noteNames := make([]string, 0, len(notes))
	for k := range notes {
		noteNames = append(noteNames, k)
	}
	sort.Strings(noteNames)
	for _, k := range noteNames {
		fmt.Fprintf(w, "%8.2f  [%s]\n", float64(notes[k])/float64(div), k)
	}
	agg := map[string]uint64{}
	kinds := map[string]uint64{}
	shapes := [3]map[string]uint64{nil, {}, {}}
	var shapeTotal [3]uint64
	var total uint64
	for k, e := range tab {
		name := callProfClassName(e.mrb, k.cls) + "#" + e.mrb.Name(k.mid)
		if k.tag != 0 {
			shapes[k.tag][name] += e.n
			shapeTotal[k.tag] += e.n
			continue
		}
		if k.missing {
			name = "MISSING " + name
		} else if m, _ := e.mrb.FindMethod(k.cls, k.mid); m.Defined() {
			// how the method runs now: bytecode, compiled, or Go
			switch {
			case m.aot != nil:
				name = "[aot] " + name
			case m.Proc != nil && m.Proc.irep != nil:
				name = "[vm]  " + name
			default:
				name = "[go]  " + name
			}
		}
		kinds[name[:5]] += e.n
		agg[name] += e.n
		total += e.n
	}
	type row struct {
		name string
		n    uint64
	}
	rows := make([]row, 0, len(agg))
	for n, c := range agg {
		rows = append(rows, row{n, c})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
	fmt.Fprintf(w, "sends: %.1f per unit, %d distinct\n", float64(total)/float64(div), len(rows))
	for _, k := range []string{"[vm] ", "[aot]", "[go] "} {
		fmt.Fprintf(w, "  %s %.1f per unit\n", k, float64(kinds[k])/float64(div))
	}
	for i, r := range rows {
		if i >= top {
			break
		}
		fmt.Fprintf(w, "%8.2f  %s\n", float64(r.n)/float64(div), r.name)
	}
	for tag, title := range []string{"", "calls with keywords as a Hash", "calls with a Hash as last positional argument"} {
		if tag == 0 {
			continue
		}
		rows = rows[:0]
		for n, c := range shapes[tag] {
			rows = append(rows, row{n, c})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
		fmt.Fprintf(w, "%s: %.1f per unit, %d distinct\n", title, float64(shapeTotal[tag])/float64(div), len(rows))
		for i, r := range rows {
			if i >= 60 {
				break
			}
			fmt.Fprintf(w, "%8.2f  %s\n", float64(r.n)/float64(div), r.name)
		}
	}
}

// callProfClassName names a profiled receiver class; a class that can no
// longer be inspected (an anonymous one mid-teardown) gets a placeholder
// instead of failing the whole report.
func callProfClassName(mrb *MrbState, c *RClass) (name string) {
	defer func() {
		if recover() != nil {
			name = fmt.Sprintf("<class %p>", c)
		}
	}()
	return callProfSafeName(mrb, c)
}

// callProfSafeName names c without running Ruby: the table holds classes
// whose objects may have been collected since, so a singleton class is named
// by its attached class or module, or by its object's class.
func callProfSafeName(mrb *MrbState, c *RClass) string {
	switch {
	case c == nil:
		return ""
	case c.tt == MrbTTIClass:
		return callProfSafeName(mrb, c.Class())
	case c.tt == MrbTTSClass:
		if a := c.attached; a.Type() == MrbTTClass || a.Type() == MrbTTModule || a.Type() == MrbTTSClass {
			return "#<Class:" + callProfSafeName(mrb, (*RClass)(unsafePointer(a.basic()))) + ">"
		}
		return "#<Class:#<" + callProfSafeName(mrb, realClass(c)) + ">>"
	}
	return mrb.ClassName(c)
}

// CallProfileNotesDump writes and clears the event notes only (escapes,
// env pops), counts divided by div, and clears the send counts unnamed:
// naming a class of a collected object is not safe here.
func CallProfileNotesDump(w io.Writer, div uint64) {
	if div == 0 {
		div = 1
	}
	callProfMu.Lock()
	notes := callProfNotes
	callProfNotes = map[string]uint64{}
	callProfTab = map[callProfKey]*callProfEntry{}
	callProfMu.Unlock()
	type row struct {
		k string
		n uint64
	}
	rows := make([]row, 0, len(notes))
	for k, n := range notes {
		rows = append(rows, row{k, n})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
	for _, r := range rows {
		fmt.Fprintf(w, "%8.2f  [%s]\n", float64(r.n)/float64(div), r.k)
	}
}

// Call-shape census (diagnostic): ORUBY_CALLSHAPE=<file> rewrites <file>
// every 2,000,000 counted sends with the cumulative sends by what they
// resolve to, one TSV row each: count, kind, receiver class, owner#method,
// source file:line (compiled and bytecode methods).
var (
	callShapeOut   = os.Getenv("ORUBY_CALLSHAPE")
	callShapeTotal uint64
)

func (mrb *MrbState) callShapeTick() {
	callShapeTotal++
	if callShapeOut == "" || callShapeTotal%2000000 != 0 {
		return
	}
	callProfMu.Lock()
	type snap struct {
		k callProfKey
		e *callProfEntry
		n uint64
	}
	rows := make([]snap, 0, len(callProfTab))
	for k, e := range callProfTab {
		if e.mrb == mrb {
			rows = append(rows, snap{k, e, e.n})
		}
	}
	notes := make(map[string]uint64, len(callProfNotes))
	for k, n := range callProfNotes {
		notes[k] = n
	}
	callProfMu.Unlock()
	f, err := os.Create(callShapeOut + ".tmp")
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	fmt.Fprintf(w, "#total\t%d\n", callShapeTotal)
	for k, n := range notes {
		fmt.Fprintf(w, "%d\tnote\t-\t%s\t\n", n, k)
	}
	for _, r := range rows {
		if r.k.tag != 0 {
			tag := [...]string{callProfKw: "kwhash", callProfOptHash: "opthash", callProfVMPairs: "vmpairs",
				callProfKwRest: "kwrest", callProfVMKwRest: "vmkwrest"}[r.k.tag]
			where := ""
			m, o := mrb.FindMethod(r.k.cls, r.k.mid)
			if m.aot != nil {
				where = fmt.Sprintf("%s:%d", m.aot.file, m.aot.line)
			}
			fmt.Fprintf(w, "%d\t%s\t%s\t%s#%s\t%s\n", r.n, tag, callProfSafeName(mrb, r.k.cls), callProfSafeName(mrb, o), mrb.Name(r.k.mid), where)
			continue
		}
		kind, where := "missing", ""
		owner := ""
		if !r.k.missing {
			m, o := mrb.FindMethod(r.k.cls, r.k.mid)
			owner = callProfSafeName(mrb, o)
			switch {
			case !m.Defined():
				kind = "undefined"
			case m.special == methodAttrReader:
				kind = "attr_reader"
			case m.special == methodAttrWriter:
				kind = "attr_writer"
			case m.aot != nil:
				kind = "aot"
				if m.aot.body != AotBodyNone {
					kind = "aot_trivial"
				}
				where = fmt.Sprintf("%s:%d", m.aot.file, m.aot.line)
			case m.Proc != nil && m.Proc.aot != nil:
				kind = "aot_proc" // define_method with a compiled block
			case m.Proc != nil && m.Proc.irep != nil:
				kind = "vm"
				where = fmt.Sprintf("%s:%d", m.Proc.irep.FirstFilename(), m.Proc.irep.Line(0))
			case m.special != methodPlain:
				kind = "go_special"
			default:
				kind = "go"
			}
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s#%s\t%s\n", r.n, kind, callProfSafeName(mrb, r.k.cls), owner, mrb.Name(r.k.mid), where)
	}
	w.Flush()
	f.Close()
	os.Rename(callShapeOut+".tmp", callShapeOut)
}

// callProfCaller names the first Go functions above the escape helpers
// (escapeAotEnv/escapeProc/escapeValue...), for an escape census row.
func callProfCaller() string {
	var pcs [16]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	var out []string
	for {
		f, more := frames.Next()
		name := f.Function[strings.LastIndex(f.Function, "/")+1:]
		name = strings.TrimPrefix(name, "pure.")
		if !strings.Contains(name, "escape") && !strings.Contains(name, "Escape") {
			out = append(out, name)
			if len(out) == 4 {
				break
			}
		}
		if !more {
			break
		}
	}
	return strings.Join(out, " < ")
}
