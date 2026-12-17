#!/usr/bin/env python3
"""Generate a temporary overlay profiling Go-originated generic calls.

Extends the request-scoped send profile with attribution of every call that
reaches pure's generic dispatch (pure.callFoundMethodKw) by:

  - the Go function that issued it (the nearest frame above the Funcall /
    callFoundMethod helpers; VM fallbacks attribute to the VM loop),
  - the resolved target (kind [go]/[vm]/[aot], owner#name),
  - the argument shape (argc, per-argument type letters, keyword/block flags),
  - how many were eligible for the frameless Go call path at record time.

Build the Ibis project with -tags 'oruby_pure pure_callprof' and the printed
go build -overlay argument. Warm the server, then send X-Ibis-Profile: 1 on
one request; both reports go to stderr. Use a single Rack worker. The
instrumentation costs a runtime.Callers walk per generic call, so it is not a
latency benchmark.

The profiler implementation is appended to the replaced pure/callprof_on.go /
pure/callprof_off.go (same build tags) because this Go version's build overlay
only applies Replace reliably.
"""

import json
import pathlib
import sys

if len(sys.argv) != 2:
    raise SystemExit("usage: caller_profile_overlay.py OUTPUT_DIRECTORY")

root = pathlib.Path(__file__).resolve().parents[2]
output = pathlib.Path(sys.argv[1]).resolve()
output.mkdir(parents=True, exist_ok=True)

# --- 1. hook in pure/funcall.go ------------------------------------------------

funcall = root / "pure/funcall.go"
source = funcall.read_text()
signature = "func (mrb *MrbState) callFoundMethodKw(self Value, mid MrbSym, m Method, owner *RClass, args []Value, kw Value, blk *RProc) (Value, error) {"
hook = signature + """
\tif callerProfEnabled {
\t\tmrb.callerProfNote(self, mid, m, owner, args, kw, blk)
\t}"""
if source.count(signature) != 1:
    raise SystemExit("pure/funcall.go changed; update the caller profile overlay")
source = source.replace(signature, hook)
funcall_gen = output / "funcall-callerprof.go"
funcall_gen.write_text(source)

# --- 2. profiler implementation (appended to the callprof on/off variants) -----

