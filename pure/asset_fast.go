package pure

// Asset tags, remembered: image_tag, stylesheet_link_tag,
// javascript_importmap_tags and asset_path give the same text for the same
// arguments on every request, through hundreds of small methods (and the
// importmap tags through a hundred tags). Ruby answers a call; when the same
// call comes again its answer is kept, and given from then on for as long as
// everything it depends on is the same. That is the key:
//
//   - the helper and its arguments;
//   - asset_host and relative_url_root of the view's config, the loading and
//     decoding defaults of images, and the like settings of stylesheets;
//   - Propshaft's static resolver (a precompiled manifest, read once), or the
//     importmap's own cache of its JSON and preloads, as the objects they
//     are: a new one is another key;
//   - for stylesheets, which add themselves to the Link header, that header
//     before the call. The header after it is part of the answer.
//
// Ruby runs what is not such a case: a dynamic resolver (development), a
// host that is a Proc, has a %d or takes the request's protocol, nonces,
// integrity, early hints, arguments that are other objects, and any of these
// helpers that the application or another gem (Sprockets) defines again.
//
// A call is kept when it is seen the second time, so that tags with a
// different text for each record do not fill the memory.
//
// Port of: nothing; the inputs are those of actionview 8.1 and 8.2
// asset_tag_helper.rb and asset_url_helper.rb, propshaft 1.0-1.3 helper.rb
// and resolver/static.rb, importmap-rails 2.0-2.2 importmap_tags_helper.rb
// and map.rb.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/maphash"
	"os"
	"sync"
	"sync/atomic"

	"github.com/oruby/oruby/ibis/railsparts"
)

const (
	assetMaxKey   = 1 << 10
	assetMaxMemos = 1 << 11
	assetMaxSeen  = 1 << 13
	assetMaxBytes = 4 << 20
)

// assetCheckAll (ORUBY_ASSETS_CHECK=1) runs Ruby for every call and compares.
var assetCheckAll = os.Getenv("ORUBY_ASSETS_CHECK") == "1"

var assetCounts struct{ hits, learned, ruby, differ atomic.Uint64 }

// assetStops counts what left a call to Ruby.
var assetStops sync.Map // string to *atomic.Uint64

// assetMemo is an answer: text is a String of its own, in assetState.roots.
type assetMemo struct {
	text   Value
	safe   bool   // a SafeBuffer
	linked bool   // it set the Link header
	link   string // to this
}

type assetState struct {
	init        bool
	constSerial uint32
	ok          bool

	tags, urls, tagHelper, safety, propshaft, static, assembly, importmaps, importmap, rails *RClass

	guard classGuard
	views map[*RClass]relClass
	maps  map[*RClass]relClass
	seed  maphash.Seed
	seen  map[uint64]struct{}
	memos map[string]assetMemo
	size  int
	// roots are GC roots: the memos' texts, and the objects whose identity
	// is in a key.
	roots  []Value
	rooted map[Value]struct{}

	viewMethods, mapMethods []MrbSym

	config, assetHost, relativeRoot, parent, request, response, sending, headers, aref, aset, getHeader, nonce,
	imageLoading, imageDecoding, preloadLinks, mediaDefault, autoNonce, application, assets, resolver, loadPath, cachedAssets, knowsApp, byType,
	importmapM, cacheM, cacheIV, computePath MrbSym
	appName, allName, protocolKey, hostKey, integrityKey, nonceKey Value
}

// assetCall is one of the helpers.
type assetCall uint8

const (
	assetImage assetCall = iota + 1
	assetStylesheet
	assetPathOf
	assetImportmap
)

