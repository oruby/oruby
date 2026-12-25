package pure

// The call-site idiom catalog: Rails methods that pure runs in Go.
//
// An entry names one Ruby method (or a few aliases of it) that Rails
// programs call often, and says when a call site may skip the Ruby body:
//
//   - recognizer and guard: pick looks at the call site once, when its
//     cache is filled (receiver class, method owner, argument count, the
//     method's own bytecode for the "returns a constant" entries). The site
//     is refilled whenever the method or its class changes (redefinition,
//     include, a new singleton), so an app or gem that overrides the method
//     loses the fast path, never its own behaviour;
//   - Go body: the invoker pick returns;
//   - Ruby fallback: an invoker whose arguments it does not handle (an
//     unexpected type, a frozen buffer, a subclass) calls fallbackErbInvoker,
//     which runs the Ruby method as an ordinary call;
//   - parity test: each entry names a test that runs the Ruby version and
//     the Go version on the same input and checks the idiom fired
//     (TestIdiomCatalogEntriesHaveParityTests keeps the list complete).
//
// ORUBY_IDIOMS=off turns the catalog off (every call runs its Ruby
// method), to rule it in or out when an app misbehaves.
//
// ORUBY_IDIOM_STATS=<file> counts, per entry, the call sites that took it,
// the calls that ran in Go and the calls that fell back to Ruby, and
// rewrites <file> every two seconds and when a state closes. Without it the
// table is not touched on any call. See docs/ibis_idioms.md.

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// idiomSite is what a recognizer sees of the call site being filled.
type idiomSite struct {
	cls, owner *RClass
	mid        MrbSym
	argc       uint16
	m          Method
}

// irepConst reports whether the method's Ruby body only returns want.
func (s *idiomSite) irepConst(want bool) bool {
	return methodReturnsConstBool(s.m, want)
}

// definedIn reports whether the method found is the one mod defines.
func (s *idiomSite) definedIn(mod *RClass) bool {
	return mod != nil && realOwner(s.owner) == mod
}

type callSiteIdiom struct {
	name   string // "<gem>: <owner>#<method>", as docs and stats print it
	parity string // the test that checks the Go body against the Ruby one
	pick   func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker
}

// callSiteIdioms is the catalog. Entries are tried in order; most match on
// the receiver class, so their order only matters within one class.
// (filled in init: the invokers reach pickErbInvoker through the VM)
var callSiteIdioms []callSiteIdiom

