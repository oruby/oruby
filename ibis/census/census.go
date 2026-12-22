// Package census is Ibis's static census: a build-time pass over a booted
// Rails application's bytecode and captured state that counts, per Rails
// idiom, the call sites whose work Ibis could prepare at build time.
//
// It runs no request and changes nothing. Input comes from
// ibis/snapshot/census.rb (app methods, compiled templates, scope bodies,
// route helpers, models, instrumentation listeners). Each call site is
// classified as:
//
//   - static: everything the shortcut needs is in the bytecode and the
//     captured state (a literal query shape on a known model, a named route
//     helper, a literal I18n key, a literal partial name);
//   - per-class: preparable once per receiver class, chosen at run time by a
//     class guard (render @record, link_to name, record);
//   - root-dynamic: the query's shape is literal but its receiver (and so the
//     model) is not known statically;
//   - dynamic: the shape itself is computed at run time (a condition hash
//     from params, an interpolated SQL string, a splat).
//
// The analysis is an estimate, not a code generator: it follows registers
// within straight-line code and keeps a local across branches only when the
// local is assigned once.
package census

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/oruby/oruby/pure"
)

// Input mirrors the JSON census.rb writes.
type Input struct {
	Version      int               `json:"version"`
	Root         string            `json:"root"`
	RailsVersion string            `json:"rails_version"`
	LogLevel     *int              `json:"log_level"`
	Methods      []Method          `json:"methods"`
	Bodies       map[string]string `json:"bodies"`
	Models       []Model           `json:"models"`
	RouteHelpers []string          `json:"route_helpers"`
	Events       []Event           `json:"events"`
	ModulesSeen  int               `json:"modules_seen"`
	Templates    int               `json:"templates"`
	Errors       map[string]int    `json:"errors"`
}

// Method is one method body: an app method, a compiled template or a scope.
type Method struct {
	Kind      string `json:"kind"` // method, template, scope
	Owner     string `json:"owner"`
	Name      string `json:"name"`
	Singleton bool   `json:"singleton"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Body      string `json:"body"`
}

// Model is an ActiveRecord model with its associations and named scopes.
type Model struct {
	Name         string        `json:"name"`
	Table        string        `json:"table"`
	Associations []Association `json:"associations"`
	Scopes       []string      `json:"scopes"`
}

// Association is one reflection.
type Association struct {
	Name      string `json:"name"`
	Macro     string `json:"macro"`
	ClassName string `json:"class_name"`
}

// Event is an instrumentation event Rails emits per request, with whether
// anything listens to it in the booted app.
type Event struct {
	Name      string `json:"name"`
	Listening bool   `json:"listening"`
	Listeners *int   `json:"listeners"`
}

// Site statuses.
const (
	Static      = "static"
	PerClass    = "per-class"
	RootDynamic = "root-dynamic"
	Dynamic     = "dynamic"
)

// Idioms.
const (
	IdQuery  = "query: relation chain"
	IdAssoc  = "query: association read"
	IdURL    = "url: named route helper"
	IdURLObj = "url: polymorphic, url_for, redirect_to"
	IdI18n   = "i18n: translate, localize, human names"
	IdRender = "render: template, partial"
	IdTag    = "tag and form helpers"
)

// Idioms lists the idioms in report order.
var Idioms = []string{IdQuery, IdAssoc, IdURL, IdURLObj, IdI18n, IdRender, IdTag}

// Report is the census result.
type Report struct {
	RailsVersion string           `json:"rails_version"`
	Inputs       InputSummary     `json:"inputs"`
	Idioms       []IdiomSummary   `json:"idioms"`
	Events       []Event          `json:"events"`
	LogLevel     *int             `json:"log_level"`
	Methods      []MethodReport   `json:"methods"`
	Samples      map[string][]Hit `json:"samples"`
}

// InputSummary says what the census saw.
type InputSummary struct {
	Methods      int            `json:"methods"`
	Templates    int            `json:"templates"`
	Scopes       int            `json:"scopes"`
	Models       int            `json:"models"`
	RouteHelpers int            `json:"route_helpers"`
	ModulesSeen  int            `json:"modules_seen"`
	Sites        int            `json:"call_sites"`
	Unreadable   int            `json:"unreadable_bodies"`
	Errors       map[string]int `json:"capture_errors,omitempty"`
}

// Counts are the sites of one idiom by status.
type Counts struct {
	Static      int `json:"static"`
	PerClass    int `json:"per_class"`
	RootDynamic int `json:"root_dynamic"`
	Dynamic     int `json:"dynamic"`
}

func (c *Counts) add(status string) {
	switch status {
	case Static:
		c.Static++
	case PerClass:
		c.PerClass++
	case RootDynamic:
		c.RootDynamic++
	default:
		c.Dynamic++
	}
}

// Total is the number of sites.
func (c Counts) Total() int { return c.Static + c.PerClass + c.RootDynamic + c.Dynamic }

// IdiomSummary is one idiom over the whole app.
type IdiomSummary struct {
	Idiom   string         `json:"idiom"`
	Counts  Counts         `json:"counts"`
	Reasons map[string]int `json:"dynamic_reasons,omitempty"`
}

// MethodReport is the census of one method body, for joining with profiles
// (whose frames name file and method).
type MethodReport struct {
	Kind   string            `json:"kind"`
	File   string            `json:"file"`
	Owner  string            `json:"owner"`
	Name   string            `json:"name"`
	Idioms map[string]Counts `json:"idioms"`
}

// Hit is one classified site, kept as a sample.
type Hit struct {
	Where  string `json:"where"`
	Call   string `json:"call"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// ReadInput reads census.rb's JSON.
func ReadInput(path string) (*Input, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var in Input
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, fmt.Errorf("census input %s: %w", path, err)
	}
	return &in, nil
}

// Run analyzes the input.
func Run(in *Input) *Report {
	a := newAnalyzer(in)
	for i := range in.Methods {
		a.extract(i)
	}
	return a.classify()
}

// --- extraction: abstract values per register ---

type kind uint8

const (
	vUnknown kind = iota
	vSelf
	vLit
	vConst
	vIvar
	vLocal
	vSend
	vHash
	vArray
	vProc
	vDstr // interpolated string
)

type val struct {
	k        kind
	s        string // literal text, constant path, ivar or local name
	site     int    // vSend: the site that produced it
	litKeys  bool   // vHash: every key is a literal
	allLit   bool   // vHash, vArray: every key and value is literal
	firstLit bool   // vArray: the first element is a literal string
	keys     []string
	vals     []val // vHash: values, parallel to keys when litKeys
}