func (st *assetState) refresh(mrb *MrbState) bool {
	if st.init && st.constSerial == mrb.constSerial {
		return st.ok
	}
	if !st.init {
		st.init = true
		st.seed = maphash.MakeSeed()
		mrb.internAll([]symName{
			{&st.config, "config"}, {&st.assetHost, "asset_host"}, {&st.relativeRoot, "relative_url_root"}, {&st.parent, "@parent"},
			{&st.request, "request"}, {&st.response, "response"}, {&st.sending, "sending?"}, {&st.headers, "headers"}, {&st.aref, "[]"}, {&st.aset, "[]="},
			{&st.getHeader, "get_header"}, {&st.nonce, "content_security_policy_nonce"}, {&st.imageLoading, "image_loading"}, {&st.imageDecoding, "image_decoding"},
			{&st.preloadLinks, "preload_links_header"}, {&st.mediaDefault, "apply_stylesheet_media_default"}, {&st.autoNonce, "auto_include_nonce_for_styles"},
			{&st.application, "@application"}, {&st.assets, "@assets"}, {&st.resolver, "@resolver"}, {&st.loadPath, "@load_path"},
			{&st.cachedAssets, "@cached_assets_by_path"}, {&st.knowsApp, "@knows_app_assets"}, {&st.byType, "@logical_paths_by_content_type"}, {&st.importmapM, "importmap"}, {&st.cacheM, "cache"},
			{&st.cacheIV, "@cache"}, {&st.computePath, "compute_asset_path"},
		})
		sym := func(n string) Value { return SymbolValue(mrb.Intern(n)) }
		st.appName, st.allName, st.protocolKey, st.hostKey, st.integrityKey, st.nonceKey =
			sym("app"), sym("all"), sym("protocol"), sym("host"), sym("integrity"), sym("nonce")
		for _, n := range []string{"image_tag", "stylesheet_link_tag", "asset_path", "path_to_asset", "stylesheet_path", "path_to_stylesheet",
			"image_path", "path_to_image", "compute_asset_extname", "compute_asset_path", "public_compute_asset_path", "compute_asset_host",
			"check_for_image_tag_errors", "resolve_asset_source", "extract_dimensions", "send_preload_links_header", "image_loading", "image_decoding",
			"preload_links_header", "apply_stylesheet_media_default", "auto_include_nonce_for_styles", "tag", "tag_builder", "safe_join"} {
			st.viewMethods = append(st.viewMethods, mrb.Intern(n))
		}
		for _, n := range []string{"javascript_importmap_tags", "javascript_inline_importmap_tag", "javascript_import_module_tag",
			"javascript_importmap_module_preload_tags", "tag", "tag_builder", "safe_join"} {
			st.mapMethods = append(st.mapMethods, mrb.Intern(n))
		}
	}
	st.constSerial = mrb.constSerial
	st.ok = false
	st.guard.reset()
	st.views, st.maps = nil, nil
	if _, ok := railsPart(railsparts.Assets, mrb.railsVersion("ActionView::VERSION") == 81); !ok {
		return false
	}
	get := func(n string) *RClass { c, _ := resolveSnapshotOwner(mrb, n); return c }
	const helpers = "ActionView::Helpers::"
	st.tags, st.urls, st.tagHelper, st.safety = get(helpers+"AssetTagHelper"), get(helpers+"AssetUrlHelper"), get(helpers+"TagHelper"), get(helpers+"OutputSafetyHelper")
	builder := get(helpers + "TagHelper::TagBuilder")
	if st.tags == nil || st.urls == nil || st.tagHelper == nil || st.safety == nil || builder == nil {
		return false
	}
	for _, c := range []*RClass{st.tags, st.urls, st.tagHelper, st.safety} {
		st.guard.addMethods(c, st.viewMethods...)
	}
	st.guard.addMethods(builder, mrb.Intern("tag_options"), mrb.Intern("tag_option"), mrb.Intern("tag_string"), mrb.Intern("content_tag_string"),
		mrb.Intern("self_closing_tag_string"))
	st.rails = get("Rails")
	st.propshaft, st.static, st.assembly, st.importmaps, st.importmap = nil, nil, nil, nil, nil
	if _, ok := railsPart(railsparts.Propshaft, true); ok && st.rails != nil {
		h, s, a := get("Propshaft::Helper"), get("Propshaft::Resolver::Static"), get("Propshaft::Assembly")
		if h != nil && s != nil && a != nil {
			st.propshaft, st.static, st.assembly = h, s, a
			st.guard.add(h, s)
			st.guard.addMethods(a, mrb.Intern("resolver"), mrb.Intern("load_path"))
		}
	}
	if _, ok := railsPart(railsparts.Importmap, true); ok && st.rails != nil {
		h, m := get("Importmap::ImportmapTagsHelper"), get("Importmap::Map")
		if h != nil && m != nil {
			st.importmaps, st.importmap = h, m
			st.guard.add(h, m)
		}
	}
	st.ok = true
	return true
}