func init() {
	callSiteIdioms = []callSiteIdiom{
		{"actionview: OutputBuffer#safe_append=, #safe_concat", "TestErbFastOutputBuffer",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.outBufCls && s.argc == 1 && (s.mid == ef.symSafeAppend || s.mid == ef.symSafeConcat) {
					return invokeErbSafeAppend
				}
				return nil
			}},
		{"actionview: OutputBuffer#<<, #concat, #append=", "TestErbFastOutputBuffer",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.outBufCls && s.argc == 1 && (s.mid == ef.symAppend || s.mid == ef.symConcat || s.mid == ef.symLShift) {
					return invokeErbAppend
				}
				return nil
			}},
		{"actionview: OutputBuffer#safe_expr_append=", "TestErbFastOutputBuffer",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.outBufCls && s.argc == 1 && s.mid == ef.symSafeExprAppend {
					return invokeErbSafeExprAppend
				}
				return nil
			}},
		{"activesupport: String#blank?", "TestStrBlankAndConcurrentMapFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == mrb.stringClass && s.argc == 0 && s.mid == ef.symBlankQ {
					if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); ok {
						return invokeStrBlank
					}
				}
				return nil
			}},
		{"activesupport: String#present?", "TestRailsHeaderWritesAndStringHelpersFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == mrb.stringClass && s.argc == 0 && s.mid == ef.symPresentQ {
					if _, ok := mrb.stringClass.iv.get(ef.symBlankRe); ok {
						return invokeStrPresent
					}
				}
				return nil
			}},
		{"activesupport: String#html_safe? (returns false)", "TestErbFastOutputBuffer",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == mrb.stringClass && s.argc == 0 && s.mid == ef.symHtmlSafeQ && s.irepConst(false) {
					return invokeRetFalse
				}
				return nil
			}},
		{"activesupport: String#html_safe", "TestRailsHeaderWritesAndStringHelpersFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == mrb.stringClass && s.argc == 0 && s.mid == ef.symHtmlSafe && ef.safeBufCls != nil {
					return invokeStrHtmlSafe
				}
				return nil
			}},
		{"activesupport: NilClass#present? (returns false)", "TestRailsRequestHeadersAndPredicatesFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == mrb.nilClass && s.argc == 0 && s.mid == ef.symPresentQ && s.irepConst(false) {
					return invokeRetFalse
				}
				return nil
			}},
		{"activesupport: SafeBuffer#html_safe? (returns true)", "TestRailsRequestHeadersAndPredicatesFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.safeBufCls && s.argc == 0 && s.mid == ef.symHtmlSafeQ && s.irepConst(true) {
					return invokeRetTrue
				}
				return nil
			}},
		{"erb: ERB::Util.unwrapped_html_escape", "TestErbFastOutputBuffer",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.erbUtilSC && s.argc == 1 && s.mid == ef.symUnwrappedEsc {
					return invokeErbUnwrappedEscape
				}
				return nil
			}},
		{"erb: ERB::Util.xml_name_escape", "TestRailsHeaderWritesAndStringHelpersFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.erbUtilSC && s.argc == 1 && s.mid == ef.symXmlNameEsc {
					return invokeErbXmlNameEscape
				}
				return nil
			}},
		{"i18n: I18n::Config::...#owned_by?", "TestErbFastI18n",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.i18nProxyCls && s.argc == 1 && s.mid == ef.symOwnedByQ {
					return invokeI18nProxyOwnedBy
				}
				return nil
			}},
		{"actionpack: Request#get_header", "TestRailsRequestHeadersAndPredicatesFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if (s.cls == ef.adRequestCls || s.cls == ef.rackRequestCls) && s.argc == 1 && s.mid == ef.symGetHeader {
					return invokeReqGetHeader
				}
				return nil
			}},
		{"actionpack: Request#set_header", "TestRailsHeaderWritesAndStringHelpersFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.adRequestCls && s.argc == 2 && s.mid == ef.symSetHeader {
					return invokeReqSetHeader
				}
				return nil
			}},
		{"actionpack: Request#fetch_header", "TestRailsHeaderWritesAndStringHelpersFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.adRequestCls && s.argc == 1 && s.mid == ef.symFetchHeader {
					return invokeReqFetchHeader
				}
				return nil
			}},
		{"rack: Rack::Headers#[]", "TestRailsRequestHeadersAndPredicatesFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.rackHeadersCls && s.argc == 1 && s.mid == ef.symAref {
					return invokeRackHeadersGet
				}
				return nil
			}},
		{"rack: Rack::Headers#[]=", "TestRailsHeaderWritesAndStringHelpersFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.rackHeadersCls && s.argc == 2 && s.mid == ef.symAset {
					return invokeRackHeadersSet
				}
				return nil
			}},
		{"rack: Rack::Headers#downcase_key", "TestRailsHeaderWritesAndStringHelpersFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.rackHeadersCls && s.argc == 1 && s.mid == ef.symDowncaseKey {
					return invokeRackHeadersDowncaseKey
				}
				return nil
			}},
		{"concurrent-ruby: Concurrent::Map#[], #get", "TestStrBlankAndConcurrentMapFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.concurrentMapCls && s.argc == 1 && (s.mid == ef.symAref || s.mid == ef.symGet) {
					return invokeConcurrentMapGet
				}
				return nil
			}},
		{"concurrent-ruby: Concurrent::Map#[]=, #put", "TestStrBlankAndConcurrentMapFast",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.concurrentMapCls && s.argc == 2 && (s.mid == ef.symAset || s.mid == ef.symPut) {
					return invokeConcurrentMapSet
				}
				return nil
			}},
		{"actionview: TagBuilder#tag_options", "TestErbFastTagBuilderAndRequestForgeryProtection",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.tagBuilderCls && s.mid == ef.symTagOptions && (s.argc == 1 || s.argc == 2) {
					return invokeTagOptions
				}
				return nil
			}},
		{"actionview: TagBuilder#tag_option", "TestErbFastTagBuilderAndRequestForgeryProtection",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.tagBuilderCls && s.mid == ef.symTagOption && s.argc == 3 {
					return invokeTagOption
				}
				return nil
			}},
		{"actionview: TagBuilder#content_tag_string", "TestErbFastTagBuilderAndRequestForgeryProtection",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.tagBuilderCls && s.mid == ef.symContentTagString && (s.argc == 3 || s.argc == 4) {
					return invokeContentTagString
				}
				return nil
			}},
		{"actionview: TagBuilder#self_closing_tag_string", "TestErbFastTagBuilderAndRequestForgeryProtection",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.tagBuilderCls && s.mid == ef.symSelfClosingTagString && s.argc >= 2 && s.argc <= 4 {
					return invokeSelfClosingTagString
				}
				return nil
			}},
		{"actionview: TagHelper.ensure_valid_html5_tag_name", "TestErbFastTagBuilderAndRequestForgeryProtection",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.argc == 1 && s.mid == ef.symEnsureValidHtml5TagName && ef.tagHelperMod != nil && (s.cls == ef.tagHelperSC || s.definedIn(ef.tagHelperMod)) {
					return invokeEnsureValidHtml5TagName
				}
				return nil
			}},
		{"actionpack: RequestForgeryProtection#xor_byte_strings", "TestErbFastTagBuilderAndRequestForgeryProtection",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.argc == 2 && s.mid == ef.symXorByteStrings && s.definedIn(ef.rfpMod) {
					return invokeXorByteStrings
				}
				return nil
			}},
		{"i18n: I18n.config", "TestErbFastI18n",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.i18nSC && s.mid == ef.symConfig && s.argc == 0 {
					return invokeI18nConfig
				}
				return nil
			}},
		{"i18n: I18n.normalize_key", "TestErbFastI18n",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.i18nSC && s.mid == ef.symNormalizeKey && s.argc == 2 {
					return invokeI18nNormalizeKey
				}
				return nil
			}},
		{"i18n: I18n.normalize_keys", "TestErbFastI18n",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.i18nSC && s.mid == ef.symNormalizeKeys && (s.argc == 3 || s.argc == 4) {
					return invokeI18nNormalizeKeys
				}
				return nil
			}},
		{"i18n: I18n::Backend::Simple::Implementation#lookup", "TestErbFastI18n",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.argc >= 2 && s.argc <= 4 && s.mid == ef.symLookup && s.definedIn(ef.i18nSimpleMod) {
					return invokeI18nSimpleLookup
				}
				return nil
			}},
		{"i18n: I18n::Backend::Base#translate", "TestErbFastTranslateHashResponseCamelize",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if (s.argc == 2 || s.argc == 3) && s.mid == ef.symTranslate && s.definedIn(ef.i18nBackendBaseMod) {
					return invokeI18nBackendTranslate
				}
				return nil
			}},
		{"activesupport: Hash#stringify_keys", "TestErbFastTranslateHashResponseCamelize",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == mrb.hashClass && s.argc == 0 && s.mid == ef.symStringifyKeys {
					return invokeHashStringifyKeys
				}
				return nil
			}},
		{"activesupport: Hash#symbolize_keys, #to_options", "TestErbFastTranslateHashResponseCamelize",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == mrb.hashClass && s.argc == 0 && (s.mid == ef.symSymbolizeKeys || s.mid == ef.symToOptions) {
					return invokeHashSymbolizeKeys
				}
				return nil
			}},
		{"actionpack: Response#parse_content_type", "TestErbFastTranslateHashResponseCamelize",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.cls == ef.adResponseCls && s.argc == 1 && s.mid == ef.symParseContentType {
					return invokeParseContentType
				}
				return nil
			}},
		{"activesupport: Inflector#camelize", "TestErbFastTranslateHashResponseCamelize",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if (s.argc == 1 || s.argc == 2) && s.mid == ef.symCamelize && ef.inflectorMod != nil && (s.cls == ef.inflectorSC || s.definedIn(ef.inflectorMod)) {
					return invokeCamelize
				}
				return nil
			}},
		{arelIdiomName, "TestArelCompileParity",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.argc == 2 && s.mid == mrb.arel.pickMid(mrb) && mrb.arelPickable(s.owner) {
					return invokeArelCompile
				}
				return nil
			}},
		{urlIdiomName, "TestURLHelperParity",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.argc == 5 && mrb.urlPickable(s.cls, s.owner, s.mid) {
					return invokeURLHelper
				}
				return nil
			}},
		{i18nIdiomName, "TestTranslateParity",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker { return pickTranslate(mrb, s) }},
		{relIdiomName, "TestRelationParity",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker { return pickRelation(mrb, s) }},
		{resIdiomName, "TestCastResultParity",
			func(mrb *MrbState, ef *erbFastState, s *idiomSite) invoker {
				if s.argc == 1 && mrb.resPick(s.owner, s.mid) {
					return invokeCastResult
				}
				return nil
			}},
	}
	idiomCounters = make([]idiomCounter, len(callSiteIdioms))
	idiomSkips = make([]bool, len(callSiteIdioms))
	for i := range callSiteIdioms {
		idiomSkips[i] = idiomSkipped(callSiteIdioms[i].name)
	}
}