func (v val) lit() bool {
	return v.k == vLit || ((v.k == vHash || v.k == vArray) && v.allLit)
}

type site struct {
	method   int
	line     int
	name     string
	self     bool // SSEND: implicit receiver
	recv     val
	args     []val
	kw       val
	hasKw    bool
	splat    bool
	block    val
	hasBlock bool
	inBlock  bool
}

type interner struct {
	ids   map[string]pure.MrbSym
	names []string
}

func (n *interner) Intern(s string) pure.MrbSym {
	if id, ok := n.ids[s]; ok {
		return id
	}
	n.names = append(n.names, s)
	id := pure.MrbSym(len(n.names))
	n.ids[s] = id
	return id
}

func (n *interner) Name(sym pure.MrbSym) string {
	if sym == 0 || int(sym) > len(n.names) {
		return ""
	}
	return n.names[sym-1]
}

type analyzer struct {
	in         *Input
	syms       *interner
	sites      []site
	unreadable int
	returns    map[int][]int // method -> sites whose value its top level returns
	assigns    map[int][]val // reassigned local (walk<<16|reg) -> values assigned to it
	localRoots map[int]rootInfo
	ivars      map[string][]val // instance variable -> values the app assigns to it
	ivarRoots  map[string]rootInfo
	walks      int
	byName     map[string][]int // app method name -> methods
	models     map[string]*Model
	assocs     map[string]string // association name -> target class (last wins)
	scopes     map[string]bool
	helpers    map[string]bool
}

func newAnalyzer(in *Input) *analyzer {
	a := &analyzer{in: in, syms: &interner{ids: map[string]pure.MrbSym{}},
		models: map[string]*Model{}, assocs: map[string]string{}, scopes: map[string]bool{}, helpers: map[string]bool{},
		returns: map[int][]int{}, byName: map[string][]int{}, assigns: map[int][]val{}, localRoots: map[int]rootInfo{},
		ivars: map[string][]val{}, ivarRoots: map[string]rootInfo{}}
	for i, m := range in.Methods {
		if m.Kind == "method" {
			a.byName[m.Name] = append(a.byName[m.Name], i)
		}
	}
	for i := range in.Models {
		m := &in.Models[i]
		a.models[m.Name] = m
		for _, as := range m.Associations {
			a.assocs[as.Name] = as.ClassName
		}
		for _, s := range m.Scopes {
			a.scopes[s] = true
		}
	}
	for _, h := range in.RouteHelpers {
		a.helpers[h] = true
	}
	return a
}

func (a *analyzer) extract(mi int) {
	m := &a.in.Methods[mi]
	raw, err := base64.StdEncoding.DecodeString(a.in.Bodies[m.Body])
	if err != nil {
		a.unreadable++
		return
	}
	bin, err := pure.ReadIrep(a.syms, raw)
	if err != nil || bin.Irep == nil {
		a.unreadable++
		return
	}
	a.walk(bin.Irep, mi, false, true)
}

// enterParams is the number of argument registers ENTER fills
// (24-bit aspec: m1:5 o:5 r:1 m2:5 k:5 kd:1 b:1).
func enterParams(aspec uint32) int {
	m1 := int(aspec>>18) & 0x1f
	o := int(aspec>>13) & 0x1f
	r := int(aspec>>12) & 1
	m2 := int(aspec>>7) & 0x1f
	k := int(aspec>>2) & 0x1f
	kd := int(aspec>>1) & 1
	b := int(aspec) & 1
	return m1 + o + r + m2 + k + kd + b
}

// noDest lists the opcodes that do not write R[a].
var noDest = map[pure.Opcode]bool{
	pure.OpNOP: true, pure.OpSETGV: true, pure.OpSETSV: true, pure.OpSETIV: true, pure.OpSETCV: true,
	pure.OpSETCONST: true, pure.OpSETMCNST: true, pure.OpSETUPVAR: true, pure.OpSETIDX: true,
	pure.OpJMP: true, pure.OpJMPIF: true, pure.OpJMPNOT: true, pure.OpJMPNIL: true, pure.OpJMPUW: true,
	pure.OpRAISEIF: true, pure.OpMATCHERR: true, pure.OpCALL: true, pure.OpENTER: true, pure.OpKEYEND: true,
	pure.OpRETURN: true, pure.OpRETURN_BLK: true, pure.OpRETSELF: true, pure.OpRETNIL: true,
	pure.OpRETTRUE: true, pure.OpRETFALSE: true, pure.OpBREAK: true, pure.OpASET: true, pure.OpALIAS: true,
	pure.OpUNDEF: true, pure.OpDEBUG: true, pure.OpERR: true, pure.OpSTOP: true, pure.OpRESCUE: true,
	pure.OpEXT1: true, pure.OpEXT2: true, pure.OpEXT3: true,
}

