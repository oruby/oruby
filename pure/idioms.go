package pure

// The call-site idiom catalog: Rails methods that pure runs in Go.
//
// An entry names one Ruby method (or a few aliases of it) that Rails
// programs call often, and says when a call site may skip the Ruby body:
//
//   - recognizer and guard: is looks at the call site once, when its
//     cache is filled (receiver class, method owner, the method's own
//     bytecode for the "returns a constant" entries). The site
//     is refilled whenever the method or its class changes (redefinition,
//     include, a new singleton), so an app or gem that overrides the method
//     loses the fast path, never its own behaviour;
//   - Go body: one function per argument count (idiomCalls), which bytecode
//     (pickIdiomInvoker) and compiled code (aotEntry.idiom) both call;
//   - Ruby fallback: a body returns false for arguments it does not handle
//     (an unexpected type, a frozen buffer, a subclass), and the Ruby method
//     runs as an ordinary call;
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
	name    string
	parity  string   // the test that checks the Go body against the Ruby one
	methods []string // the names is may recognize
	// prepended is the module the gem itself prepends with the method; from
	// any other prepended module it is a patch
	prepended string
	is        func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool
	idiomCalls
}

// idiomCalls are an entry's Go bodies by argument count: the result, or
// false, with nothing changed, for a call that is Ruby's. An exception
// raised is in mrb.exc, with true. Calls with other counts run the Ruby
// method.
type idiomCalls struct {
	fn0      func(mrb *MrbState, recv Value) (Value, bool)
	fn1      func(mrb *MrbState, recv, a Value) (Value, bool)
	fn2      func(mrb *MrbState, recv, a, b Value) (Value, bool)
	fnN      func(mrb *MrbState, recv Value, args []Value) (Value, bool)
	min, max uint8 // fnN's counts, above 2
	// fnSplat: a call with a splat, recv.m(*args), whose arguments are in
	// one Array (bytecode only)
	fnSplat func(mrb *MrbState, recv Value, args []Value) (Value, bool)
	// fnKw: kwArgs (0 or 1) arguments and one literal keyword
	kwArgs uint8
	fnKw   func(mrb *MrbState, recv, a, key, val Value) (Value, bool)
	// fnPairs: any arguments and literal keywords (key, value, ...), where
	// fnKw does not fit
	fnPairs func(mrb *MrbState, recv Value, args, pairs []Value) (Value, bool)
}

// callSiteIdioms is the catalog. An entry's index + 1 is its number in
// aotEntry.idiom, for calls from compiled code, and in idiomFns.
// (filled in init: the bodies reach pickIdiom through the VM)
var callSiteIdioms []callSiteIdiom

// idiomCaptured in aotEntry.idiom is no entry of the catalog: a method that
// returns aotEntry.captured.
const idiomCaptured = 255

// idiomFns holds the entries' bodies by number; 0 and idiomCaptured have none.
var idiomFns [256]idiomCalls