func (mrb *MrbState) assetsRefresh() bool { return mrb.asset.refresh(mrb) }

// viewOK reports whether a view of class cls finds the helpers where Rails
// and Propshaft define them.
func (st *assetState) viewOK(mrb *MrbState, cls *RClass, call assetCall) bool {
	if call == assetImportmap {
		return st.importmaps != nil && ownMethods(mrb, &st.maps, cls, []*RClass{st.importmaps, st.tagHelper, st.safety}, st.mapMethods...)
	}
	owners := []*RClass{st.tags, st.urls, st.tagHelper, st.safety}
	if st.propshaft != nil {
		owners = append(owners, st.propshaft)
	}
	return ownMethods(mrb, &st.views, cls, owners, st.viewMethods...)
}

// root keeps v, whose identity is in a key.
func (st *assetState) root(v Value) {
	if _, ok := st.rooted[v]; ok {
		return
	}
	if st.rooted == nil {
		st.rooted = map[Value]struct{}{}
	}
	st.rooted[v] = struct{}{}
	st.roots = append(st.roots, v)
}

func (st *assetState) forget() {
	st.memos, st.roots, st.rooted, st.size = nil, nil, nil, 0
}

// assetKey is a key being made.
type assetKey struct {
	b    []byte
	hold [4]Value // objects whose identity is in it
	n    int
}

func (k *assetKey) word(tag byte, v uint64) {
	k.b = binary.LittleEndian.AppendUint64(append(k.b, tag), v)
}

func (k *assetKey) object(v Value) {
	k.word('o', uint64(v))
	if !v.IsNil() {
		k.hold[k.n] = v
		k.n++
	}
}

func (k *assetKey) str(mrb *MrbState, v Value) bool {
	s := v.str()
	b := s.bytes()
	if strOdd(s) || len(k.b)+len(b) > assetMaxKey {
		return false
	}
	k.word('s', uint64(len(b))<<32|uint64(s.flags&strEncodingMask))
	k.b = append(k.b, b...)
	return true
}

// value adds an argument: false for one that is not plain data.
func (k *assetKey) value(mrb *MrbState, v Value, depth int) bool {
	if len(k.b) > assetMaxKey || depth > 4 {
		return false
	}
	switch {
	case v.IsNil(), v == trueValue, v == falseValue, v.IsInt(), v.IsSym():
		k.word('v', uint64(v))
		return true
	}
	switch v.Type() {
	case MrbTTString:
		ef := &mrb.erbFast
		switch c := mrb.ClassOf(v); {
		case c == mrb.stringClass:
		case c == ef.safeBufCls && c != nil && ef.safeBufIsSafe(mrb, v):
			k.b = append(k.b, 'h')
		default:
			return false
		}
		return k.str(mrb, v)
	case MrbTTArray:
		if mrb.ClassOf(v) != mrb.arrayClass {
			return false
		}
		list := v.ary().slice()
		k.word('a', uint64(len(list)))
		for _, e := range list {
			if !k.value(mrb, e, depth+1) {
				return false
			}
		}
		return true
	case MrbTTHash:
		if mrb.ClassOf(v) != mrb.hashClass {
			return false
		}
		k.word('m', uint64(v.hash().size()))
		for _, e := range mrb.hashEntries(v.hash()) {
			if !e.k.IsUndef() && !(k.value(mrb, e.k, depth+1) && k.value(mrb, e.v, depth+1)) {
				return false
			}
		}
		return true
	}
	return false
}

// option is key name of config, an ActiveSupport::InheritableOptions.
func (st *assetState) option(mrb *MrbState, config Value, name MrbSym) (Value, bool) {
	if config.Type() != MrbTTHash {
		return nilValue, false
	}
	if _, o := mrb.methodIn(mrb.ClassOf(config), name); o != nil {
		return mrb.urlCall(config, name)
	}
	for range 16 {
		if v, ok := config.hash().get(mrb, SymbolValue(name)); ok {
			return v, true
		}
		next := nilValue
		if t := mrb.basicIV(config.basic()); t.shape != nil { // (objIV knows only plain objects)
			next, _ = t.get(st.parent)
		}
		if config = next; config.Type() != MrbTTHash {
			return nilValue, config.IsNil()
		}
	}
	return nilValue, false
}