func (a *analyzer) walk(ir *pure.Irep, mi int, inBlock, top bool) {
	var insns []pure.Insn
	// resets are loop heads and rescue targets: registers there are not
	// followed. Other join points merge the states of their edges.
	resets := map[int]bool{}
	for pc := 0; pc < len(ir.Iseq); {
		in := pure.Decode(ir.Iseq, pc)
		if in.Invalid {
			break
		}
		insns = append(insns, in)
		if t, ok := jumpTarget(in); ok && t <= in.Addr {
			resets[t] = true
		}
		pc = in.Next
	}
	for _, c := range ir.Catch {
		resets[int(c.Target)] = true
	}
	incoming := map[int][]val{}
	reachable := true
	nlocals := int(ir.Nlocals)
	n := int(ir.Nregs) + 1
	if n < nlocals+1 {
		n = nlocals + 1
	}
	regs := make([]val, n)
	writes := make([]int, n)
	for _, in := range insns {
		if in.Op == pure.OpENTER {
			for r := 1; r <= enterParams(in.A) && r < n; r++ {
				writes[r]++
			}
		} else if !noDest[in.Op] && int(in.A) < n {
			writes[in.A]++
		}
	}
	a.walks++
	wid := a.walks
	local := func(r int) val {
		name := ""
		if r-1 < len(ir.Lv) && r >= 1 {
			name = a.syms.Name(ir.Lv[r-1])
		}
		key := 0
		if r < nlocals && writes[r] > 1 {
			key = wid<<16 | r
		}
		return val{k: vLocal, s: name, site: key}
	}
	for r := 1; r < nlocals && r < n; r++ {
		regs[r] = local(r)
	}
	regs[0] = val{k: vSelf}
	get := func(r int) val {
		if r < 0 || r >= len(regs) {
			return val{}
		}
		return regs[r]
	}
	set := func(r int, v val) {
		if r >= 0 && r < len(regs) {
			regs[r] = v
		}
	}
	sym := func(b uint16) string {
		if int(b) < len(ir.Syms) {
			return a.syms.Name(ir.Syms[b])
		}
		return ""
	}
	hashOf := func(base, pairs int) val {
		h := val{k: vHash, litKeys: true, allLit: true}
		for i := 0; i < pairs; i++ {
			k, v := get(base+2*i), get(base+2*i+1)
			if k.k != vLit {
				h.litKeys, h.allLit = false, false
				continue
			}
			h.keys = append(h.keys, k.s)
			h.vals = append(h.vals, v)
			if !v.lit() {
				h.allLit = false
			}
		}
		return h
	}
	arrayOf := func(base, count int) val {
		v := val{k: vArray, allLit: true}
		for i := 0; i < count; i++ {
			e := get(base + i)
			if i == 0 && e.k == vLit {
				v.firstLit = true
			}
			if !e.lit() {
				v.allLit = false
			}
		}
		return v
	}
	for _, in := range insns {
		if st, ok := incoming[in.Addr]; ok {
			if reachable {
				for r := range regs {
					regs[r] = merge(regs[r], st[r])
					if regs[r].k == vUnknown && r >= 1 && r < nlocals && writes[r] > 1 {
						regs[r] = local(r) // a reassigned local: its assignments decide
					}
				}
			} else {
				copy(regs, st)
			}
			reachable = true
		}
		if resets[in.Addr] {
			for r := 1; r < len(regs); r++ {
				if r < nlocals && writes[r] == 1 {
					continue
				}
				if r < nlocals {
					regs[r] = local(r)
				} else {
					regs[r] = val{}
				}
			}
			reachable = true
		}
		if t, ok := jumpTarget(in); ok && t > in.Addr {
			if st, ok := incoming[t]; ok {
				for r := range st {
					st[r] = merge(st[r], regs[r])
				}
			} else {
				incoming[t] = append([]val(nil), regs...)
			}
		}
		ra := int(in.A)
		switch in.Op {
		case pure.OpRETURN:
			if v := get(ra); top && v.k == vSend {
				a.returns[mi] = append(a.returns[mi], v.site)
			}
			reachable = false
		case pure.OpJMP, pure.OpJMPUW, pure.OpRETURN_BLK, pure.OpRETSELF, pure.OpRETNIL,
			pure.OpRETTRUE, pure.OpRETFALSE, pure.OpBREAK, pure.OpERR, pure.OpSTOP:
			reachable = false
		case pure.OpMOVE:
			set(ra, get(int(in.B)))
		case pure.OpLOADL:
			s := ""
			if int(in.B) < len(ir.Pool) {
				p := ir.Pool[in.B]
				if p.Type == pure.PoolStr || p.Type == pure.PoolSStr {
					s = string(p.Str)
				} else {
					s = fmt.Sprint(p.Int)
				}
			}
			set(ra, val{k: vLit, s: s})
		case pure.OpLOADI8, pure.OpLOADINEG, pure.OpLOADI__1, pure.OpLOADI_0, pure.OpLOADI_1, pure.OpLOADI_2,
			pure.OpLOADI_3, pure.OpLOADI_4, pure.OpLOADI_5, pure.OpLOADI_6, pure.OpLOADI_7, pure.OpLOADI16,
			pure.OpLOADI32, pure.OpLOADNIL, pure.OpLOADTRUE, pure.OpLOADFALSE:
			set(ra, val{k: vLit, s: in.Op.String()})
		case pure.OpLOADSYM:
			set(ra, val{k: vLit, s: sym(in.B)})
		case pure.OpSYMBOL, pure.OpSTRING:
			s := ""
			if int(in.B) < len(ir.Pool) {
				s = string(ir.Pool[in.B].Str)
			}
			set(ra, val{k: vLit, s: s})
		case pure.OpGETUPVAR:
			// A scope's lambda was created at boot: its closure values are
			// captured state (enum and attachment scopes Rails generates).
			if a.in.Methods[mi].Kind == "scope" {
				set(ra, val{k: vLit, s: "captured"})
			} else {
				set(ra, val{})
			}
		case pure.OpLOADSELF:
			set(ra, val{k: vSelf})
		case pure.OpGETIV:
			set(ra, val{k: vIvar, s: sym(in.B)})
		case pure.OpSETIV:
			name := sym(in.B)
			a.ivars[name] = append(a.ivars[name], get(ra))
		case pure.OpGETCONST:
			set(ra, val{k: vConst, s: sym(in.B)})
		case pure.OpGETMCNST:
			base := get(ra)
			path := "?"
			if base.k == vConst {
				path = base.s
			}
			set(ra, val{k: vConst, s: path + "::" + sym(in.B)})
		case pure.OpOCLASS:
			set(ra, val{k: vConst, s: "Object"})
		case pure.OpSTRCAT:
			if get(ra).k == vLit && get(ra+1).k == vLit {
				set(ra, val{k: vLit, s: get(ra).s + get(ra+1).s}) // literal pieces only
			} else {
				set(ra, val{k: vDstr})
			}
		case pure.OpINTERN:
			if get(ra).k != vLit {
				set(ra, val{})
			}
		case pure.OpARRAY:
			set(ra, arrayOf(ra, int(in.B)))
		case pure.OpARRAY2:
			set(ra, arrayOf(int(in.B), int(in.C)))
		case pure.OpARYCAT, pure.OpARYPUSH, pure.OpARYSPLAT:
			set(ra, val{k: vArray})
		case pure.OpHASH:
			set(ra, hashOf(ra, int(in.B)))
		case pure.OpHASHADD:
			h := get(ra)
			add := hashOf(ra+1, int(in.B))
			if h.k != vHash {
				h = val{k: vHash}
			}
			h.keys = append(append([]string(nil), h.keys...), add.keys...)
			h.vals = append(append([]val(nil), h.vals...), add.vals...)
			h.litKeys = h.litKeys && add.litKeys
			h.allLit = h.allLit && add.allLit
			set(ra, h)
		case pure.OpHASHCAT:
			h, add := get(ra), get(ra+1)
			if h.k != vHash {
				h = val{k: vHash, litKeys: true, allLit: true}
			}
			if add.k == vHash {
				h.keys = append(append([]string(nil), h.keys...), add.keys...)
				h.vals = append(append([]val(nil), h.vals...), add.vals...)
				h.litKeys = h.litKeys && add.litKeys
				h.allLit = h.allLit && add.allLit
			} else {
				h.litKeys, h.allLit = false, false
			}
			set(ra, h)
		case pure.OpRANGE_INC, pure.OpRANGE_EXC:
			if get(ra).lit() && get(ra+1).lit() {
				set(ra, val{k: vLit, s: "range"})
			} else {
				set(ra, val{})
			}
		case pure.OpLAMBDA, pure.OpBLOCK, pure.OpMETHOD:
			set(ra, val{k: vProc, site: int(in.B)})
		case pure.OpSEND, pure.OpSSEND, pure.OpSENDB, pure.OpSSENDB, pure.OpSEND0, pure.OpSSEND0:
			self := in.Op == pure.OpSSEND || in.Op == pure.OpSSENDB || in.Op == pure.OpSSEND0
			s := site{method: mi, line: ir.Line(in.Addr), name: sym(in.B), self: self, inBlock: inBlock}
			if self {
				s.recv = val{k: vSelf}
			} else {
				s.recv = get(ra)
			}
			pos := ra + 1
			if in.Op != pure.OpSEND0 && in.Op != pure.OpSSEND0 {
				nargs, nkw := int(in.C&0xf), int(in.C>>4)&0xf
				if nargs == 15 {
					s.splat = true
					s.args = []val{get(pos)}
					pos++
				} else {
					for i := 0; i < nargs; i++ {
						s.args = append(s.args, get(pos+i))
					}
					pos += nargs
				}
				if nkw == 15 {
					s.kw, s.hasKw = get(pos), true
					if s.kw.k != vHash {
						s.kw = val{k: vHash}
					}
					pos++
				} else if nkw > 0 {
					s.kw, s.hasKw = hashOf(pos, nkw), true
					pos += 2 * nkw
				}
				if in.Op == pure.OpSENDB || in.Op == pure.OpSSENDB {
					s.block, s.hasBlock = get(pos), true
				}
			}
			a.sites = append(a.sites, s)
			set(ra, val{k: vSend, site: len(a.sites) - 1})
			if s.name == "sql" && s.recv.k == vConst && strings.HasSuffix(s.recv.s, "Arel") && len(s.args) == 1 && s.args[0].k == vLit {
				set(ra, val{k: vLit, s: "Arel.sql"}) // literal SQL
			}
			for r := ra + 1; r <= pos && r < len(regs); r++ {
				if r >= nlocals {
					regs[r] = val{}
				}
			}
		default:
			if !noDest[in.Op] {
				set(ra, val{})
			}
		}
		if !noDest[in.Op] && in.Op != pure.OpENTER && ra >= 1 && ra < nlocals && ra < len(writes) && writes[ra] > 1 {
			key := wid<<16 | ra
			a.assigns[key] = append(a.assigns[key], regs[ra])
		}
	}
	for _, rep := range ir.Reps {
		a.walk(rep, mi, true, false)
	}
}

