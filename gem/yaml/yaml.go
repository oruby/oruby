package yaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
	yamllib "go.yaml.in/yaml/v3"
)

const (
	maxYAMLBytes = 8 << 20
	maxYAMLDepth = 100
	maxYAMLNodes = 100000
)

type unsafeYAMLError struct{ message string }

func (e unsafeYAMLError) Error() string { return e.message }

// yamlSyntaxError is a Psych::SyntaxError. One of the parser's has its
// problem and where it is.
type yamlSyntaxError struct {
	err              error
	problem, context string
	line, column     int
	offset           int
}

func (e yamlSyntaxError) Error() string { return e.err.Error() }

// syntaxError is err, of dec's Decode, with what libyaml tells Psych: the
// yaml package leaves out the context and the column, but dec's parser still
// has them.
func syntaxError(dec *yamllib.Decoder, err error) error {
	e := yamlSyntaxError{err: err}
	if name, ok := strings.CutPrefix(err.Error(), "yaml: unknown anchor '"); ok {
		return anchorError{strings.TrimSuffix(name, "' referenced")}
	}
	field := func(v reflect.Value, names ...string) reflect.Value {
		for _, n := range names {
			if v.Kind() == reflect.Pointer {
				v = v.Elem()
			}
			if v.Kind() != reflect.Struct {
				return reflect.Value{}
			}
			v = v.FieldByName(n)
		}
		return v
	}
	number := func(v reflect.Value) int {
		if v.CanInt() {
			return int(v.Int())
		}
		return 0
	}
	p := field(reflect.ValueOf(dec), "parser", "parser")
	if problem := field(p, "problem"); problem.Kind() == reflect.String {
		e.problem = problem.String()
	}
	if context := field(p, "context"); context.Kind() == reflect.String {
		e.context = context.String()
	}
	e.line = number(field(p, "context_mark", "line")) + 1
	e.column = number(field(p, "context_mark", "column")) + 1
	e.offset = number(field(p, "problem_offset"))
	return e
}

// raiseSyntax raises e as Psych::SyntaxError, of a source called filename.
func raiseSyntax(mrb *rt.MrbState, e yamlSyntaxError, filename string) rt.MrbValue {
	cls := rb.ClassPath(mrb, "Psych::SyntaxError")
	if e.problem == "" {
		return mrb.Raise(cls, e.Error())
	}
	file, text, context := rt.Nil, e.problem, rt.Nil
	if filename != "" {
		file = mrb.StrNew(filename).Value()
	} else {
		filename = "<unknown>"
	}
	if e.context != "" {
		text += " " + e.context
		context = mrb.StrNew(e.context).Value()
	}
	exc := mrb.ExcNew(cls, fmt.Sprintf("(%s): %s at line %d column %d", filename, text, e.line, e.column)).Value()
	rt.SetIV(mrb, exc, "@file", file)
	rt.SetIV(mrb, exc, "@line", e.line)
	rt.SetIV(mrb, exc, "@column", e.column)
	rt.SetIV(mrb, exc, "@offset", e.offset)
	rt.SetIV(mrb, exc, "@problem", mrb.StrNew(e.problem))
	rt.SetIV(mrb, exc, "@context", context)
	mrb.ExcRaise(exc)
	return exc
}

func init() {
	rt.LazyGem("yaml", initYAML)
	rt.GemAlias("psych", "yaml")
}