// refused reports whether an option makes the answer depend on the request.
func (st *assetState) refused(mrb *MrbState, name Value, stylesheet bool) bool {
	if name.Type() == MrbTTString {
		switch string(name.str().bytes()) {
		case "protocol", "host", "integrity", "nonce":
			return true
		}
		return false
	}
	return name == st.protocolKey || name == st.hostKey || stylesheet && (name == st.integrityKey || name == st.nonceKey)
}

func asciiPrefixFold(s []byte, p string) bool {
	return len(s) >= len(p) && bytes.EqualFold(s[:len(p)], []byte(p))
}

// inputs adds what the paths of assets depend on.
func (st *assetState) inputs(mrb *MrbState, k *assetKey, view Value, call assetCall, byType, appStyles bool) bool {
	config, ok := mrb.urlCall(view, st.config)
	if !ok {
		return false
	}
	host, ok1 := st.option(mrb, config, st.assetHost)
	root, ok2 := st.option(mrb, config, st.relativeRoot)
	if !ok1 || !ok2 {
		return false
	}
	if !host.IsNil() {
		b, ok := plainStr(host)
		if !ok || mrb.ClassOf(host) != mrb.stringClass || bytes.Contains(b, []byte("%d")) ||
			!(asciiPrefixFold(b, "https://") || asciiPrefixFold(b, "http://") || asciiPrefixFold(b, "//")) {
			return false // the protocol, or the request, is part of it
		}
	}
	if !k.value(mrb, host, 0) || !root.IsNil() && root.Type() != MrbTTString || !k.value(mrb, root, 0) {
		return false
	}
	_, owner := mrb.methodIn(mrb.ClassOf(view), st.computePath)
	if realOwner(owner) != st.propshaft || st.propshaft == nil {
		k.b = append(k.b, 'n')
		return !byType
	}
	assets, ok := st.ofRails(st.assets)
	if !ok || assets.Type() != MrbTTObject || mrb.ClassOf(assets) != st.assembly {
		return false
	}
	resolver := objIV(assets, st.resolver)
	if resolver.Type() != MrbTTObject || mrb.ClassOf(resolver) != st.static {
		return false
	}
	k.object(resolver)
	if byType {
		// the application's stylesheets come from the manifest, or from a
		// list of files that is made once (and again when a file changes)
		files := objIV(objIV(assets, st.loadPath), st.cachedAssets)
		known := st.byType // (Propshaft before 1.4 has no such lists)
		if appStyles {
			known = st.knowsApp
		}
		if files.IsNil() && !objIV(resolver, known).Truthy() {
			return false
		}
		k.object(files)
	}
	return true
}

// ofRails is an instance variable of Rails.application.
func (st *assetState) ofRails(name MrbSym) (Value, bool) {
	app, _ := st.rails.iv.get(st.application)
	if app.Type() != MrbTTObject {
		return nilValue, false
	}
	return objIV(app, name), true
}

// viewPart is view.name, nil for a view that has no such method.
func (st *assetState) viewPart(mrb *MrbState, view Value, name MrbSym) (Value, bool) {
	if _, o := mrb.methodIn(mrb.ClassOf(view), name); o == nil {
		return nilValue, true
	}
	return mrb.urlCall(view, name)
}

