// Package orubyox implements the Ruby Ox (Optimized XML) gem in pure Go using
// encoding/xml, registered as "oruby-ox" and aliased to "ox".
package orubyox

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	_ "embed"
	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/goext/internal/glue"
	"github.com/oruby/oruby/rt"
)

//go:generate ../../mruby/build/host/bin/mrbc -o ox_ruby.mrb ox_ruby.rb

//go:embed ox_ruby.rb
var rubySrc []byte

//go:embed ox_ruby.mrb
var rubyMrb []byte

func init() {
	oruby.LazyGem("oruby-ox", initOx)
	oruby.GemAlias("ox", "oruby-ox")
}

func parseOxTree(mrb *oruby.MrbState, src string) (oruby.Value, error) {
	docCls := rb.ClassPath(mrb, "Ox::Document")
	elemCls := rb.ClassPath(mrb, "Ox::Element")
	commentCls := rb.ClassPath(mrb, "Ox::Comment")
	instructCls := rb.ClassPath(mrb, "Ox::Instruct")
	doctypeCls := rb.ClassPath(mrb, "Ox::DocType")

	doc, err := rt.Funcall(mrb, docCls.Value(), "new")
	if err != nil {
		return mrb.NilValue(), err
	}

	stack := []oruby.Value{doc}
	dec := xml.NewDecoder(strings.NewReader(src))
	dec.Strict = true

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return mrb.NilValue(), err
		}
		cur := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if t.Name.Space != "" {
				name = t.Name.Space + ":" + name
			}
			el, err := rt.Funcall(mrb, elemCls.Value(), "new", mrb.StrNew(name))
			if err != nil {
				return mrb.NilValue(), err
			}
			for _, a := range t.Attr {
				ak := a.Name.Local
				if a.Name.Space != "" {
					ak = a.Name.Space + ":" + ak
				}
				if _, err := rt.Funcall(mrb, el, "[]=", mrb.StrNew(ak), mrb.StrNew(a.Value)); err != nil {
					return mrb.NilValue(), err
				}
			}
			if _, err := rt.Funcall(mrb, cur, "<<", el); err != nil {
				return mrb.NilValue(), err
			}
			stack = append(stack, el)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			s := string(t)
			if len(stack) > 1 && strings.TrimSpace(s) != "" {
				if _, err := rt.Funcall(mrb, cur, "<<", mrb.StrNew(s)); err != nil {
					return mrb.NilValue(), err
				}
			}
		case xml.Comment:
			c, err := rt.Funcall(mrb, commentCls.Value(), "new", mrb.StrNew(string(t)))
			if err != nil {
				return mrb.NilValue(), err
			}
			if _, err := rt.Funcall(mrb, cur, "<<", c); err != nil {
				return mrb.NilValue(), err
			}
		case xml.ProcInst:
			pi, err := rt.Funcall(mrb, instructCls.Value(), "new", mrb.StrNew(t.Target))
			if err != nil {
				return mrb.NilValue(), err
			}
			if _, err := rt.Funcall(mrb, cur, "<<", pi); err != nil {
				return mrb.NilValue(), err
			}
		case xml.Directive:
			raw := strings.TrimSpace(string(t))
			if strings.HasPrefix(strings.ToUpper(raw), "DOCTYPE ") {
				dt, err := rt.Funcall(mrb, doctypeCls.Value(), "new", mrb.StrNew(strings.TrimSpace(raw[8:])))
				if err != nil {
					return mrb.NilValue(), err
				}
				if _, err := rt.Funcall(mrb, cur, "<<", dt); err != nil {
					return mrb.NilValue(), err
				}
			}
		}
	}
	return doc, nil
}

func runOxSAX(mrb *oruby.MrbState, handler oruby.Value, src string) error {
	call := func(method string, args ...any) error {
		if !mrb.RespondTo(handler, mrb.Intern(method)) {
			return nil
		}
		_, err := rt.Funcall(mrb, handler, method, args...)
		return err
	}
	dec := xml.NewDecoder(strings.NewReader(src))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if cerr := call("error", mrb.StrNew(err.Error()), mrb.FixnumValue(0), mrb.FixnumValue(0)); cerr != nil {
				return cerr
			}
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			sym := mrb.SymbolValue(mrb.Intern(t.Name.Local))
			if err := call("start_element", sym); err != nil {
				return err
			}
			for _, a := range t.Attr {
				if err := call("attr", mrb.SymbolValue(mrb.Intern(a.Name.Local)), mrb.StrNew(a.Value)); err != nil {
					return err
				}
			}
			if err := call("attrs_done"); err != nil {
				return err
			}
		case xml.EndElement:
			if err := call("end_element", mrb.SymbolValue(mrb.Intern(t.Name.Local))); err != nil {
				return err
			}
		case xml.CharData:
			s := strings.TrimSpace(string(t))
			if s != "" {
				if err := call("text", mrb.StrNew(s)); err != nil {
					return err
				}
			}
		case xml.Comment:
			if err := call("comment", mrb.StrNew(string(t))); err != nil {
				return err
			}
		case xml.ProcInst:
			if err := call("instruct", mrb.StrNew(t.Target)); err != nil {
				return err
			}
		}
	}
	return nil
}

func xmlEscapeText(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func initOx(mrb *oruby.MrbState) any {
	mod := mrb.DefineModule("Ox")
	mrb.ConstSet(mod, mrb.Intern("VERSION"), mrb.StrNew("2.14.23"))
	stdErr := mrb.ClassGet("StandardError")
	parseErr := mrb.DefineClassUnder(mod, "ParseError", stdErr)
	mrb.DefineClassUnder(mod, "SyntaxError", parseErr)

	mod.DefineClassMethod("__parse", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		src := mrb.GetArgsFirst().String()
		doc, err := parseOxTree(mrb, src)
		if err != nil {
			return mrb.Raise(parseErr, fmt.Sprintf("XML parse error: %s", err.Error()))
		}
		return doc
	}, mrb.ArgsReq(1))

	mod.DefineClassMethod("__sax_parse", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs().Slice()
		if err := runOxSAX(mrb, args[0], args[1].String()); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.NilValue()
	}, mrb.ArgsReq(2))

	mod.DefineClassMethod("__escape", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		return mrb.StrNew(xmlEscapeText(mrb.GetArgsFirst().String()))
	}, mrb.ArgsReq(1))

	glue.Load(mrb, "<internal:oruby-ox>", rubySrc, rubyMrb)
	return nil
}