func init() {
	callSiteIdioms = []callSiteIdiom{
		{name: "actionview: OutputBuffer#safe_append=, #safe_concat", parity: "TestErbFastOutputBuffer", methods: []string{"safe_append=", "safe_concat"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.outBufCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbSafeAppend}},
		{name: "actionview: OutputBuffer#<<, #concat, #append=", parity: "TestErbFastOutputBuffer", methods: []string{"<<", "concat", "append="},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.outBufCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbBufAppend}},
		{name: "actionview: OutputBuffer#safe_expr_append=", parity: "TestErbFastOutputBuffer", methods: []string{"safe_expr_append="},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.outBufCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbSafeExprAppend}},
		{name: "activesupport: String#blank?", parity: "TestStrBlankAndConcurrentMapFast", methods: []string{"blank?"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				_, ok := mrb.stringClass.iv.get(ef.symBlankRe)
				return ok && s.cls == mrb.stringClass
			},
			idiomCalls: idiomCalls{fn0: (*MrbState).erbStrBlank}},
		{name: "activesupport: String#present?", parity: "TestRailsHeaderWritesAndStringHelpersFast", methods: []string{"present?"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				_, ok := mrb.stringClass.iv.get(ef.symBlankRe)
				_, patched := methodOverridden(mrb.stringClass, ef.symBlankQ) // it calls blank?
				return ok && s.cls == mrb.stringClass && !patched
			},
			idiomCalls: idiomCalls{fn0: (*MrbState).erbStrPresent}},
		{name: "activesupport: String#html_safe? (returns false)", parity: "TestErbFastOutputBuffer", methods: []string{"html_safe?"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return s.cls == mrb.stringClass && s.irepConst(false)
			},
			idiomCalls: idiomCalls{fn0: func(mrb *MrbState, recv Value) (Value, bool) { return falseValue, true }}},
		{name: "activesupport: String#html_safe", parity: "TestRailsHeaderWritesAndStringHelpersFast", methods: []string{"html_safe"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return s.cls == mrb.stringClass && ef.safeBufCls != nil
			},
			idiomCalls: idiomCalls{fn0: (*MrbState).erbStrHtmlSafe}},
		{name: "activesupport: NilClass#present? (returns false)", parity: "TestRailsRequestHeadersAndPredicatesFast", methods: []string{"present?"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return s.cls == mrb.nilClass && s.irepConst(false)
			},
			idiomCalls: idiomCalls{fn0: func(mrb *MrbState, recv Value) (Value, bool) { return falseValue, true }}},
		{name: "activesupport: SafeBuffer#html_safe? (returns true)", parity: "TestRailsRequestHeadersAndPredicatesFast", methods: []string{"html_safe?"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return s.cls == ef.safeBufCls && s.irepConst(true)
			},
			idiomCalls: idiomCalls{fn0: func(mrb *MrbState, recv Value) (Value, bool) { return trueValue, true }}},
		{name: "erb: ERB::Util.unwrapped_html_escape", parity: "TestErbFastOutputBuffer", methods: []string{"unwrapped_html_escape"},
			prepended:  "ActiveSupport::CoreExt::ERBUtil",
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.erbUtilSC },
			idiomCalls: idiomCalls{fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.erbUnwrappedEscape(a) }}},
		{name: "erb: ERB::Util.xml_name_escape", parity: "TestRailsHeaderWritesAndStringHelpersFast", methods: []string{"xml_name_escape"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.erbUtilSC },
			idiomCalls: idiomCalls{fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.erbXmlNameEscape(a) }}},
		{name: "i18n: I18n::Config::...#owned_by?", parity: "TestErbFastI18n", methods: []string{"owned_by?"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.i18nProxyCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbI18nProxyOwnedBy}},
		{name: "actionpack: Request#get_header", parity: "TestRailsRequestHeadersAndPredicatesFast", methods: []string{"get_header"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return s.cls == ef.adRequestCls || s.cls == ef.rackRequestCls
			},
			idiomCalls: idiomCalls{fn1: (*MrbState).erbReqGetHeader}},
		{name: "actionpack: Request#set_header", parity: "TestRailsHeaderWritesAndStringHelpersFast", methods: []string{"set_header"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.adRequestCls },
			idiomCalls: idiomCalls{fn2: (*MrbState).erbReqSetHeader}},
		{name: "actionpack: Request#fetch_header", parity: "TestRailsHeaderWritesAndStringHelpersFast", methods: []string{"fetch_header"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.adRequestCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbReqFetchHeader}},
		{name: "rack: Rack::Headers#[]", parity: "TestRailsRequestHeadersAndPredicatesFast", methods: []string{"[]"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.rackHeadersCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbRackHeadersGet}},
		{name: "rack: Rack::Headers#[]=", parity: "TestRailsHeaderWritesAndStringHelpersFast", methods: []string{"[]="},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.rackHeadersCls },
			idiomCalls: idiomCalls{fn2: (*MrbState).erbRackHeadersSet}},
		{name: "rack: Rack::Headers#downcase_key", parity: "TestRailsHeaderWritesAndStringHelpersFast", methods: []string{"downcase_key"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.rackHeadersCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbRackHeadersDowncaseKey}},
		{name: "concurrent-ruby: Concurrent::Map#[], #get", parity: "TestStrBlankAndConcurrentMapFast", methods: []string{"[]", "get"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.concurrentMapCls },
			idiomCalls: idiomCalls{fn1: (*MrbState).erbConcurrentMapGet}},
		{name: "concurrent-ruby: Concurrent::Map#[]=, #put", parity: "TestStrBlankAndConcurrentMapFast", methods: []string{"[]=", "put"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.concurrentMapCls },
			idiomCalls: idiomCalls{fn2: (*MrbState).erbConcurrentMapSet}},
		{name: "actionview: TagBuilder#tag_options", parity: "TestErbFastTagBuilderAndRequestForgeryProtection", methods: []string{"tag_options"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.tagBuilderCls },
			idiomCalls: idiomCalls{
				fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.erbTagOptions(a, trueValue) },
				fn2: func(mrb *MrbState, recv, a, b Value) (Value, bool) { return mrb.erbTagOptions(a, b) },
			}},
		{name: "actionview: TagBuilder#tag_option", parity: "TestErbFastTagBuilderAndRequestForgeryProtection", methods: []string{"tag_option"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.tagBuilderCls },
			idiomCalls: idiomCalls{min: 3, max: 3, fnN: func(mrb *MrbState, recv Value, args []Value) (Value, bool) {
				return mrb.erbTagOption(args[0], args[1], args[2])
			}}},
		{name: "actionview: TagBuilder#content_tag_string", parity: "TestErbFastTagBuilderAndRequestForgeryProtection", methods: []string{"content_tag_string"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.tagBuilderCls },
			idiomCalls: idiomCalls{min: 3, max: 4, fnN: func(mrb *MrbState, recv Value, args []Value) (Value, bool) {
				escape := trueValue
				if len(args) == 4 {
					escape = args[3]
				}
				return mrb.erbContentTagString(args[0], args[1], args[2], escape)
			}}},
		{name: "actionview: TagBuilder#self_closing_tag_string", parity: "TestErbFastTagBuilderAndRequestForgeryProtection", methods: []string{"self_closing_tag_string"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.tagBuilderCls },
			idiomCalls: idiomCalls{
				fn2: func(mrb *MrbState, recv, a, b Value) (Value, bool) { return mrb.erbSelfClosingTagString([]Value{a, b}) },
				min: 3, max: 4, fnN: func(mrb *MrbState, recv Value, args []Value) (Value, bool) { return mrb.erbSelfClosingTagString(args) },
			}},
		{name: "actionview: TagHelper.ensure_valid_html5_tag_name", parity: "TestErbFastTagBuilderAndRequestForgeryProtection", methods: []string{"ensure_valid_html5_tag_name"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return ef.tagHelperMod != nil && (s.cls == ef.tagHelperSC || s.definedIn(ef.tagHelperMod))
			},
			idiomCalls: idiomCalls{fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.erbEnsureValidHtml5TagName(a) }}},
		{name: "actionpack: RequestForgeryProtection#xor_byte_strings", parity: "TestErbFastTagBuilderAndRequestForgeryProtection", methods: []string{"xor_byte_strings"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.definedIn(ef.rfpMod) },
			idiomCalls: idiomCalls{fn2: func(mrb *MrbState, recv, a, b Value) (Value, bool) { return mrb.erbXorByteStrings(a, b) }}},
		{name: "i18n: I18n.config", parity: "TestErbFastI18n", methods: []string{"config"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.i18nSC },
			idiomCalls: idiomCalls{fn0: func(mrb *MrbState, recv Value) (Value, bool) { return mrb.erbI18nConfig() }}},
		{name: "i18n: I18n.normalize_key", parity: "TestErbFastI18n", methods: []string{"normalize_key"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.i18nSC },
			idiomCalls: idiomCalls{fn2: func(mrb *MrbState, recv, a, b Value) (Value, bool) { return mrb.erbI18nNormalizeKey(a, b) }}},
		{name: "i18n: I18n.normalize_keys", parity: "TestErbFastI18n", methods: []string{"normalize_keys"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.i18nSC },
			idiomCalls: idiomCalls{min: 3, max: 4, fnN: func(mrb *MrbState, recv Value, args []Value) (Value, bool) { return mrb.erbI18nNormalizeKeys(args) }}},
		{name: "i18n: I18n::Backend::Simple::Implementation#lookup", parity: "TestErbFastI18n", methods: []string{"lookup"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.definedIn(ef.i18nSimpleMod) },
			idiomCalls: idiomCalls{
				fn2: func(mrb *MrbState, recv, a, b Value) (Value, bool) {
					return mrb.erbI18nSimpleLookup(recv, []Value{a, b})
				},
				min: 3, max: 4, fnN: (*MrbState).erbI18nSimpleLookup,
			}},
		{name: "i18n: I18n::Backend::Base#translate", parity: "TestErbFastTranslateHashResponseCamelize", methods: []string{"translate"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.definedIn(ef.i18nBackendBaseMod) },
			idiomCalls: idiomCalls{
				fn2: func(mrb *MrbState, recv, a, b Value) (Value, bool) {
					return mrb.erbI18nBackendTranslate(recv, []Value{a, b})
				},
				min: 3, max: 3, fnN: (*MrbState).erbI18nBackendTranslate,
			}},
		{name: "activesupport: Hash#stringify_keys", parity: "TestErbFastTranslateHashResponseCamelize", methods: []string{"stringify_keys"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == mrb.hashClass },
			idiomCalls: idiomCalls{fn0: (*MrbState).erbHashStringifyKeys}},
		{name: "activesupport: Hash#symbolize_keys, #to_options", parity: "TestErbFastTranslateHashResponseCamelize", methods: []string{"symbolize_keys", "to_options"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == mrb.hashClass },
			idiomCalls: idiomCalls{fn0: (*MrbState).erbHashSymbolizeKeys}},
		{name: "actionpack: Response#parse_content_type", parity: "TestErbFastTranslateHashResponseCamelize", methods: []string{"parse_content_type"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.adResponseCls },
			idiomCalls: idiomCalls{fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.erbParseContentType(a) }}},
		{name: "activesupport: Inflector#camelize", parity: "TestErbFastTranslateHashResponseCamelize", methods: []string{"camelize"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return ef.inflectorMod != nil && (s.cls == ef.inflectorSC || s.definedIn(ef.inflectorMod))
			},
			idiomCalls: idiomCalls{
				fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.erbCamelize(a, trueValue) },
				fn2: func(mrb *MrbState, recv, a, b Value) (Value, bool) { return mrb.erbCamelize(a, b) },
			}},
		{name: "activerecord: Arel::Visitors::ToSql#compile", parity: "TestArelCompileParity", methods: []string{"compile"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.arelPickable(s.owner) },
			idiomCalls: idiomCalls{fn2: (*MrbState).arelCompile}},
		{name: "actionpack: UrlHelper#call (*_path)", parity: "TestURLHelperParity", methods: []string{"call"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.urlPickable(s.cls, s.owner) },
			idiomCalls: idiomCalls{min: 5, max: 5, fnN: (*MrbState).urlHelperCall}},
		{name: "i18n: TranslationHelper#t (plain)", parity: "TestTranslateParity", methods: []string{"t"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.trPickable(s, true) },
			idiomCalls: trCalls("t", true)},
		{name: "i18n: TranslationHelper#translate (plain)", parity: "TestTranslateParity", methods: []string{"translate"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.trPickable(s, true) },
			idiomCalls: trCalls("translate", true)},
		{name: "i18n: I18n.t (plain)", parity: "TestTranslateParity", methods: []string{"t"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.trPickable(s, false) },
			idiomCalls: trCalls("t", false)},
		{name: "i18n: I18n.translate (plain)", parity: "TestTranslateParity", methods: []string{"translate"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.trPickable(s, false) },
			idiomCalls: trCalls("translate", false)},
		{name: "activerecord: Relation::Merger#merge", parity: "TestRelationParity", methods: []string{"merge"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.relRefresh() && s.cls == mrb.rel.merger && s.definedIn(s.cls)
			},
			idiomCalls: idiomCalls{fn0: (*MrbState).relMergeCall}},
		{name: "activerecord: QueryMethods#build_where_clause", parity: "TestRelationParity", methods: []string{"build_where_clause"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.relRefresh() && s.definedIn(mrb.rel.queryMethods)
			},
			idiomCalls: idiomCalls{
				fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.relWhereCall(recv, a, nilValue) },
				fn2: (*MrbState).relWhereCall,
			}},
		{name: "activerecord: Association#find_target (plain)", parity: "TestRelationParity", methods: []string{"find_target"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.relRefresh() && (s.definedIn(mrb.rel.association) || s.definedIn(mrb.rel.singular))
			},
			idiomCalls: idiomCalls{
				fn0: func(mrb *MrbState, recv Value) (Value, bool) { return mrb.relFindTargetCall(recv, undefValue) },
				fnKw: func(mrb *MrbState, recv, _, key, val Value) (Value, bool) {
					if key != mrb.rel.asyncKey {
						return nilValue, false
					}
					return mrb.relFindTargetCall(recv, val)
				},
			}},
		{name: "activerecord: Association#scope", parity: "TestRelationParity", methods: []string{"scope"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.relRefresh() && (s.definedIn(mrb.rel.association) || s.definedIn(mrb.rel.collection))
			},
			idiomCalls: idiomCalls{
				fn0: (*MrbState).relScopeCall,
				fn1: func(mrb *MrbState, recv, routes Value) (Value, bool) { return mrb.relScopeCall(recv) },
			}},
		{name: "activerecord: AssociationScope#scope (one step)", parity: "TestAssociationScopeParity", methods: []string{"scope"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.relRefresh() && s.cls == mrb.rel.scopeBuilder && s.definedIn(s.cls) && mrb.rel.runtimeRefl != nil
			},
			idiomCalls: idiomCalls{
				fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.relBuildScopeCall(recv, a, nilValue) },
				fn2: (*MrbState).relBuildScopeCall,
			}},
		{name: "activerecord: Association#skip_statement_cache?", parity: "TestRelationParity", methods: []string{"skip_statement_cache?"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.relRefresh() && s.definedIn(mrb.rel.association)
			},
			idiomCalls: idiomCalls{fn1: func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.relSkipCacheCall(a) }}},
		{name: "activerecord: PostgreSQL cast_result", parity: "TestCastResultParity", methods: []string{"cast_result"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.resPickable(s.owner) },
			idiomCalls: idiomCalls{fn1: (*MrbState).resCastCall}},
		{name: "activerecord: Relation#pluck from the query cache", parity: "TestRepeatedPluckParity", methods: []string{"pluck"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.pluckPickable(s.owner) },
			idiomCalls: idiomCalls{
				fn1:     func(mrb *MrbState, recv, a Value) (Value, bool) { return mrb.pluckCallGo(recv, []Value{a}) },
				fn2:     func(mrb *MrbState, recv, a, b Value) (Value, bool) { return mrb.pluckCallGo(recv, []Value{a, b}) },
				min:     3,
				max:     8,
				fnN:     (*MrbState).pluckCallGo,
				fnSplat: (*MrbState).pluckCallGo,
			}},
		{name: "activerecord: Associations#association (known)", parity: "TestRecordParity", methods: []string{"association"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.recordsRefresh() && s.definedIn(mrb.record.associations)
			},
			idiomCalls: idiomCalls{fn1: (*MrbState).recordAssociation}},
		{name: "activerecord: deprecated_associations_api_guard", parity: "TestRecordParity", methods: []string{"deprecated_associations_api_guard"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.recordsRefresh() && s.definedIn(mrb.record.associations)
			},
			idiomCalls: idiomCalls{fn2: (*MrbState).recordGuard}},
		{name: "activerecord: SingularAssociation#reader (loaded)", parity: "TestRecordParity", methods: []string{"reader"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.recordsRefresh() && (s.cls == mrb.record.belongsTo || s.cls == mrb.record.hasOne) && s.definedIn(mrb.record.singular)
			},
			idiomCalls: idiomCalls{fn0: (*MrbState).recordReader}},
		{name: "activerecord: _read_attribute, _read_attribute!", parity: "TestRecordParity", methods: []string{"_read_attribute", "_read_attribute!"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.recordsRefresh() && s.definedIn(mrb.record.read)
			},
			idiomCalls: idiomCalls{fn1: (*MrbState).recordRead}},
		{name: "activerecord: _read_attribute_at!", parity: "TestRecordParity", methods: []string{"_read_attribute_at!"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.recordsRefresh() && mrb.record.slots && s.definedIn(mrb.record.read)
			},
			idiomCalls: idiomCalls{fn1: (*MrbState).recordReadAt}},
		{name: "activemodel: fetch_value, fetch_value!", parity: "TestRecordParity", methods: []string{"fetch_value", "fetch_value!"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.recordsRefresh() && s.cls == mrb.record.set && s.definedIn(s.cls)
			},
			idiomCalls: idiomCalls{fn1: (*MrbState).recordFetch}},
		{name: "activerecord: record.attributes", parity: "TestRecordParity", methods: []string{"attributes"},
			is: func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool {
				return mrb.recordsRefresh() && s.definedIn(mrb.record.methods)
			},
			idiomCalls: idiomCalls{fn0: (*MrbState).recordAttributes}},
		{name: "actionview: image_tag (remembered)", parity: "TestAssetParity", methods: []string{"image_tag"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.assetPickable(s, assetImage) },
			idiomCalls: assetCalls("image_tag", assetImage)},
		{name: "actionview: stylesheet_link_tag (remembered)", parity: "TestAssetParity", methods: []string{"stylesheet_link_tag"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.assetPickable(s, assetStylesheet) },
			idiomCalls: assetCalls("stylesheet_link_tag", assetStylesheet)},
		{name: "actionview: asset_path (remembered)", parity: "TestAssetParity", methods: []string{"asset_path", "path_to_asset"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.assetPickable(s, assetPathOf) },
			idiomCalls: assetCalls("asset_path", assetPathOf)},
		{name: "importmap-rails: javascript_importmap_tags (remembered)", parity: "TestAssetParity", methods: []string{"javascript_importmap_tags"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.assetPickable(s, assetImportmap) },
			idiomCalls: assetCalls("javascript_importmap_tags", assetImportmap)},
		{name: "actionpack: signed and encrypted cookie jars' []", parity: "TestCookieJarParity", methods: []string{"[]"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.cookiePickable(s.cls, s.owner) },
			idiomCalls: idiomCalls{fn1: (*MrbState).cookieRead}},
		{name: "actionpack: signed and encrypted cookie jars' []=", parity: "TestCookieJarParity", methods: []string{"[]="},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.cookiePickable(s.cls, s.owner) },
			idiomCalls: idiomCalls{fn2: (*MrbState).cookieWrite}},
		{name: "rack: Utils.parse_cookies_header", parity: "TestCookieJarParity", methods: []string{"parse_cookies_header"},
			is:         func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return mrb.cookieHeaderPickable(s.owner) },
			idiomCalls: idiomCalls{fn1: (*MrbState).cookieHeader}},
	}
	if len(callSiteIdioms) >= idiomCaptured {
		panic("too many call-site idioms")
	}
	idiomCounters = make([]idiomCounter, len(callSiteIdioms))
	idiomInvokers = make([]idiomInvoker, len(callSiteIdioms))
	for i := range callSiteIdioms {
		idiomFns[i+1] = callSiteIdioms[i].idiomCalls
		idiomInvokers[i] = callSiteIdioms[i].invokers()
	}
}