func jumpTarget(in pure.Insn) (int, bool) {
	switch in.Op {
	case pure.OpJMP, pure.OpJMPUW:
		return in.Next + int(int16(in.A)), true
	case pure.OpJMPIF, pure.OpJMPNOT, pure.OpJMPNIL:
		return in.Next + int(int16(in.B)), true
	}
	return 0, false
}

// merge joins two register values at a branch join. Two literal-shaped
// values (a literal, or a hash with literal keys) stay a shape: a condition
// like `x ? { a: 1 } : nil` has a finite set of shapes.
func merge(a, b val) val {
	if a.k == b.k && a.s == b.s && a.site == b.site && a.litKeys == b.litKeys && a.allLit == b.allLit &&
		a.firstLit == b.firstLit && len(a.keys) == len(b.keys) {
		return a
	}
	if a.k == vLit && b.k == vLit {
		return val{k: vLit, s: "?"}
	}
	shape := func(v val) bool { return v.k == vLit || (v.k == vHash && v.litKeys) }
	if shape(a) && shape(b) && (a.k == vHash || b.k == vHash) {
		h := val{k: vHash, litKeys: true, allLit: a.lit() && b.lit()}
		for _, v := range []val{a, b} {
			if v.k == vHash {
				h.keys = append(h.keys, v.keys...)
				h.vals = append(h.vals, v.vals...)
			}
		}
		return h
	}
	if a.k == vArray && b.k == vArray {
		return val{k: vArray, allLit: a.allLit && b.allLit, firstLit: a.firstLit && b.firstLit}
	}
	return val{}
}

// --- classification ---

// Query building methods: they take part in a chain whatever the receiver.
var queryBuild = set("where", "rewhere", "order", "reorder", "in_order_of", "limit", "offset",
	"reselect", "regroup", "having", "joins", "left_joins", "left_outer_joins", "includes",
	"preload", "eager_load", "unscope", "unscoped", "strict_loading", "annotate", "optimizer_hints",
	"invert_where", "find_by", "find_by!", "find_sole_by",
	"find_or_create_by", "find_or_create_by!", "find_or_initialize_by", "create_or_find_by", "update_all",
	"delete_all", "destroy_all", "touch_all", "insert_all", "upsert_all", "find_each", "find_in_batches")

// Methods that join a chain only when the receiver is already a relation,
// a model or an association: Hash, Array, Enumerable or ActiveSupport have
// them too (merge, except, pluck, sum, each, first, count ...).
var queryTerminal = set("not", "or", "and", "group", "references", "distinct", "only", "except", "readonly",
	"lock", "none", "extending", "merge", "from", "create_with", "excluding", "without", "pluck", "pick", "ids",
	"in_batches",
	"all", "select", "find", "first", "first!", "last", "last!", "take", "take!", "sole", "second",
	"third", "exists?", "any?", "many?", "none?", "empty?", "count", "size", "length", "sum", "minimum", "maximum",
	"average", "calculate", "to_a", "to_ary", "records", "load", "each", "map", "each_with_index", "group_by",
	"index_by", "new", "build", "create", "create!", "page", "per", "reload", "includes?", "include?", "with")

// Arguments are values (binds): any argument keeps the shape.
var valueArgs = set("limit", "offset", "find", "first", "first!", "last", "last!", "take", "take!", "second", "third",
	"page", "per", "new", "build", "create", "create!", "find_each", "find_in_batches", "in_batches", "each",
	"map", "each_with_index", "group_by", "index_by", "include?", "includes?", "update_all", "touch_all",
	"insert_all", "upsert_all", "delete_all", "destroy_all", "load", "reload", "none", "all", "unscoped",
	"to_a", "records", "lock", "readonly", "strict_loading", "only", "except", "distinct", "invert_where", "sole",
	"any?", "many?", "none?", "empty?", "size", "length", "excluding", "without")