// link is the headers of view's response and its Link; headers is nil
// without a response.
func (st *assetState) link(mrb *MrbState, view Value) (headers, link, name Value, ok bool) {
	request, ok := st.viewPart(mrb, view, st.request)
	if !ok {
		return
	}
	if !request.IsNil() {
		hints, ok := mrb.urlCall(request, st.getHeader, mrb.StrNew("rack.early_hints"))
		if !ok || !hints.IsNil() {
			return nilValue, nilValue, nilValue, false
		}
	}
	response, ok := st.viewPart(mrb, view, st.response)
	if !ok || response.IsNil() {
		return nilValue, nilValue, nilValue, ok
	}
	if sending, ok := mrb.urlCall(response, st.sending); !ok || sending.Truthy() {
		return nilValue, nilValue, nilValue, false
	}
	if headers, ok = mrb.urlCall(response, st.headers); !ok || headers.IsNil() {
		return nilValue, nilValue, nilValue, false
	}
	mrb.GCProtect(headers)
	name = mrb.StrNew("link")
	mrb.GCProtect(name)
	link, ok = mrb.urlCall(headers, st.aref, name)
	mrb.GCProtect(link)
	return headers, link, name, ok
}

// assetTag is a helper's call in Go; false leaves it to Ruby, with nothing
// changed. pairs are its literal keywords.
func (mrb *MrbState) assetTag(view Value, mid MrbSym, call assetCall, args, pairs []Value) (Value, bool) {
	st := &mrb.asset
	if !st.refresh(mrb) || view.Type() != MrbTTObject || !st.guard.unpatched() || !st.viewOK(mrb, mrb.ClassOf(view), call) {
		return nilValue, false
	}
	if idiomStatsPath != "" {
		idiomDumpOnce.Do(startIdiomStatsWriter)
	}
	mrb.erbFast.refresh(mrb)
	ai := mrb.GCArenaSave()
	toRuby := func(why string) (Value, bool) {
		mrb.GCArenaRestore(ai)
		if idiomStatsPath != "" {
			n, _ := assetStops.LoadOrStore(why, new(atomic.Uint64))
			n.(*atomic.Uint64).Add(1)
		}
		assetCounts.ruby.Add(1)
		return nilValue, false
	}
	var room [512]byte
	k := &assetKey{b: append(room[:0], byte(call))}

	// the arguments
	byType, appStyles := false, false
	if call != assetImportmap {
		if len(args) == 0 {
			return toRuby("no arguments")
		}
		if t := args[0]; !t.IsSym() && t.Type() != MrbTTString {
			return toRuby("a source of another kind")
		}
		appStyles = args[0] == st.appName
		byType = call == assetStylesheet && (appStyles || args[0] == st.allName)
	}
	if call == assetPathOf {
		b, ok := plainStr(args[0])
		if !ok || len(bytes.TrimSpace(b)) == 0 || bytes.IndexByte(b, ':') >= 0 || bytes.HasPrefix(b, []byte("//")) {
			return toRuby("a source that is no path") // (may be the argument itself)
		}
	}
	for _, a := range args {
		if !k.value(mrb, a, 0) {
			return toRuby("an argument that is no plain data")
		}
	}
	if len(args) > 0 && args[len(args)-1].Type() == MrbTTHash {
		for _, e := range mrb.hashEntries(args[len(args)-1].hash()) {
			if !e.k.IsUndef() && st.refused(mrb, e.k, call == assetStylesheet) {
				return toRuby("an option of the request")
			}
		}
	}
	k.word('k', uint64(len(pairs)))
	for i, p := range pairs {
		if !k.value(mrb, p, 0) || i&1 == 0 && st.refused(mrb, p, call == assetStylesheet) {
			return toRuby("an option of the request")
		}
	}
	// (the calls below may move the VM's stack)
	var argRoom [4]Value
	args = append(argRoom[:0], args...)
	kw := nilValue
	if len(pairs) > 0 {
		kw = mrb.HashNewCapa(len(pairs) / 2)
		mrb.GCProtect(kw)
		for i := 0; i < len(pairs); i += 2 {
			mrb.HashSet(kw, pairs[i], pairs[i+1])
		}
	}

	// what else it depends on
	headers, before, linkName := nilValue, nilValue, nilValue
	ok := true
	setting := func(name MrbSym) {
		if ok {
			v := nilValue
			if v, ok = mrb.urlCall(view, name); ok {
				ok = k.value(mrb, v, 0)
			}
		}
	}
	switch call {
	case assetImage:
		setting(st.imageLoading)
		setting(st.imageDecoding)
	case assetStylesheet:
		setting(st.preloadLinks)
		setting(st.mediaDefault)
		var auto Value
		if ok {
			auto, ok = mrb.urlCall(view, st.autoNonce)
		}
		if !ok || auto.Truthy() {
			return toRuby("a nonce")
		}
		if headers, before, linkName, ok = st.link(mrb, view); ok {
			k.b = append(k.b, byte(BoolValue(headers.IsNil())))
			ok = (before.IsNil() || before.Type() == MrbTTString) && k.value(mrb, before, 0)
		}
	case assetImportmap:
		ok = st.importmapInputs(mrb, k, view, args)
	}
	if !ok {
		return toRuby("settings, the response or the importmap")
	}
	if call != assetImportmap && !st.inputs(mrb, k, view, call, byType, appStyles) {
		return toRuby("the host or the resolver")
	}
	if len(k.b) > assetMaxKey {
		return toRuby("a long call")
	}

	memo, known := st.memos[string(k.b)]
	if known && !assetCheckAll {
		res, ok := st.answer(mrb, memo)
		if !ok {
			return toRuby("no answer")
		}
		mrb.GCProtect(res)
		if memo.linked {
			after := mrb.StrNew(memo.link)
			mrb.GCProtect(after)
			if _, err := mrb.FuncallArgv(headers, st.aset, []Value{linkName, after}, nil); err != nil {
				mrb.GCArenaRestore(ai)
				return mrb.RaiseError(err), true
			}
		}
		mrb.GCArenaRestore(ai)
		mrb.GCProtect(res)
		assetCounts.hits.Add(1)
		return res, true
	}
	h := maphash.Bytes(st.seed, k.b)
	if _, again := st.seen[h]; !again && !known {
		if st.seen == nil || len(st.seen) >= assetMaxSeen {
			st.seen = map[uint64]struct{}{}
		}
		st.seen[h] = struct{}{}
		return toRuby("a first call")
	}
	return st.learn(mrb, k, ai, view, mid, call, args, kw, headers, before, linkName)
}