// internIdioms collects the entries by method name: most calls are for other
// names, and a name has a few entries at most. idiomBits has the same names
// as a set of bits by symbol.
func (e *erbFastState) internIdioms(mrb *MrbState) {
	e.idiomsByName = map[MrbSym][]uint8{}
	for i := range callSiteIdioms {
		if idiomSkipped(callSiteIdioms[i].name) {
			continue
		}
		for _, name := range callSiteIdioms[i].methods {
			m := mrb.Intern(name)
			e.idiomsByName[m] = append(e.idiomsByName[m], uint8(i))
			if w := int(m >> 6); w >= len(e.idiomBits) {
				e.idiomBits = append(e.idiomBits, make([]uint64, w+1-len(e.idiomBits))...)
			}
			e.idiomBits[m>>6] |= 1 << (m & 63)
		}
	}
}

// idiomName reports whether an entry has a method named mid (true for all
// until the names are known).
func (mrb *MrbState) idiomName(mid MrbSym) bool {
	ef := &mrb.erbFast
	if !ef.init {
		return true
	}
	w := int(mid >> 6)
	return w < len(ef.idiomBits) && ef.idiomBits[w]&(1<<(mid&63)) != 0
}

// pickIdiom returns the number of the entry that stands in for method m,
// found under name mid for receivers of class cls, or 0.
func (mrb *MrbState) pickIdiom(cls *RClass, mid MrbSym, m Method) uint8 {
	if !mrb.idiomName(mid) || cls == nil || !m.Defined() || (m.Proc == nil || m.Proc.irep == nil) && m.aot == nil || idiomsOff {
		return 0
	}
	ef := &mrb.erbFast
	ef.refresh(mrb)
	entries := ef.idiomsByName[mid]
	if len(entries) == 0 {
		return 0
	}
	// the site passes through a func value, so a local would escape: the
	// state's scratch site, or a new one when a recognizer re-enters
	s := &mrb.idiomSiteBuf
	if mrb.idiomSiteBusy {
		s = new(idiomSite)
	} else {
		mrb.idiomSiteBusy = true
		defer func() { mrb.idiomSiteBusy = false; mrb.idiomSiteBuf = idiomSite{} }()
	}
	*s = idiomSite{cls: cls, owner: methodClass(cls, mid), mid: mid, m: m}
	for _, i := range entries {
		if e := &callSiteIdioms[i]; e.is(mrb, ef, s) {
			if by, over := methodOverridden(cls, mid); over && (by == nil || e.prepended == "" || mrb.ClassName(by) != e.prepended) {
				return 0 // an app's or gem's own version: no Go body stands in for it
			}
			return i + 1
		}
	}
	return 0
}