// Conditions: hash keys must be literal; values are binds.
var condArgs = set("where", "rewhere", "not", "having", "find_by", "find_by!", "find_sole_by", "exists?",
	"find_or_create_by", "find_or_create_by!", "find_or_initialize_by", "create_or_find_by", "create_with")

// Everything else (order, select, joins, includes, pluck, group, count(:col)
// ...) needs literal arguments.

var renderNames = set("render", "render_to_string")
var i18nNames = set("t", "translate", "l", "localize", "t!", "translate!")
var tagNames = set("content_tag", "tag", "link_to", "button_to", "image_tag", "mail_to", "form_with", "form_for",
	"label_tag", "text_field_tag", "hidden_field_tag", "submit_tag", "check_box_tag", "select_tag",
	"javascript_include_tag", "stylesheet_link_tag", "favicon_link_tag", "turbo_frame_tag", "time_tag",
	"link_to_if", "link_to_unless", "image_url", "audio_tag", "video_tag", "number_field_tag", "email_field_tag",
	"password_field_tag", "text_area_tag", "radio_button_tag", "button_tag", "field_set_tag")
var builderNames = set("text_field", "label", "submit", "select", "check_box", "hidden_field", "text_area",
	"email_field", "password_field", "number_field", "radio_button", "file_field", "date_field", "url_field",
	"telephone_field", "search_field", "collection_select", "rich_text_area", "rich_textarea", "button",
	"datetime_field", "time_field", "color_field", "range_field", "textarea", "checkbox", "fields_for",
	"collection_check_boxes", "collection_radio_buttons", "time_zone_select")
var htmlElements = set("div", "span", "a", "p", "li", "ul", "ol", "section", "article", "header", "footer", "nav",
	"button", "img", "svg", "path", "table", "tr", "td", "th", "tbody", "thead", "form", "input", "label", "i",
	"strong", "em", "small", "h1", "h2", "h3", "h4", "h5", "h6", "dialog", "details", "summary", "time", "template",
	"aside", "main", "figure", "figcaption", "picture", "source", "meta", "link", "script", "style", "option",
	"select", "textarea", "turbo_frame", "turbo_stream", "code", "pre", "abbr", "mark", "dl", "dt", "dd", "hr", "br")

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

type verdict struct {
	idiom, status, reason string
}

func (a *analyzer) methodOf(s *site) *Method { return &a.in.Methods[s.method] }

func (a *analyzer) isModelConst(v val) (string, bool) {
	if v.k != vConst {
		return "", false
	}
	name := strings.TrimPrefix(strings.TrimPrefix(v.s, "Object::"), "?::")
	if _, ok := a.models[name]; ok {
		return name, true
	}
	return "", false
}

// selfModel reports whether self is a model class (a class method or a
// scope body of a model).
func (a *analyzer) selfModel(s *site) (string, bool) {
	m := a.methodOf(s)
	if _, ok := a.models[m.Owner]; ok && (m.Singleton || m.Kind == "scope") {
		return m.Owner, true
	}
	return "", false
}

func (a *analyzer) selfRecord(s *site) bool {
	m := a.methodOf(s)
	_, ok := a.models[m.Owner]
	return ok && !m.Singleton && m.Kind == "method"
}

// link reports whether site i is part of a query chain, and the chain's root.
func (a *analyzer) link(i int, memo map[int]rootInfo) (rootInfo, bool) {
	if r, ok := memo[i]; ok {
		return r, r.isLink
	}
	memo[i] = rootInfo{} // cycle guard
	s := &a.sites[i]
	var r rootInfo
	switch {
	case s.self && a.ownerDefines(a.in.Methods[s.method].Owner, s.name):
		// the app's own method of that name, not ActiveRecord's
	case queryBuild[s.name]:
		r = a.rootOf(s, memo)
		r.isLink = true
	case queryTerminal[s.name] || a.scopes[s.name]:
		r = a.rootOf(s, memo)
		r.isLink = r.kind != "unknown"
	}
	if r.isLink && s.name == "select" && s.hasBlock {
		r.isLink = r.kind != "unknown"
	}
	memo[i] = r
	return r, r.isLink
}

type rootInfo struct {
	isLink bool
	kind   string // model, association, unknown
	model  string
	assoc  int // the association read site, or -1
}

func (a *analyzer) rootOf(s *site, memo map[int]rootInfo) rootInfo {
	if s.self {
		if m, ok := a.selfModel(s); ok {
			return rootInfo{kind: "model", model: m, assoc: -1}
		}
		return rootInfo{kind: "unknown", assoc: -1}
	}
	if s.recv.k == vSend {
		if r, ok := a.returnedRoot(s.recv.site, memo); ok {
			return r
		}
	}
	if m, ok := a.isModelConst(s.recv); ok {
		return rootInfo{kind: "model", model: m, assoc: -1}
	}
	if s.recv.k == vSelf {
		if m, ok := a.selfModel(s); ok {
			return rootInfo{kind: "model", model: m, assoc: -1}
		}
	}
	if s.recv.k == vSend {
		j := s.recv.site
		if r, ok := a.link(j, memo); ok {
			return rootInfo{kind: r.kind, model: r.model, assoc: r.assoc}
		}
		if a.isAssocRead(j) {
			return rootInfo{kind: "association", model: a.assocs[a.sites[j].name], assoc: j}
		}
	}
	if s.recv.k == vLocal && s.recv.site != 0 {
		return a.localRoot(s.recv.site, memo)
	}
	if s.recv.k == vIvar {
		return a.ivarRoot(s.recv.s, memo)
	}
	return rootInfo{kind: "unknown", assoc: -1}
}

// ivarRoot is the root of an instance variable, by name across the app
// (controllers assign @posts, views read it): known when every assignment
// is a relation, an association or a model of one model.
func (a *analyzer) ivarRoot(name string, memo map[int]rootInfo) rootInfo {
	unknown := rootInfo{kind: "unknown", assoc: -1}
	if r, ok := a.ivarRoots[name]; ok {
		return r
	}
	a.ivarRoots[name] = unknown // cycle guard
	var out rootInfo
	for k, v := range a.ivars[name] {
		var r rootInfo
		switch {
		case v.k == vSend:
			if lr, ok := a.link(v.site, memo); ok && lr.kind != "unknown" {
				r = rootInfo{kind: lr.kind, model: lr.model, assoc: -1}
			} else if a.isAssocRead(v.site) {
				r = rootInfo{kind: "association", model: a.assocs[a.sites[v.site].name], assoc: -1}
			} else {
				return unknown
			}
		case v.k == vLit && v.s == "LOADNIL":
			continue // @x = nil
		default:
			return unknown
		}
		if k > 0 && out.kind != "" && r.model != out.model {
			return unknown
		}
		out = r
	}
	if out.kind == "" {
		return unknown
	}
	a.ivarRoots[name] = out
	return out
}

