//go:build oruby_pure

package nokogiri_test

import (
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/goext/nokogiri"
	"github.com/oruby/oruby/pure"
)

func TestNokogiriPure(t *testing.T) {
	mrb := pure.Open()
	if _, err := mrb.Require("nokogiri"); err != nil {
		t.Fatalf("require nokogiri: %v", err)
	}

	nokoMod := mrb.ModuleGet("Nokogiri")
	htmlMod, _ := mrb.ConstGet(nokoMod, mrb.Intern("HTML4"))
	xmlMod, _ := mrb.ConstGet(nokoMod, mrb.Intern("XML"))

	// HTML4 parse + CSS selector + text
	doc, err := mrb.Funcall(htmlMod, "parse", mrb.StrNew(`<html><body><div class="card"><h1>Hello</h1><p>World</p></div></body></html>`))
	if err != nil {
		t.Fatalf("HTML4.parse: %v", err)
	}
	h1, err := mrb.Funcall(doc, "at_css", mrb.StrNew("div.card h1"))
	if err != nil {
		t.Fatalf("at_css: %v", err)
	}
	txt, err := mrb.Funcall(h1, "text")
	if err != nil || txt.String() != "Hello" {
		t.Fatalf("h1.text got %q err=%v", txt.String(), err)
	}

	// DOM mutation + serialization
	_, err = mrb.Funcall(h1, "content=", mrb.StrNew("Updated"))
	if err != nil {
		t.Fatalf("content=: %v", err)
	}
	htmlOut, err := mrb.Funcall(doc, "to_html")
	if err != nil || !strings.Contains(htmlOut.String(), "<h1>Updated</h1>") {
		t.Fatalf("to_html got %q err=%v", htmlOut.String(), err)
	}

	// XML parse + XPath
	xdoc, err := mrb.Funcall(xmlMod, "parse", mrb.StrNew(`<root><item id="42">alpha</item><item id="99">beta</item></root>`))
	if err != nil {
		t.Fatalf("XML.parse: %v", err)
	}
	items, err := mrb.Funcall(xdoc, "xpath", mrb.StrNew("//item[@id='42']"))
	if err != nil {
		t.Fatalf("xpath: %v", err)
	}
	item0, err := mrb.Funcall(items, "first")
	if err != nil {
		t.Fatalf("items.first: %v", err)
	}
	itxt, err := mrb.Funcall(item0, "text")
	if err != nil || itxt.String() != "alpha" {
		t.Fatalf("item0.text got %q err=%v", itxt.String(), err)
	}
}