ON_CODE = '''
// Caller attribution for Go-originated generic calls. Records, for every call
// entering callFoundMethodKw, the issuing Go function, the receiver class, the
// method symbol, and the argument shape.

const callerProfEnabled = true

type callerProfKey struct {
\tcaller string
\tcls    *RClass
\tmid    MrbSym
\tshape  string
}

type callerProfEntry struct {
\tmrb  *MrbState
\tn    uint64
\telig uint64
}

var (
\tcallerProfMu        sync.Mutex
\tcallerProfTab       = map[callerProfKey]*callerProfEntry{}
\tcallerProfByCaller  = map[string]uint64{}
\tcallerProfByTarget  = map[string]uint64{}
\tcallerProfTotal     uint64
\tcallerProfEligTotal uint64
)

// callerProfCaller names the Go function above the dispatch helpers. VM
// fallbacks attribute to the VM loop frame.
func callerProfCaller() string {
\tvar pc [32]uintptr
\tn := runtime.Callers(2, pc[:])
\tframes := runtime.CallersFrames(pc[:n])
\tfor {
\t\tf, more := frames.Next()
\t\tname := f.Function
\t\tif name != "" && !strings.Contains(name, "callFoundMethod") &&
\t\t\t!strings.Contains(name, "Funcall") && !strings.Contains(name, "callerProf") {
\t\t\treturn strings.TrimPrefix(name, "github.com/oruby/oruby/")
\t\t}
\t\tif !more {
\t\t\treturn "unknown"
\t\t}
\t}
}

func callerProfType(v Value) byte {
\tif v.p == nil && v.n == 0 {
\t\treturn 'n'
\t}
\tswitch v.Type() {
\tcase MrbTTFalse:
\t\treturn 'F'
\tcase MrbTTTrue:
\t\treturn 'T'
\tcase MrbTTSymbol:
\t\treturn 'S'
\tcase MrbTTFloat:
\t\treturn 'f'
\tcase MrbTTInteger:
\t\treturn 'i'
\tcase MrbTTClass:
\t\treturn 'C'
\tcase MrbTTModule, MrbTTSClass, MrbTTIClass:
\t\treturn 'M'
\tcase MrbTTHash:
\t\treturn 'H'
\tcase MrbTTProc:
\t\treturn 'P'
\tcase MrbTTArray:
\t\treturn 'A'
\tcase MrbTTString:
\t\treturn 's'
\tcase MrbTTRange:
\t\treturn 'R'
\tcase MrbTTException:
\t\treturn 'E'
\tcase MrbTTUndef:
\t\treturn 'n'
\tdefault:
\t\treturn 'o'
\t}
}

// callerProfNote records one generic call (hook at the top of
// callFoundMethodKw).
func (mrb *MrbState) callerProfNote(self Value, mid MrbSym, m Method, owner *RClass, args []Value, kw Value, blk *RProc) {
\thasKw := kw.Type() == MrbTTHash && kw.hash().size() > 0
\tvar sb strings.Builder
\tsb.WriteString(strconv.Itoa(len(args)))
\tsb.WriteByte(':')
\tfor _, a := range args {
\t\tsb.WriteByte(callerProfType(a))
\t}
\tif hasKw {
\t\tsb.WriteByte('k')
\t}
\tif blk != nil {
\t\tsb.WriteByte('b')
\t}
\tshape := sb.String()
\telig := m.Defined() && m.frameless() && blk == nil && !hasKw && aspecFits(m.Aspec, len(args))
\tcaller := callerProfCaller()
\tcallerProfMu.Lock()
\tk := callerProfKey{caller: caller, cls: mrb.ClassOf(self), mid: mid, shape: shape}
\te := callerProfTab[k]
\tif e == nil {
\t\te = &callerProfEntry{mrb: mrb}
\t\tcallerProfTab[k] = e
\t}
\te.n++
\tif elig {
\t\te.elig++
\t\tcallerProfEligTotal++
\t}
\tcallerProfByCaller[caller]++
\tcallerProfTotal++
\tcallerProfMu.Unlock()
}

// CallerProfileReset clears the caller profile.
func CallerProfileReset() {
\tcallerProfMu.Lock()
\tcallerProfTab = map[callerProfKey]*callerProfEntry{}
\tcallerProfByCaller = map[string]uint64{}
\tcallerProfByTarget = map[string]uint64{}
\tcallerProfTotal = 0
\tcallerProfEligTotal = 0
\tcallerProfMu.Unlock()
}

// CallerProfileDump writes per caller x target x shape rows, then totals by
// caller and by target. Counts are divided by div (e.g. request count).
func CallerProfileDump(w io.Writer, top int, div uint64) {
\tif div == 0 {
\t\tdiv = 1
\t}
\tcallerProfMu.Lock()
\ttab := callerProfTab
\tbyCaller := callerProfByCaller
\ttotal, eligTotal := callerProfTotal, callerProfEligTotal
\tcallerProfTab = map[callerProfKey]*callerProfEntry{}
\tcallerProfByCaller = map[string]uint64{}
\tcallerProfByTarget = map[string]uint64{}
\tcallerProfTotal, callerProfEligTotal = 0, 0
\tcallerProfMu.Unlock()

\tbyTarget := map[string]uint64{}
\ttype row struct {
\t\tcaller, target, shape string
\t\tn, elig               uint64
\t}
\trows := make([]row, 0, len(tab))
\tfor k, e := range tab {
\t\tname := e.mrb.ClassName(k.cls) + "#" + e.mrb.Name(k.mid)
\t\tkind := "[?]"
\t\tif m, _ := e.mrb.FindMethod(k.cls, k.mid); m.Defined() {
\t\t\tswitch {
\t\t\tcase m.aot != nil:
\t\t\t\tkind = "[aot]"
\t\t\tcase m.Proc != nil && m.Proc.irep != nil:
\t\t\t\tkind = "[vm] "
\t\t\tdefault:
\t\t\t\tkind = "[go] "
\t\t\t}
\t\t} else {
\t\t\tkind = "[mis]"
\t\t}
\t\ttarget := kind + " " + name
\t\tbyTarget[target] += e.n
\t\trows = append(rows, row{k.caller, target, k.shape, e.n, e.elig})
\t}
\tsort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })

\tfmtF := func(n uint64) string { return strconv.FormatFloat(float64(n)/float64(div), 'f', 2, 64) }
\tio.WriteString(w, "generic calls: "+fmtF(total)+" per unit, eligible for the frameless Go path: "+fmtF(eligTotal)+"\\n")
\tio.WriteString(w, "top caller x target x shape:\\n")
\tfor i, r := range rows {
\t\tif i >= top {
\t\t\tbreak
\t\t}
\t\tio.WriteString(w, fmtF(r.n)+"\\t"+fmtF(r.elig)+"\\t"+r.caller+"\\t"+r.target+"\\t"+r.shape+"\\n")
\t}
\ttype cv struct {
\t\tname string
\t\tn    uint64
\t}
\tcs := make([]cv, 0, len(byCaller))
\tfor name, n := range byCaller {
\t\tcs = append(cs, cv{name, n})
\t}
\tsort.Slice(cs, func(i, j int) bool { return cs[i].n > cs[j].n })
\tio.WriteString(w, "totals by Go caller:\\n")
\tfor i, c := range cs {
\t\tif i >= top {
\t\t\tbreak
\t\t}
\t\tio.WriteString(w, fmtF(c.n)+"\\t"+c.name+"\\n")
\t}
\tts := make([]cv, 0, len(byTarget))
\tfor name, n := range byTarget {
\t\tts = append(ts, cv{name, n})
\t}
\tsort.Slice(ts, func(i, j int) bool { return ts[i].n > ts[j].n })
\tio.WriteString(w, "totals by resolved target:\\n")
\tfor i, t := range ts {
\t\tif i >= top {
\t\t\tbreak
\t\t}
\t\tio.WriteString(w, fmtF(t.n)+"\\t"+t.name+"\\n")
\t}
}
'''