func (a *analyzer) ownerDefines(owner, name string) bool {
	for _, c := range a.byName[name] {
		if a.in.Methods[c].Owner == owner {
			return true
		}
	}
	return false
}

func linkName(a *analyzer, name string) bool {
	return queryBuild[name] || queryTerminal[name] || a.scopes[name]
}

// localRoot is the root of a local assigned more than once, as in
// `scope = Model.all; scope = scope.where(...) if x`: known when every
// assignment is a relation of the same model or refines the local itself.
func (a *analyzer) localRoot(key int, memo map[int]rootInfo) rootInfo {
	unknown := rootInfo{kind: "unknown", assoc: -1}
	if r, ok := a.localRoots[key]; ok {
		return r
	}
	a.localRoots[key] = unknown // cycle guard
	var out rootInfo
	found := false
	for _, v := range a.assigns[key] {
		var r rootInfo
		switch {
		case v.k == vSend:
			j := v.site
			for linkName(a, a.sites[j].name) && !a.sites[j].self && a.sites[j].recv.k == vSend &&
				linkName(a, a.sites[a.sites[j].recv.site].name) {
				j = a.sites[j].recv.site
			}
			if b := a.sites[j]; linkName(a, b.name) && !b.self && b.recv.k == vLocal && b.recv.site == key {
				continue // scope = scope.where(...)
			}
			if lr, ok := a.link(v.site, memo); ok {
				r = rootInfo{kind: lr.kind, model: lr.model, assoc: -1}
			} else if a.isAssocRead(v.site) {
				r = rootInfo{kind: "association", model: a.assocs[a.sites[v.site].name], assoc: -1}
			} else if rr, ok := a.returnedRoot(v.site, memo); ok {
				r = rr
			} else {
				return unknown
			}
		case v.k == vConst:
			m, ok := a.isModelConst(v)
			if !ok {
				return unknown
			}
			r = rootInfo{kind: "model", model: m, assoc: -1}
		default:
			return unknown
		}
		if r.kind == "unknown" || (found && r.model != out.model) {
			return unknown
		}
		out, found = r, true
	}
	if !found {
		return unknown
	}
	a.localRoots[key] = out
	return out
}

// returnedRoot follows a call to one of the app's own methods: when every
// relation the method returns has a known root, the call has that root.
// The callee is found by owner (a call on self) or, for another receiver,
// by a name only one app method has.
func (a *analyzer) returnedRoot(j int, memo map[int]rootInfo) (rootInfo, bool) {
	call := &a.sites[j]
	if _, ok := a.link(j, memo); ok || a.isAssocRead(j) {
		return rootInfo{}, false
	}
	cands := a.byName[call.name]
	callee := -1
	if call.self || call.recv.k == vSelf {
		owner := a.in.Methods[call.method].Owner
		for _, c := range cands {
			if a.in.Methods[c].Owner == owner {
				callee = c
			}
		}
	}
	if callee < 0 && len(cands) == 1 {
		callee = cands[0]
	}
	if callee < 0 || callee == call.method || len(a.returns[callee]) == 0 {
		return rootInfo{}, false
	}
	var out rootInfo
	for k, ret := range a.returns[callee] {
		r, ok := a.link(ret, memo)
		if !ok || r.kind == "unknown" || (k > 0 && r.model != out.model) {
			return rootInfo{}, false
		}
		out = rootInfo{kind: r.kind, model: r.model, assoc: -1}
	}
	return out, true
}

func (a *analyzer) isAssocRead(j int) bool {
	s := &a.sites[j]
	if _, ok := a.assocs[s.name]; !ok || len(s.args) != 0 || s.hasKw || s.hasBlock {
		return false
	}
	if s.self {
		return a.selfRecord(s)
	}
	// x.messages: a receiver that is a value, not a module or a literal.
	return s.recv.k != vConst && s.recv.k != vLit
}

// linkArgs checks one chain link's arguments against its argument policy.
func (a *analyzer) linkArgs(s *site) (bool, string) {
	if s.splat {
		return false, "splat arguments"
	}
	switch {
	case valueArgs[s.name] || (a.scopes[s.name] && !queryBuild[s.name] && !queryTerminal[s.name]):
		return true, "" // values are binds; a scope's own body is censused apart
	case condArgs[s.name]:
		if len(s.args) > 0 && (s.args[0].k == vLit || (s.args[0].k == vArray && s.args[0].firstLit)) {
			return true, "" // literal SQL; the rest are binds
		}
		if s.name == "exists?" && len(s.args) == 1 && s.args[0].k != vHash && s.args[0].k != vArray && s.args[0].k != vDstr {
			return true, "" // exists?(id)
		}
		for _, v := range s.args {
			if ok, why := condShape(v); !ok {
				return false, why
			}
		}
		if s.hasKw {
			if ok, why := condShape(s.kw); !ok {
				return false, why
			}
		}
		return true, ""
	case s.name == "merge" || s.name == "or" || s.name == "and":
		for _, v := range s.args {
			if v.k != vSend {
				return false, "merges a relation from a variable"
			}
		}
		return true, ""
	}
	// literal-argument methods; scopes take values
	for _, v := range s.args {
		if !v.lit() {
			return false, "non-literal " + s.name + " argument"
		}
	}
	if s.hasKw && !s.kw.allLit {
		return false, "non-literal " + s.name + " options"
	}
	return true, ""
}

func condShape(v val) (bool, string) {
	switch v.k {
	case vLit:
		return true, ""
	case vHash:
		if !v.litKeys {
			return false, "condition hash with computed keys"
		}
		for _, x := range v.vals {
			if x.k == vHash && !x.litKeys {
				return false, "nested condition with computed keys"
			}
		}
		return true, ""
	case vArray:
		if v.firstLit {
			return true, ""
		}
		return false, "condition array without literal SQL"
	case vDstr:
		return false, "interpolated SQL string"
	}
	return false, "condition from a variable or call"
}

