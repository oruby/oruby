package pure

import "testing"

func TestIbisInstallFastTagBuilder(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	// Set up minimal ERB::Util, ActiveSupport::SafeBuffer, and ActionView::Helpers::TagHelper::TagBuilder.
	asMod := mrb.DefineModule("ActiveSupport")
	safeBufCls := mrb.DefineClassUnder(asMod, "SafeBuffer", mrb.stringClass)

	avMod := mrb.DefineModule("ActionView")
	hMod := mrb.DefineModuleUnder(avMod, "Helpers")
	thMod := mrb.DefineModuleUnder(hMod, "TagHelper")
	tbCls := mrb.DefineClassUnder(thMod, "TagBuilder", mrb.objectClass)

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
	if string(res.str().b) != wantOpts {
		t.Fatalf("tag_options:\n got: %q\nwant: %q", string(res.str().b), wantOpts)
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
	if string(fbRes.str().b) != "ruby_opts_fallback" {
		t.Fatalf("fallback tag_options = %q, want ruby_opts_fallback", string(fbRes.str().b))
	}

	// 4. content_tag_string escapes plain strings and returns SafeBuffer
	divOpts := mrb.HashNew()
	mrb.HashSet(divOpts, SymbolValue(mrb.Intern("id")), mrb.StrNew("main"))
	ctRes, err := mrb.Funcall(tb, "content_tag_string", SymbolValue(mrb.Intern("div")), mrb.StrNew("Hello <World>"), divOpts)
	if err != nil {
		t.Fatal(err)
	}
	if ctRes.basic().c != safeBufCls {
		t.Fatalf("content_tag_string class = %v, want SafeBuffer", ctRes.basic().c)
	}
	if string(ctRes.str().b) != `<div id="main">Hello &lt;World&gt;</div>` {
		t.Fatalf("content_tag_string = %q", string(ctRes.str().b))
	}

	// 5. content_tag_string with SafeBuffer does not double-escape
	safeIn := mrb.StrNew("<b>ok</b>")
	safeIn.basic().c = safeBufCls
	ctSafe, err := mrb.Funcall(tb, "content_tag_string", SymbolValue(mrb.Intern("span")), safeIn, nilValue)
	if err != nil {
		t.Fatal(err)
	}
	if string(ctSafe.str().b) != `<span><b>ok</b></span>` {
		t.Fatalf("content_tag_string(SafeBuffer) = %q", string(ctSafe.str().b))
	}

	// 6. textarea gets leading newline
	taRes, err := mrb.Funcall(tb, "content_tag_string", SymbolValue(mrb.Intern("textarea")), mrb.StrNew("Body"), nilValue)
	if err != nil {
		t.Fatal(err)
	}
	if string(taRes.str().b) != "<textarea>\nBody</textarea>" {
		t.Fatalf("textarea = %q", string(taRes.str().b))
	}

	// 7. self_closing_tag_string
	inOpts := mrb.HashNew()
	mrb.HashSet(inOpts, SymbolValue(mrb.Intern("type")), mrb.StrNew("email"))
	mrb.HashSet(inOpts, SymbolValue(mrb.Intern("autofocus")), TrueValue())
	scRes, err := mrb.Funcall(tb, "self_closing_tag_string", SymbolValue(mrb.Intern("input")), inOpts, TrueValue(), mrb.StrNew(">"))
	if err != nil {
		t.Fatal(err)
	}
	if string(scRes.str().b) != `<input type="email" autofocus="autofocus">` {
		t.Fatalf("self_closing_tag_string = %q", string(scRes.str().b))
	}

	// 8. tag_option quotes escaping
	toRes, err := mrb.Funcall(tb, "tag_option", SymbolValue(mrb.Intern("title")), mrb.StrNew(`Say "hi"`), TrueValue())
	if err != nil {
		t.Fatal(err)
	}
	if string(toRes.str().b) != `title="Say &quot;hi&quot;"` {
		t.Fatalf("tag_option = %q", string(toRes.str().b))
	}
}