OFF_CODE = '''
const callerProfEnabled = false

func (mrb *MrbState) callerProfNote(self Value, mid MrbSym, m Method, owner *RClass, args []Value, kw Value, blk *RProc) {}

// CallerProfileReset clears the caller profile (no-op without pure_callprof).
func CallerProfileReset() {}

// CallerProfileDump writes the caller profile (no-op without pure_callprof).
func CallerProfileDump(_ io.Writer, _ int, _ uint64) {}
'''

on = root / "pure/callprof_on.go"
on_text = on.read_text()
if "callerProfNote" in on_text:
    raise SystemExit("pure/callprof_on.go already contains caller profiling")
# merge the extra imports the caller profiler needs into the import block
for imp in ["runtime", "strconv", "strings"]:
    if '\t"' + imp + '"\n' not in on_text:
        marker = '\t"sync"\n'
        if marker not in on_text:
            raise SystemExit("unexpected import block in pure/callprof_on.go")
        on_text = on_text.replace(marker, marker + '\t"' + imp + '"\n', 1)
(output / "callprof_on-callerprof.go").write_text(on_text + ON_CODE)

off = root / "pure/callprof_off.go"
off_text = off.read_text()
if "callerProfNote" in off_text:
    raise SystemExit("pure/callprof_off.go already contains caller profiling")
(output / "callprof_off-callerprof.go").write_text(off_text + OFF_CODE)

# --- 3. wire both dumps into gem/rack/rack.go ----------------------------------

rack = root / "gem/rack/rack.go"
source = rack.read_text()
old_import = '"github.com/oruby/oruby/rt"'
new_import = old_import + '\n pureprofile "github.com/oruby/oruby/pure"'
signature = "func dispatchRack(mrb *rt.MrbState, app rt.Value, keys *rackEnvKeys, r *http.Request, body []byte, timing *DispatchTimings) rackResponse {"
replacement = """var ibisProfiledOnce bool
""" + signature + """
 if !ibisProfiledOnce && r.Header.Get("X-Ibis-Profile") == "1" {
  ibisProfiledOnce = true
  pureprofile.CallProfileReset()
  pureprofile.CallerProfileReset()
  defer pureprofile.CallProfileDump(os.Stderr, 200, 1)
  defer pureprofile.CallerProfileDump(os.Stderr, 200, 1)
 }
"""
if source.count(old_import) != 1 or source.count(signature) != 1:
    raise SystemExit("gem/rack/rack.go changed; update the caller profile overlay")
source = source.replace(old_import, new_import).replace(signature, replacement)
rack_gen = output / "rack-callerprof.go"
rack_gen.write_text(source)

overlay = output / "caller-profile-overlay.json"
overlay.write_text(json.dumps({
    "Replace": {str(funcall): str(funcall_gen),
                str(rack): str(rack_gen),
                str(on): str(output / "callprof_on-callerprof.go"),
                str(off): str(output / "callprof_off-callerprof.go")},
}) + "\n")
print(overlay)