func initYAML(mrb *rt.MrbState) interface{} {
	psych := mrb.DefineModule("Psych")
	psych.Const("VERSION", "5.2.0")
	psychErr := mrb.DefineClassUnder(psych, "Exception", mrb.ClassGet("RuntimeError"))
	syntaxErr := mrb.DefineClassUnder(psych, "SyntaxError", psychErr)
	for _, name := range []string{"file", "line", "column", "offset", "problem", "context"} {
		syntaxErr.DefineMethod(name, func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			return mrb.GetIV(self, "@"+name)
		}, mrb.ArgsNone())
	}
	mrb.DefineClassUnder(psych, "DisallowedClass", psychErr)
	badAlias := mrb.DefineClassUnder(psych, "BadAlias", psychErr)
	mrb.DefineClassUnder(psych, "AliasesNotEnabled", badAlias)
	mrb.DefineClassUnder(psych, "AnchorNotDefined", badAlias)
	loadAspec := mrb.ArgsArg(1, 3) | mrb.ArgsKey(1, 0)
	psych.DefineClassMethod("load", yamlLoadMode(modeLoad), loadAspec)
	psych.DefineClassMethod("safe_load", yamlLoadMode(modeSafe), loadAspec)
	psych.DefineClassMethod("unsafe_load", yamlLoadMode(modeUnsafe), loadAspec)
	psych.DefineClassMethod("load_file", yamlLoadFileMode(modeLoad), loadAspec)
	psych.DefineClassMethod("safe_load_file", yamlLoadFileMode(modeSafe), loadAspec)
	psych.DefineClassMethod("unsafe_load_file", yamlLoadFileMode(modeUnsafe), loadAspec)
	psych.DefineClassMethod("load_stream", yamlLoadStream(modeUnsafe), mrb.ArgsReq(1)|mrb.ArgsKey(1, 0)|mrb.ArgsBlock())
	psych.DefineClassMethod("safe_load_stream", yamlLoadStream(modeSafe), mrb.ArgsReq(1)|mrb.ArgsKey(1, 0)|mrb.ArgsBlock())
	psych.DefineClassMethod("parse", yamlParse, mrb.ArgsReq(1))
	psych.DefineClassMethod("parse_file", yamlParseFile, mrb.ArgsReq(1))
	psych.DefineClassMethod("dump", yamlDump, mrb.ArgsArg(1, 1))
	psych.DefineClassMethod("safe_dump", yamlDump, mrb.ArgsArg(1, 1))
	psych.DefineClassMethod("dump_stream", yamlDumpStream, mrb.ArgsRest())
	nodesMod := mrb.DefineModuleUnder(psych, "Nodes")
	docCls := mrb.DefineClassUnder(nodesMod, "Document", mrb.ObjectClass())
	docCls.DefineMethod("to_ruby", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.GetIV(self, "@__value")
	}, mrb.ArgsNone())
	docCls.DefineMethod("root", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return self
	}, mrb.ArgsNone())
	mrb.ObjectClass().DefineMethod("to_yaml", yamlToYAML, mrb.ArgsOpt(1))
	mrb.ConstSet(mrb.ObjectClass(), mrb.Intern("YAML"), psych.Value())
	if err := initPsychRuby(mrb, psych); err != nil {
		return err
	}
	return nil
}

func yamlLoadMode(mode int) rt.MrbFuncT {
	return func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		o, exc := parseLoadOpts(mrb, mode)
		if exc != nil {
			return exc
		}
		text, exc := yamlReadSource(mrb, mrb.GetArgsFirst())
		if exc != nil {
			return exc
		}
		return loadYAMLText(mrb, text, o)
	}
}

func yamlLoadFileMode(mode int) rt.MrbFuncT {
	return func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		o, exc := parseLoadOpts(mrb, mode)
		if exc != nil {
			return exc
		}
		path := mrb.GetArgsFirst()
		var filename string
		if path.IsString() {
			filename = mrb.String(path)
		} else if mrb.RespondTo(path, mrb.Intern("to_path")) {
			if p, err := rt.Funcall(mrb, path, "to_path"); err == nil && p.IsString() {
				filename = mrb.String(p)
			}
		}
		if filename == "" {
			return mrb.Raise(mrb.ExcGet("TypeError"), "YAML filename must be a String")
		}
		if o.filename == "" {
			o.filename = filename
		}
		if rt.IsOrbVirtualPath(filename) {
			data, ok := mrb.OrbReadAsset(filename)
			if !ok {
				return mrb.Raise(rb.ClassPath(mrb, "Psych::Exception"), "open "+filename+": no such file or directory")
			}
			return loadYAMLText(mrb, string(data), o)
		}
		file, err := os.Open(filename)
		if err != nil {
			return mrb.Raise(rb.ClassPath(mrb, "Psych::Exception"), err.Error())
		}
		defer file.Close()
		text, err := io.ReadAll(io.LimitReader(file, maxYAMLBytes+1))
		if err != nil {
			return mrb.Raise(rb.ClassPath(mrb, "Psych::Exception"), err.Error())
		}
		return loadYAMLText(mrb, string(text), o)
	}
}