// pickErbInvoker chooses a catalog entry's Go body for a call site being
// filled, or nil for the ordinary call.
func (mrb *MrbState) pickErbInvoker(cls, owner *RClass, kind int, mid MrbSym, cc uint16, withBlock bool, m Method) invoker {
	if withBlock || !m.Defined() || ((m.Proc == nil || m.Proc.irep == nil) && m.aot == nil) || cls == nil {
		return nil
	}
	if m.Vis != VisPublic && kind != sendSelf || idiomsOff {
		return nil
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	// the site passes through a func value, so a local would escape: the
	// state's scratch site, or a new one when a pick re-enters
	sp := &mrb.idiomSiteBuf
	if mrb.idiomSiteBusy {
		sp = new(idiomSite)
	} else {
		mrb.idiomSiteBusy = true
		defer func() { mrb.idiomSiteBusy = false; mrb.idiomSiteBuf = idiomSite{} }()
	}
	*sp = idiomSite{cls: cls, owner: owner, mid: mid, argc: cc, m: m}
	for i := range callSiteIdioms {
		if idiomSkips[i] {
			continue
		}
		if inv := callSiteIdioms[i].pick(mrb, ef, sp); inv != nil {
			if idiomCounting {
				return countedIdiom(i, inv)
			}
			return inv
		}
	}
	return nil
}

// ---- ORUBY_IDIOM_STATS ----

type idiomCounter struct {
	sites, hits, fallbacks atomic.Uint64
}

var (
	idiomsOff = os.Getenv("ORUBY_IDIOMS") == "off"
	// ORUBY_IDIOMS_SKIP=a,b turns off the entries whose name contains a or b
	// (one entry's gate: the app with and without it)
	idiomSkip      = os.Getenv("ORUBY_IDIOMS_SKIP")
	idiomStatsPath = os.Getenv("ORUBY_IDIOM_STATS")
	// idiomCounting: call sites filled from now on count their calls
	// (tests turn it on without a file)
	idiomCounting = idiomStatsPath != ""
	idiomCounters []idiomCounter // one per callSiteIdioms entry (init)
	idiomSkips    []bool         // idiomSkipped per entry (init): sites are picked often
	idiomDumpOnce sync.Once
)

func idiomSkipped(name string) bool {
	for _, part := range strings.Split(idiomSkip, ",") {
		if part = strings.TrimSpace(part); part != "" && strings.Contains(name, part) {
			return true
		}
	}
	return false
}

// countedIdiom wraps entry i's invoker to count its calls; the entry being
// run is in mrb.idiomCur, where fallbackErbInvoker counts a fallback.
func countedIdiom(i int, inv invoker) invoker {
	c := &idiomCounters[i]
	c.sites.Add(1)
	if idiomStatsPath != "" {
		idiomDumpOnce.Do(startIdiomStatsWriter)
	}
	return func(mrb *MrbState, cc *callCache, a int, recv Value) int {
		c.hits.Add(1)
		prev := mrb.idiomCur
		mrb.idiomCur = int32(i + 1)
		defer func() { mrb.idiomCur = prev }()
		return inv(mrb, cc, a, recv)
	}
}

func startIdiomStatsWriter() {
	go func() {
		for {
			time.Sleep(2 * time.Second)
			writeIdiomStats()
		}
	}()
}

// countIdiomFallback records that the running entry handed its call to Ruby.
func (mrb *MrbState) countIdiomFallback() {
	if mrb.idiomCur > 0 {
		idiomCounters[mrb.idiomCur-1].fallbacks.Add(1)
	}
}

// IdiomStats reports the catalog's counters, busiest entry first: per entry
// the call sites that took it, its calls, and those that ran the Ruby method.
func IdiomStats() string {
	type row struct {
		name                   string
		sites, hits, fallbacks uint64
	}
	rows := make([]row, 0, len(callSiteIdioms))
	for i := range callSiteIdioms {
		c := &idiomCounters[i]
		rows = append(rows, row{callSiteIdioms[i].name, c.sites.Load(), c.hits.Load(), c.fallbacks.Load()})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].hits > rows[j].hits })
	var b strings.Builder
	fmt.Fprintf(&b, "%-62s %7s %12s %12s %7s\n", "idiom", "sites", "calls", "to Ruby", "in Go")
	for _, r := range rows {
		inGo := "-"
		if r.hits > 0 {
			inGo = fmt.Sprintf("%.1f%%", float64(r.hits-r.fallbacks)*100/float64(r.hits))
		}
		fmt.Fprintf(&b, "%-62s %7d %12d %12d %7s\n", r.name, r.sites, r.hits, r.fallbacks, inGo)
	}
	fmt.Fprintf(&b, "\nArel queries: %d by Go, %d by both (new shapes), %d by Ruby; %d shapes differed\n",
		arelCounts.fast.Load(), arelCounts.checked.Load(), arelCounts.ruby.Load(), arelCounts.differ.Load())
	arelStops.Range(func(k, n any) bool {
		fmt.Fprintf(&b, "  to Ruby at %s: %d\n", k, n.(*atomic.Uint64).Load())
		return true
	})
	fmt.Fprintf(&b, "Route helpers: %d paths by Go, %d by both (new shapes), %d by Ruby; %d shapes differed\n",
		urlCounts.fast.Load(), urlCounts.checked.Load(), urlCounts.ruby.Load(), urlCounts.differ.Load())
	fmt.Fprintf(&b, "Translations: %d by Go, %d by both (new keys), %d by Ruby; %d keys differed\n",
		trCounts.fast.Load(), trCounts.checked.Load(), trCounts.ruby.Load(), trCounts.differ.Load())
	fmt.Fprintf(&b, "Relations by Go: %d merges, %d wheres (%d by both), %d association loads without a scope, %d association scopes; %d differed\n",
		relCounts.merges.Load(), relCounts.wheres.Load(), relCounts.checked.Load(), relCounts.targets.Load(), relCounts.scopes.Load(), relCounts.differ.Load())
	if c := relPatched.Load(); c != nil {
		fmt.Fprintf(&b, "  to Ruby: %v is patched\n", c)
	}
	fmt.Fprintf(&b, "Query results: %d with known columns, %d with new ones\n", resCounts.hits.Load(), resCounts.made.Load())
	resStops.Range(func(k, n any) bool {
		fmt.Fprintf(&b, "  to Ruby, %s: %d\n", k, n.(*atomic.Uint64).Load())
		return true
	})
	return b.String()
}

func writeIdiomStats() {
	if idiomStatsPath == "" {
		return
	}
	tmp := idiomStatsPath + ".tmp"
	if os.WriteFile(tmp, []byte(IdiomStats()), 0o644) == nil {
		os.Rename(tmp, idiomStatsPath)
	}
}