// pickIdiomInvoker chooses a catalog entry's Go body for a bytecode call
// site being filled, or nil for the ordinary call.
func (mrb *MrbState) pickIdiomInvoker(cls *RClass, kind int, mid MrbSym, cc uint16, withBlock bool, m Method) invoker {
	if withBlock || m.Vis != VisPublic && kind != sendSelf {
		return nil
	}
	n := mrb.pickIdiom(cls, mid, m)
	if n == 0 {
		return nil
	}
	i := int(n - 1)
	inv := idiomInvokers[i].forArgs(&callSiteIdioms[i].idiomCalls, cc)
	if inv != nil && idiomCounting {
		return countedIdiom(i, inv)
	}
	return inv
}

// idiomInvoker holds the invokers of an entry's bodies, made once.
type idiomInvoker struct{ inv0, inv1, inv2, invN, invKw, invPairs, invSplat invoker }

var idiomInvokers []idiomInvoker

// forArgs is the invoker for a send with argument field cc (nil: none).
func (v *idiomInvoker) forArgs(c *idiomCalls, cc uint16) invoker {
	switch {
	case cc == 0:
		return v.inv0
	case cc == 1:
		return v.inv1
	case cc == 2:
		return v.inv2
	case cc == callMaxArgs:
		return v.invSplat
	case cc >= uint16(c.min) && cc <= uint16(c.max):
		return v.invN
	case cc == uint16(c.kwArgs)|1<<4 && v.invKw != nil:
		return v.invKw
	case cc>>4 != 0 && cc>>4 != callMaxArgs && cc&0xf != callMaxArgs:
		return v.invPairs
	}
	return nil
}