func optionsStatus(s *site) (string, string) {
	opts := []val{}
	if s.hasKw {
		opts = append(opts, s.kw)
	}
	for _, v := range s.args {
		if v.k == vHash {
			opts = append(opts, v)
		}
	}
	if s.splat {
		return Dynamic, "splat arguments"
	}
	for _, o := range opts {
		if !o.litKeys {
			return Dynamic, "options with computed keys"
		}
	}
	for _, o := range opts {
		if !o.allLit {
			return PerClass, "attribute values computed per call"
		}
	}
	return Static, ""
}

func (a *analyzer) urlArg(s *site, v val) verdict {
	switch {
	case v.k == vSend && a.helpers[a.sites[v.site].name]:
		return verdict{} // the helper is its own site
	case v.k == vLit:
		return verdict{IdURLObj, Static, ""}
	case v.k == vHash:
		if v.litKeys {
			return verdict{IdURLObj, Static, ""}
		}
		return verdict{IdURLObj, Dynamic, "url options with computed keys"}
	case v.k == vDstr:
		return verdict{IdURLObj, Dynamic, "interpolated URL string"}
	case v.k == vArray:
		return verdict{IdURLObj, PerClass, "nested record array"}
	}
	return verdict{IdURLObj, PerClass, "record or computed URL"}
}

func (a *analyzer) classifySite(i int, memo map[int]rootInfo, tail map[int]bool) []verdict {
	s := &a.sites[i]
	var out []verdict
	if r, ok := a.link(i, memo); ok {
		if tail[i] {
			out = append(out, a.chainVerdict(i, r, memo))
		}
		return out
	}
	if a.isAssocRead(i) && !tail[i] {
		out = append(out, verdict{IdAssoc, Static, ""})
	}
	switch {
	case a.helpers[s.name]:
		st, why := Static, ""
		if s.splat {
			st, why = Dynamic, "splat arguments"
		} else if s.hasKw && !s.kw.litKeys {
			st, why = Dynamic, "url options with computed keys"
		}
		for _, v := range s.args {
			if v.k == vHash && !v.litKeys {
				st, why = Dynamic, "url options with computed keys"
			}
		}
		out = append(out, verdict{IdURL, st, why})
	case s.name == "url_for" || s.name == "redirect_to" || s.name == "polymorphic_path" ||
		s.name == "polymorphic_url" || s.name == "redirect_back_or_to":
		if s.name == "polymorphic_path" || s.name == "polymorphic_url" {
			out = append(out, verdict{IdURLObj, PerClass, "record"})
		} else if len(s.args) > 0 {
			if v := a.urlArg(s, s.args[0]); v.idiom != "" {
				out = append(out, v)
			}
		} else if s.hasKw {
			if s.kw.litKeys {
				out = append(out, verdict{IdURLObj, Static, ""})
			} else {
				out = append(out, verdict{IdURLObj, Dynamic, "url options with computed keys"})
			}
		}
	}
	if (s.name == "link_to" || s.name == "button_to") && s.self {
		idx := 1
		if s.hasBlock {
			idx = 0
		}
		if idx < len(s.args) {
			if v := a.urlArg(s, s.args[idx]); v.idiom != "" {
				out = append(out, v)
			}
		}
	}
	if i18nNames[s.name] && (s.self || (s.recv.k == vConst && strings.HasSuffix(s.recv.s, "I18n"))) {
		switch {
		case s.splat:
			out = append(out, verdict{IdI18n, Dynamic, "splat arguments"})
		case len(s.args) == 0:
			out = append(out, verdict{IdI18n, Dynamic, "no key"})
		case strings.HasPrefix(s.name, "l"):
			out = append(out, verdict{IdI18n, PerClass, "localizes a value"})
		case s.args[0].lit():
			st, why := Static, ""
			if s.hasKw {
				for k, key := range s.kw.keys {
					if (key == "scope" || key == "default") && !s.kw.vals[k].lit() {
						st, why = Dynamic, "computed "+key
					}
				}
				if !s.kw.litKeys {
					st, why = Dynamic, "options with computed keys"
				}
			}
			out = append(out, verdict{IdI18n, st, why})
		case s.args[0].k == vDstr:
			out = append(out, verdict{IdI18n, Dynamic, "interpolated key"})
		default:
			out = append(out, verdict{IdI18n, Dynamic, "key from a variable or call"})
		}
	}
	if s.name == "human_attribute_name" || (s.name == "human" && s.recv.k == vSend && a.sites[s.recv.site].name == "model_name") {
		if len(s.args) == 0 || s.args[0].lit() {
			out = append(out, verdict{IdI18n, Static, ""})
		} else {
			out = append(out, verdict{IdI18n, Dynamic, "attribute from a variable"})
		}
	}
	if renderNames[s.name] && s.self {
		if v, ok := a.renderVerdict(s); ok {
			out = append(out, v)
		}
	}
	if s.self && tagNames[s.name] && !(s.name == "tag" && len(s.args) == 0 && !s.hasKw) {
		st, why := optionsStatus(s)
		out = append(out, verdict{IdTag, st, why})
	} else if !s.self && s.recv.k == vSend && a.sites[s.recv.site].name == "tag" && a.sites[s.recv.site].self &&
		(htmlElements[s.name] || strings.Contains(s.name, "_")) {
		st, why := optionsStatus(s)
		out = append(out, verdict{IdTag, st, why})
	} else if !s.self && s.recv.k == vLocal && s.inBlock && builderNames[s.name] {
		st, why := optionsStatus(s)
		out = append(out, verdict{IdTag, st, why})
	}
	return out
}

func (a *analyzer) renderVerdict(s *site) (verdict, bool) {
	opts := val{}
	if s.hasKw {
		opts = s.kw
	}
	if len(s.args) > 0 {
		v := s.args[0]
		switch v.k {
		case vLit:
			return verdict{IdRender, Static, ""}, true
		case vHash:
			opts = v
		case vDstr:
			return verdict{IdRender, Dynamic, "interpolated template name"}, true
		case vIvar, vLocal, vSend:
			return verdict{IdRender, PerClass, "record or collection"}, true
		default:
			return verdict{IdRender, Dynamic, "computed render argument"}, true
		}
	}
	if opts.k != vHash {
		return verdict{}, false
	}
	if !opts.litKeys {
		return verdict{IdRender, Dynamic, "render options with computed keys"}, true
	}
	for k, key := range opts.keys {
		switch key {
		case "json", "plain", "html", "body", "js", "xml", "turbo_stream", "nothing", "inline":
			return verdict{}, false // a response body, not a template
		case "partial", "template", "action", "layout":
			if opts.vals[k].lit() {
				return verdict{IdRender, Static, ""}, true
			}
			return verdict{IdRender, Dynamic, "computed " + key}, true
		case "collection", "object", "model":
			return verdict{IdRender, PerClass, "record or collection"}, true
		}
	}
	return verdict{IdRender, Dynamic, "render options without a template"}, true
}

