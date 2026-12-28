package pure

import "testing"

func TestIbisInstallFastTagBuilder(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	// Set up minimal ERB::Util, ActiveSupport::SafeBuffer, and ActionView::Helpers::TagHelper::TagBuilder.
	asMod := mrb.DefineModule("ActiveSupport")
	safeBufCls := mrb.DefineClassUnder(asMod, "SafeBuffer", mrb.stringClass)
	mrb.DefineMethodV(safeBufCls, "html_safe?", func(m *MrbState, self Value) Value {
		return FalseValue() // overridden by fast path when 0 args
	}, ArgsAny())

	avMod := mrb.DefineModule("ActionView")
	hMod := mrb.DefineModuleUnder(avMod, "Helpers")
	thMod := mrb.DefineModuleUnder(hMod, "TagHelper")
	thSC, _ := mrb.SingletonClass(thMod.Value())
	mrb.DefineMethodV(thSC, "ensure_valid_html5_tag_name", func(m *MrbState, self Value) Value {
		return m.StrNew("ruby_tagname_fallback")
	}, ArgsAny())
	tbCls := mrb.DefineClassUnder(thMod, "TagBuilder", mrb.objectClass)

	acMod := mrb.DefineModule("ActionController")
	rfpMod := mrb.DefineModuleUnder(acMod, "RequestForgeryProtection")
	mrb.DefineMethodV(rfpMod, "xor_byte_strings", func(m *MrbState, self Value) Value {
		return m.StrNew("ruby_xor_fallback")
	}, ArgsAny())
	rfpHost := mrb.DefineClass("RFPHost", mrb.objectClass)
	mrb.IncludeModule(rfpHost, rfpMod)

	mrb.DefineMethodV(tbCls, "tag_options", func(m *MrbState, self Value) Value {
		return m.StrNew("ruby_opts_fallback")
	}, ArgsAny())
	mrb.DefineMethodV(tbCls, "tag_option", func(m *MrbState, self Value) Value {
		return m.StrNew("ruby_opt_fallback")
	}, ArgsAny())
	mrb.DefineMethodV(tbCls, "content_tag_string", func(m *MrbState, self Value) Value {
		return m.StrNew("ruby_content_fallback")
	}, ArgsAny())
	mrb.DefineMethodV(tbCls, "self_closing_tag_string", func(m *MrbState, self Value) Value {
		return m.StrNew("ruby_void_fallback")
	}, ArgsAny())

	if err := mrb.IbisInstallFastTagBuilder(); err != nil {
		t.Fatal(err)
	}

	tb, err := mrb.Funcall(tbCls.Value(), "new")
	if err != nil {
		t.Fatal(err)
	}

	// 1. tag_options fast path with string, boolean, data, aria, nil
	opts := mrb.HashNew()
	mrb.HashSet(opts, SymbolValue(mrb.Intern("class")), mrb.StrNew("btn primary"))
	mrb.HashSet(opts, SymbolValue(mrb.Intern("disabled")), TrueValue())
	mrb.HashSet(opts, SymbolValue(mrb.Intern("required")), FalseValue())
	dataHash := mrb.HashNew()
	mrb.HashSet(dataHash, SymbolValue(mrb.Intern("controller")), mrb.StrNew("login"))
	mrb.HashSet(dataHash, SymbolValue(mrb.Intern("turbo_submits_with")), mrb.StrNew("Wait"))
	mrb.HashSet(opts, SymbolValue(mrb.Intern("data")), dataHash)
	ariaHash := mrb.HashNew()
	mrb.HashSet(ariaHash, SymbolValue(mrb.Intern("label")), mrb.StrNew("Sign in"))
	mrb.HashSet(opts, SymbolValue(mrb.Intern("aria")), ariaHash)
	mrb.HashSet(opts, SymbolValue(mrb.Intern("empty")), nilValue)

	res, err := mrb.Funcall(tb, "tag_options", opts)
	if err != nil {
		t.Fatal(err)
	}
	wantOpts := ` class="btn primary" disabled="disabled" data-controller="login" data-turbo-submits-with="Wait" aria-label="Sign in"`
	if string(res.str().bytes()) != wantOpts {
		t.Fatalf("tag_options:\n got: %q\nwant: %q", string(res.str().bytes()), wantOpts)
	}

	// 2. Empty hash returns nil
	emptyRes, err := mrb.Funcall(tb, "tag_options", mrb.HashNew())
	if err != nil {
		t.Fatal(err)
	}
	if !emptyRes.IsNil() {
		t.Fatalf("empty tag_options = %v, want nil", emptyRes)
	}

	// 3. Array value falls back to Ruby
	arrOpts := mrb.HashNew()
	mrb.HashSet(arrOpts, SymbolValue(mrb.Intern("class")), mrb.AryNewFromValues(mrb.StrNew("a"), mrb.StrNew("b")))
	fbRes, err := mrb.Funcall(tb, "tag_options", arrOpts)
	if err != nil {
		t.Fatal(err)
	}
	if string(fbRes.str().bytes()) != "ruby_opts_fallback" {
		t.Fatalf("fallback tag_options = %q, want ruby_opts_fallback", string(fbRes.str().bytes()))
	}

	// 4. content_tag_string escapes plain strings and returns SafeBuffer
	divOpts := mrb.HashNew()
	mrb.HashSet(divOpts, SymbolValue(mrb.Intern("id")), mrb.StrNew("main"))
	ctRes, err := mrb.Funcall(tb, "content_tag_string", SymbolValue(mrb.Intern("div")), mrb.StrNew("Hello <World>"), divOpts)
	if err != nil {
		t.Fatal(err)
	}
	if ctRes.basic().classID != classIDOf(safeBufCls) {
		t.Fatalf("content_tag_string class = %v, want SafeBuffer", ctRes.basic().Class())
	}
	if string(ctRes.str().bytes()) != `<div id="main">Hello &lt;World&gt;</div>` {
		t.Fatalf("content_tag_string = %q", string(ctRes.str().bytes()))
	}

	// 5. content_tag_string with SafeBuffer does not double-escape
	safeIn := mrb.StrNew("<b>ok</b>")
	safeIn.basic().setClass(safeBufCls)
	ctSafe, err := mrb.Funcall(tb, "content_tag_string", SymbolValue(mrb.Intern("span")), safeIn, nilValue)
	if err != nil {
		t.Fatal(err)
	}
	if string(ctSafe.str().bytes()) != `<span><b>ok</b></span>` {
		t.Fatalf("content_tag_string(SafeBuffer) = %q", string(ctSafe.str().bytes()))
	}

	// 6. textarea gets leading newline
	taRes, err := mrb.Funcall(tb, "content_tag_string", SymbolValue(mrb.Intern("textarea")), mrb.StrNew("Body"), nilValue)
	if err != nil {
		t.Fatal(err)
	}
	if string(taRes.str().bytes()) != "<textarea>\nBody</textarea>" {
		t.Fatalf("textarea = %q", string(taRes.str().bytes()))
	}

	// 7. self_closing_tag_string
	inOpts := mrb.HashNew()
	mrb.HashSet(inOpts, SymbolValue(mrb.Intern("type")), mrb.StrNew("email"))
	mrb.HashSet(inOpts, SymbolValue(mrb.Intern("autofocus")), TrueValue())
	scRes, err := mrb.Funcall(tb, "self_closing_tag_string", SymbolValue(mrb.Intern("input")), inOpts, TrueValue(), mrb.StrNew(">"))
	if err != nil {
		t.Fatal(err)
	}
	if string(scRes.str().bytes()) != `<input type="email" autofocus="autofocus">` {
		t.Fatalf("self_closing_tag_string = %q", string(scRes.str().bytes()))
	}

	// 8. tag_option quotes escaping
	toRes, err := mrb.Funcall(tb, "tag_option", SymbolValue(mrb.Intern("title")), mrb.StrNew(`Say "hi"`), TrueValue())
	if err != nil {
		t.Fatal(err)
	}
	if string(toRes.str().bytes()) != `title="Say &quot;hi&quot;"` {
		t.Fatalf("tag_option = %q", string(toRes.str().bytes()))
	}

	// 9. SafeBuffer#html_safe?
	hsRes, err := mrb.Funcall(safeIn, "html_safe?")
	if err != nil || hsRes.Type() != MrbTTTrue {
		t.Fatalf("SafeBuffer#html_safe? = %v, err=%v", hsRes, err)
	}

	// 10. TagHelper.ensure_valid_html5_tag_name
	vnOk, err := mrb.Funcall(thMod.Value(), "ensure_valid_html5_tag_name", mrb.StrNew("div-2"))
	if err != nil || !vnOk.IsNil() {
		t.Fatalf("ensure_valid_html5_tag_name(div-2) = %v, err=%v", vnOk, err)
	}
	vnBad, err := mrb.Funcall(thMod.Value(), "ensure_valid_html5_tag_name", mrb.StrNew("bad<tag"))
	if err != nil || string(vnBad.str().bytes()) != "ruby_tagname_fallback" {
		t.Fatalf("ensure_valid_html5_tag_name(bad<tag) = %v, err=%v", vnBad, err)
	}

	// 11. RequestForgeryProtection#xor_byte_strings
	rfpObj, err := mrb.Funcall(rfpHost.Value(), "new")
	if err != nil {
		t.Fatal(err)
	}
	xRes, err := mrb.Funcall(rfpObj, "xor_byte_strings", mrb.StrNewBytes([]byte{0x01, 0x02, 0x03}), mrb.StrNewBytes([]byte{0x11, 0x22, 0x33}))
	if err != nil {
		t.Fatal(err)
	}
	if string(xRes.str().bytes()) != "\x10\x20\x30" {
		t.Fatalf("xor_byte_strings = %x", xRes.str().bytes())
	}
}