func (c idiomCalls) invokers() (v idiomInvoker) {
	if fn := c.fn0; fn != nil {
		v.inv0 = func(mrb *MrbState, cc *callCache, a int, recv Value) int {
			res, ok := fn(mrb, recv)
			if !ok {
				return fallbackIdiom(mrb, cc, a, recv)
			}
			return mrb.idiomDone(a, res)
		}
	}
	if fn := c.fn1; fn != nil {
		v.inv1 = func(mrb *MrbState, cc *callCache, a int, recv Value) int {
			res, ok := fn(mrb, recv, mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a+1])
			if !ok {
				return fallbackIdiom(mrb, cc, a, recv)
			}
			return mrb.idiomDone(a, res)
		}
	}
	if fn := c.fn2; fn != nil {
		v.inv2 = func(mrb *MrbState, cc *callCache, a int, recv Value) int {
			base := mrb.c.cis[mrb.c.ci].base + a
			res, ok := fn(mrb, recv, mrb.c.stack[base+1], mrb.c.stack[base+2])
			if !ok {
				return fallbackIdiom(mrb, cc, a, recv)
			}
			return mrb.idiomDone(a, res)
		}
	}
	if fn := c.fnN; fn != nil {
		v.invN = func(mrb *MrbState, cc *callCache, a int, recv Value) int {
			base := mrb.c.cis[mrb.c.ci].base + a
			res, ok := fn(mrb, recv, mrb.c.stack[base+1:base+1+int(cc.argc)])
			if !ok {
				return fallbackIdiom(mrb, cc, a, recv)
			}
			return mrb.idiomDone(a, res)
		}
	}
	if fn := c.fnSplat; fn != nil {
		v.invSplat = func(mrb *MrbState, cc *callCache, a int, recv Value) int {
			list := mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a+1]
			if list.Type() != MrbTTArray {
				return fallbackIdiomKw(mrb, cc, a)
			}
			res, ok := fn(mrb, recv, list.ary().slice())
			if !ok {
				return fallbackIdiomKw(mrb, cc, a)
			}
			return mrb.idiomDone(a, res)
		}
	}
	if fn, n := c.fnKw, int(c.kwArgs); fn != nil {
		v.invKw = func(mrb *MrbState, cc *callCache, a int, recv Value) int {
			regs := mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a:]
			arg := undefValue
			if n == 1 {
				arg = regs[1]
			}
			res, ok := fn(mrb, recv, arg, regs[n+1], regs[n+2])
			if !ok {
				return fallbackIdiomKw(mrb, cc, a)
			}
			return mrb.idiomDone(a, res)
		}
	}
	if fn := c.fnPairs; fn != nil {
		v.invPairs = func(mrb *MrbState, cc *callCache, a int, recv Value) int {
			regs := mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a+1:]
			n := int(cc.argc & 0xf)
			res, ok := fn(mrb, recv, regs[:n], regs[n:n+2*int(cc.argc>>4)])
			if !ok {
				return fallbackIdiomKw(mrb, cc, a)
			}
			return mrb.idiomDone(a, res)
		}
	}
	return v
}