// learn has Ruby answer and keeps the answer.
func (st *assetState) learn(mrb *MrbState, k *assetKey, ai int32, view Value, mid MrbSym, call assetCall, args []Value, kw, headers, before, linkName Value) (Value, bool) {
	key := string(k.b)
	was := "" // (Ruby appends to the header's String itself)
	if before.Type() == MrbTTString {
		was = string(before.str().bytes())
	}
	res, err := mrb.FuncallArgvKw(view, mid, args, kw, nil)
	if err != nil {
		mrb.GCArenaRestore(ai)
		return mrb.RaiseError(err), true
	}
	mrb.GCProtect(res)
	m := assetMemo{safe: call != assetPathOf}
	cls := mrb.stringClass
	if m.safe {
		cls = mrb.erbFast.safeBufCls
	}
	ok := res.Type() == MrbTTString && cls != nil && mrb.ClassOf(res) == cls && !res.basic().frozen && !strOdd(res.str()) &&
		(!m.safe || mrb.erbFast.safeBufIsSafe(mrb, res))
	if ok && !headers.IsNil() {
		after, got := mrb.urlCall(headers, st.aref, linkName)
		switch {
		case !got:
			ok = false
		case after.IsNil():
			ok = before.IsNil()
		default:
			var b []byte
			if b, ok = plainStr(after); ok && (before.IsNil() || string(b) != was) {
				m.linked, m.link = true, string(b)
			}
		}
	}
	if ok {
		text := res.str().bytes()
		if old, known := st.memos[key]; known { // ORUBY_ASSETS_CHECK
			if !bytes.Equal(old.text.str().bytes(), text) || old.linked != m.linked || old.link != m.link {
				assetCounts.differ.Add(1)
				fmt.Fprintf(os.Stderr, "assets check: Go and Ruby differ\n  go:   %.300s\n  ruby: %.300s\n", old.text.str().bytes(), text)
			}
		} else {
			if len(st.memos) >= assetMaxMemos || st.size > assetMaxBytes {
				st.forget()
			}
			m.text = mrb.StrNewBytes(text)
			m.text.str().flags |= res.str().flags & strEncodingMask
			if st.memos == nil {
				st.memos = map[string]assetMemo{}
			}
			st.memos[key] = m
			st.root(m.text)
			for _, v := range k.hold[:k.n] {
				st.root(v)
			}
			st.size += len(key) + len(text) + len(m.link)
			assetCounts.learned.Add(1)
		}
	}
	mrb.GCArenaRestore(ai)
	mrb.GCProtect(res)
	return res, true
}