// loadYAMLText: the first document of text, as o's load makes it
func loadYAMLText(mrb *rt.MrbState, text string, o *loadOpts) rt.MrbValue {
	if len(text) > maxYAMLBytes {
		return mrb.Raise(mrb.EArgumentError(), "YAML input exceeds size limit")
	}
	var document yamllib.Node
	dec := yamllib.NewDecoder(strings.NewReader(text))
	if err := dec.Decode(&document); err != nil {
		if !errors.Is(err, io.EOF) {
			return raiseYAML(mrb, syntaxError(dec, err), o)
		}
	}
	if len(document.Content) == 0 {
		switch {
		case o.hasFallback:
			return o.fallback
		case o.mode == modeUnsafe:
			return mrb.FalseValue()
		}
		return mrb.NilValue()
	}
	v, err := newDecoder(mrb, o).decode(&document, 0)
	if err != nil {
		return raiseYAML(mrb, err, o)
	}
	return v
}

func yamlReadSource(mrb *rt.MrbState, source rt.Value) (string, rt.MrbValue) {
	if source.IsString() {
		return mrb.String(source), nil
	}
	if mrb.RespondTo(source, mrb.Intern("read")) {
		v, err := rt.Funcall(mrb, source, "read")
		if err != nil {
			return "", mrb.RaiseError(err)
		}
		if v.IsNil() {
			return "", nil
		}
		return mrb.String(v), nil
	}
	return "", mrb.Raise(mrb.ExcGet("TypeError"), fmt.Sprintf("YAML source must be a String, got %s", rb.TypeName(mrb, source)))
}

// yamlLoadStream is load_stream and, with modeSafe, safe_load_stream, which
// yields only once every document is read.
func yamlLoadStream(mode int) rt.MrbFuncT {
	return func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue { return loadStream(mrb, mode) }
}

func loadStream(mrb *rt.MrbState, mode int) rt.MrbValue {
	o, exc := parseLoadOpts(mrb, mode)
	if exc != nil {
		return exc
	}
	text, exc := yamlReadSource(mrb, mrb.GetArgsFirst())
	if exc != nil {
		return exc
	}
	if len(text) > maxYAMLBytes {
		return mrb.Raise(mrb.EArgumentError(), "YAML input exceeds size limit")
	}
	blk := mrb.GetArgsBlock()
	decoder := yamllib.NewDecoder(strings.NewReader(text))
	out := mrb.AryNew()
	for {
		var document yamllib.Node
		if err := decoder.Decode(&document); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return raiseYAML(mrb, syntaxError(decoder, err), o)
		}
		rv, err := newDecoder(mrb, o).decode(&document, 0)
		if err != nil {
			return raiseYAML(mrb, err, o)
		}
		if !blk.IsNil() && mode != modeSafe {
			_, _ = rt.Yield1(mrb, blk, rv)
			if mrb.HasExc() {
				return mrb.Exc().Value()
			}
		} else {
			mrb.AryPush(out, rv)
		}
	}
	if !blk.IsNil() {
		if mode == modeSafe {
			for _, v := range rt.RArraySlice(out.Value()) {
				if _, _ = rt.Yield1(mrb, blk, v); mrb.HasExc() {
					return mrb.Exc().Value()
				}
			}
		}
		return mrb.NilValue()
	}
	return out
}