// idiomDone ends a call at register a that Go answered with v.
func (mrb *MrbState) idiomDone(a int, v Value) int {
	if mrb.exc != nil {
		return stRaise
	}
	mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
	return stNext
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
// run is in mrb.idiomCur, where fallbackIdiom counts a fallback.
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
	fmt.Fprintf(&b, "Route helpers: %d paths by Go (%d with a host), %d by both (new shapes or hosts), %d by Ruby; %d shapes differed\n",
		urlCounts.fast.Load(), urlCounts.full.Load(), urlCounts.checked.Load(), urlCounts.ruby.Load(), urlCounts.differ.Load())
	fmt.Fprintf(&b, "Translations: %d by Go, %d by both (new keys), %d by Ruby; %d keys differed\n",
		trCounts.fast.Load(), trCounts.checked.Load(), trCounts.ruby.Load(), trCounts.differ.Load())
	fmt.Fprintf(&b, "Relations by Go: %d merges, %d wheres (%d by both), %d association loads without a scope, %d association scopes; %d differed\n",
		relCounts.merges.Load(), relCounts.wheres.Load(), relCounts.checked.Load(), relCounts.targets.Load(), relCounts.scopes.Load(), relCounts.differ.Load())
	if c := relPatched.Load(); c != nil {
		fmt.Fprintf(&b, "  to Ruby: %v is patched\n", c)
	}
	fmt.Fprintf(&b, "Repeated plucks: %d by Go, %d shapes learned, %d not in the query cache; %d shapes differed\n",
		pluckCounts.hits.Load(), pluckCounts.learned.Load(), pluckCounts.missed.Load(), pluckCounts.differ.Load())
	fmt.Fprintf(&b, "Records by Go: %d associations, %d readers, %d attribute reads, %d casts, %d attribute hashes\n",
		recordCounts.associations.Load(), recordCounts.readers.Load(), recordCounts.reads.Load(), recordCounts.casts.Load(), recordCounts.hashes.Load())
	fmt.Fprintf(&b, "Asset tags: %d remembered, %d learned, %d by Ruby; %d differed\n",
		assetCounts.hits.Load(), assetCounts.learned.Load(), assetCounts.ruby.Load(), assetCounts.differ.Load())
	assetStops.Range(func(k, n any) bool {
		fmt.Fprintf(&b, "  to Ruby, %s: %d\n", k, n.(*atomic.Uint64).Load())
		return true
	})
	fmt.Fprintf(&b, "Cookies by Go: %d, %d read and %d written; %d by Ruby\n",
		cookieCounts.reads.Load()+cookieCounts.writes.Load(), cookieCounts.reads.Load(), cookieCounts.writes.Load(), cookieCounts.ruby.Load())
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