func (a *analyzer) chainVerdict(i int, r rootInfo, memo map[int]rootInfo) verdict {
	// Walk back from the tail through the links.
	for j := i; ; {
		s := &a.sites[j]
		if ok, why := a.linkArgs(s); !ok {
			return verdict{IdQuery, Dynamic, why}
		}
		if s.self || s.recv.k != vSend {
			break
		}
		if _, ok := a.link(s.recv.site, memo); !ok {
			break
		}
		j = s.recv.site
	}
	if r.kind == "unknown" {
		return verdict{IdQuery, RootDynamic, "receiver not known statically"}
	}
	return verdict{IdQuery, Static, ""}
}

func (a *analyzer) classify() *Report {
	rep := &Report{RailsVersion: a.in.RailsVersion, Events: a.in.Events, LogLevel: a.in.LogLevel,
		Samples: map[string][]Hit{}}
	memo := map[int]rootInfo{}
	// A chain is counted once, at its last link; an association read that
	// starts a chain is part of it.
	hasNext := map[int]bool{}
	for i := range a.sites {
		if r, ok := a.link(i, memo); ok {
			s := &a.sites[i]
			if !s.self && s.recv.k == vSend {
				if _, ok := a.link(s.recv.site, memo); ok {
					hasNext[s.recv.site] = true
				}
			}
			if r.assoc >= 0 {
				hasNext[r.assoc] = true
			}
		}
	}
	tail := map[int]bool{}
	for i := range a.sites {
		if _, ok := a.link(i, memo); ok && !hasNext[i] {
			tail[i] = true
		} else if !ok && hasNext[i] {
			tail[i] = true // an association read that starts a chain
		}
	}
	totals := map[string]*IdiomSummary{}
	for _, id := range Idioms {
		totals[id] = &IdiomSummary{Idiom: id, Reasons: map[string]int{}}
	}
	perMethod := map[int]*MethodReport{}
	sampled := map[string]int{}
	for i := range a.sites {
		for _, v := range a.classifySite(i, memo, tail) {
			s := &a.sites[i]
			t := totals[v.idiom]
			t.Counts.add(v.status)
			if v.status != Static && v.reason != "" {
				t.Reasons[v.status+": "+v.reason]++
			}
			mr := perMethod[s.method]
			if mr == nil {
				m := &a.in.Methods[s.method]
				mr = &MethodReport{Kind: m.Kind, File: m.File, Owner: m.Owner, Name: m.Name, Idioms: map[string]Counts{}}
				perMethod[s.method] = mr
			}
			c := mr.Idioms[v.idiom]
			c.add(v.status)
			mr.Idioms[v.idiom] = c
			sk := v.idiom + "\x00" + v.status + "\x00" + v.reason
			if sampled[sk] < 25 {
				sampled[sk]++
				m := &a.in.Methods[s.method]
				where := fmt.Sprintf("%s:%d", m.File, s.line)
				if m.Kind == "scope" {
					where = m.Owner + ".scope " + m.Name
				}
				rep.Samples[v.idiom] = append(rep.Samples[v.idiom], Hit{Where: where, Call: s.name, Status: v.status, Reason: v.reason})
			}
		}
	}
	for _, id := range Idioms {
		rep.Idioms = append(rep.Idioms, *totals[id])
	}
	keys := make([]int, 0, len(perMethod))
	for k := range perMethod {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		rep.Methods = append(rep.Methods, *perMethod[k])
	}
	in := InputSummary{Models: len(a.in.Models), RouteHelpers: len(a.in.RouteHelpers), ModulesSeen: a.in.ModulesSeen,
		Sites: len(a.sites), Unreadable: a.unreadable, Errors: a.in.Errors}
	for _, m := range a.in.Methods {
		switch m.Kind {
		case "template":
			in.Templates++
		case "scope":
			in.Scopes++
		default:
			in.Methods++
		}
	}
	rep.Inputs = in
	return rep
}

// WriteText prints the census summary.
func (r *Report) WriteText(w io.Writer) {
	in := r.Inputs
	fmt.Fprintf(w, "Ibis static census (Rails %s)\n", r.RailsVersion)
	fmt.Fprintf(w, "  read %d app methods, %d templates, %d scope bodies (%d unreadable); %d call sites\n",
		in.Methods, in.Templates, in.Scopes, in.Unreadable, in.Sites)
	fmt.Fprintf(w, "  captured %d models, %d route helpers, %d modules\n", in.Models, in.RouteHelpers, in.ModulesSeen)
	if len(in.Errors) > 0 {
		fmt.Fprintf(w, "  capture errors: %v\n", in.Errors)
	}
	fmt.Fprintf(w, "\n  %-42s %6s %7s %9s %12s %8s\n", "idiom", "sites", "static", "per-class", "root-dynamic", "dynamic")
	for _, s := range r.Idioms {
		c := s.Counts
		fmt.Fprintf(w, "  %-42s %6d %6s %9s %12s %8s\n", s.Idiom, c.Total(), pct(c.Static, c.Total()),
			pct(c.PerClass, c.Total()), pct(c.RootDynamic, c.Total()), pct(c.Dynamic, c.Total()))
	}
	for _, s := range r.Idioms {
		if len(s.Reasons) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n  %s, not static:\n", s.Idiom)
		type kv struct {
			k string
			v int
		}
		var rs []kv
		for k, v := range s.Reasons {
			rs = append(rs, kv{k, v})
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i].v > rs[j].v || rs[i].v == rs[j].v && rs[i].k < rs[j].k })
		for _, x := range rs {
			fmt.Fprintf(w, "    %5d  %s\n", x.v, x.k)
		}
	}
	fmt.Fprintf(w, "\n  instrumentation per request (captured listeners):\n")
	for _, e := range r.Events {
		n := "?"
		if e.Listeners != nil {
			n = fmt.Sprint(*e.Listeners)
		}
		state := "no listener: skippable"
		if e.Listening {
			state = "listened"
		}
		fmt.Fprintf(w, "    %-40s %3s  %s\n", e.Name, n, state)
	}
	if r.LogLevel != nil {
		fmt.Fprintf(w, "  log level %d\n", *r.LogLevel)
	}
}

func pct(n, total int) string {
	if total == 0 {
		return "-"
	}
	return fmt.Sprintf("%d%%", (100*n+total/2)/total)
}

// WriteJSON writes the full report.
func (r *Report) WriteJSON(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