// answer is a new String or SafeBuffer with a memo's text.
func (st *assetState) answer(mrb *MrbState, m assetMemo) (Value, bool) {
	if m.safe {
		return mrb.erbStrHtmlSafe(m.text)
	}
	v := mrb.StrNewBytes(m.text.str().bytes())
	v.str().flags |= m.text.str().flags & strEncodingMask
	return v, true
}

// importmapInputs adds what javascript_importmap_tags depends on.
func (st *assetState) importmapInputs(mrb *MrbState, k *assetKey, view Value, args []Value) bool {
	if len(args) > 1 {
		return false
	}
	entry := nilValue
	if len(args) == 0 {
		entry = mrb.StrNew("application")
		mrb.GCProtect(entry)
	} else if entry = args[0]; entry.Type() != MrbTTString {
		return false
	}
	request, ok := st.viewPart(mrb, view, st.request)
	if !ok {
		return false
	}
	if !request.IsNil() {
		if nonce, ok := mrb.urlCall(request, st.nonce); !ok || !nonce.IsNil() {
			return false
		}
	}
	app, _ := st.rails.iv.get(st.application)
	if app.Type() != MrbTTObject {
		return false
	}
	m, ok := mrb.urlCall(app, st.importmapM)
	if !ok || m.Type() != MrbTTObject || mrb.ObjClass(m) != st.importmap {
		return false
	}
	// (config/importmap.rb runs in instance_eval, which gave it a singleton
	// class)
	if sc := mrb.ClassOf(m); sc != st.importmap && !emptySingleton(mrb, sc, st.importmap) {
		return false
	}
	cache := objIV(m, st.cacheIV)
	if _, o := mrb.methodIn(st.importmap, st.cacheM); o != nil {
		if cache, ok = mrb.urlCall(m, st.cacheM); !ok {
			return false
		}
	}
	if cache.Type() != MrbTTHash {
		return false
	}
	name := mrb.StrNew("json")
	mrb.GCProtect(name)
	json, ok1 := cache.hash().get(mrb, name)
	preloads, ok2 := cache.hash().get(mrb, entry)
	if !ok1 || !ok2 || json.Type() != MrbTTString {
		return false
	}
	k.object(json)
	k.word('j', maphash.Bytes(st.seed, json.str().bytes()))
	k.object(preloads)
	switch preloads.Type() {
	case MrbTTHash:
		k.word('p', uint64(preloads.hash().size()))
	case MrbTTArray:
		k.word('p', uint64(len(preloads.ary().slice())))
	default:
		return false
	}
	return true
}

// assetPickable reports whether the helper found at a call site is one that
// assetTag knows.
func (mrb *MrbState) assetPickable(s *idiomSite, call assetCall) bool {
	st := &mrb.asset
	return st.refresh(mrb) && st.viewOK(mrb, s.cls, call)
}

// assetCalls are the catalog's bodies of helper name.
func assetCalls(name string, call assetCall) (c idiomCalls) {
	tag := func(mrb *MrbState, recv Value, args, pairs []Value) (Value, bool) {
		return mrb.assetTag(recv, mrb.Intern(name), call, args, pairs)
	}
	c.fn1 = func(mrb *MrbState, recv, a Value) (Value, bool) { return tag(mrb, recv, []Value{a}, nil) }
	if call == assetImportmap {
		c.fn0 = func(mrb *MrbState, recv Value) (Value, bool) { return tag(mrb, recv, nil, nil) }
		return c
	}
	c.fn2 = func(mrb *MrbState, recv, a, b Value) (Value, bool) { return tag(mrb, recv, []Value{a, b}, nil) }
	c.fnPairs = tag
	if call == assetStylesheet {
		c.min, c.max = 3, 8
		c.fnN = func(mrb *MrbState, recv Value, args []Value) (Value, bool) { return tag(mrb, recv, args, nil) }
	}
	return c
}