func yamlParseText(mrb *rt.MrbState, text string) rt.MrbValue {
	if strings.TrimSpace(text) == "" {
		return mrb.FalseValue()
	}
	o, _ := parseLoadOpts(mrb, modeUnsafe)
	val := loadYAMLText(mrb, text, o)
	if mrb.HasExc() {
		return val
	}
	docCls := rb.ClassPath(mrb, "Psych::Nodes::Document")
	doc, err := mrb.ObjNew(docCls)
	if err != nil {
		return mrb.RaiseError(err)
	}
	mrb.SetIV(doc.Value(), "@__value", val.Value())
	return doc
}

func yamlParse(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	text, exc := yamlReadSource(mrb, mrb.GetArgsFirst())
	if exc != nil {
		return exc
	}
	return yamlParseText(mrb, text)
}

func yamlParseFile(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	path := mrb.GetArgsFirst()
	var filename string
	if path.IsString() {
		filename = mrb.String(path)
	} else if mrb.RespondTo(path, mrb.Intern("to_path")) {
		if p, err := rt.Funcall(mrb, path, "to_path"); err == nil && p.IsString() {
			filename = mrb.String(p)
		}
	}
	if filename == "" {
		return mrb.Raise(mrb.ExcGet("TypeError"), "YAML filename must be a String")
	}
	if rt.IsOrbVirtualPath(filename) {
		data, ok := mrb.OrbReadAsset(filename)
		if !ok {
			return mrb.Raise(rb.ClassPath(mrb, "Psych::Exception"), "open "+filename+": no such file or directory")
		}
		return yamlParseText(mrb, string(data))
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return mrb.Raise(rb.ClassPath(mrb, "Psych::Exception"), err.Error())
	}
	return yamlParseText(mrb, string(data))
}

func yamlDumpStream(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	items := mrb.GetArgs().Slice()
	var buf bytes.Buffer
	psych := mrb.ModuleGet("Psych")
	for _, it := range items {
		d := mrb.Call(psych, "dump", it)
		if mrb.HasExc() {
			return mrb.Exc().Value()
		}
		buf.Write(d.Bytes())
	}
	return mrb.BytesValue(buf.Bytes())
}

func yamlDump(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	node, err := (&renc{mrb: mrb, nodes: map[uintptr]*yamllib.Node{}}).encode(args.Item(0), 0)
	if err != nil {
		if mrb.HasExc() {
			return mrb.Exc().Value()
		}
		return mrb.Raise(mrb.ExcGet("TypeError"), err.Error())
	}
	var buf bytes.Buffer
	enc := yamllib.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&yamllib.Node{Kind: yamllib.DocumentNode, Content: []*yamllib.Node{node}}); err != nil {
		return mrb.Raise(mrb.EArgumentError(), err.Error())
	}
	enc.Close()
	encoded := buf.Bytes()
	// "--- value" unless the document starts with a block collection
	prefix := "--- "
	if node.Kind == yamllib.ScalarNode && node.Value == "" && node.Tag == "!!null" {
		prefix, encoded = "---\n", nil
	} else if (node.Kind == yamllib.MappingNode || node.Kind == yamllib.SequenceNode) &&
		len(node.Content) > 0 && node.Anchor == "" && !strings.HasPrefix(node.Tag, "!ruby/") {
		prefix = "---\n"
	}
	document := mrb.BytesValue(append([]byte(prefix), encoded...))
	if output := args.Item(1); !output.IsNil() && output.Type() != rt.MrbTTHash {
		mrb.Call(output, "write", document)
		if mrb.HasExc() {
			return mrb.Exc().Value()
		}
		return output
	}
	return document
}

func yamlToYAML(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	if args.Len() == 0 {
		return mrb.Call(mrb.ModuleGet("Psych"), "dump", self)
	}
	return mrb.Call(mrb.ModuleGet("Psych"), "dump", self, args.Item(0))
}
