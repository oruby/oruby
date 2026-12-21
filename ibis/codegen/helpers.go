package codegen

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/token"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type helperOperand struct {
	option string
	arg    snapshot.HelperArg
	expr   string
	valid  string
}

func helperLiteral(kind, value string) helperOperand {
	return helperOperand{arg: snapshot.HelperArg{Kind: kind, Value: value}}
}

func (c *pageCompiler) helperValue(expr string) (helperOperand, bool) {
	if expr == "notice" {
		return helperLiteral("nil", ""), true
	}
	goExpr, ok := c.value(expr)
	if !ok {
		return helperOperand{}, false
	}
	if text, err := strconv.Unquote(goExpr); err == nil {
		return helperLiteral("string", text), true
	}
	operand := helperOperand{expr: goExpr}
	// Nullable ActiveRecord strings must retain nil. In particular link_to
	// uses the URL as its label for nil, and a nil tag option is omitted.
	if dot := strings.LastIndexByte(expr, '.'); dot >= 0 {
		if b, found := c.resolve(expr[:dot]); found && !b.collection && b.goExpr != "" {
			if col := columnByName(b.model, expr[dot+1:]); col != nil && snapshot.GoType(col.Type, col.Nullable) == "sql.NullString" {
				operand.valid = b.goExpr + "." + goIdent(col.Name) + ".Valid"
			}
		}
	}
	return operand, true
}

func helperPath(expr string) helperOperand {
	if text, err := strconv.Unquote(expr); err == nil {
		return helperLiteral("string", text)
	}
	return helperOperand{expr: expr, arg: snapshot.HelperArg{Path: true}}
}

func (c *pageCompiler) standardHTML(name string) bool {
	return c.controller != nil && c.controller.NativeHTMLHelpers[name] &&
		c.controller.NativeHTMLHelpers["content_tag"]
}

func helperOptionName(name string) bool {
	// These HTML attributes have ordinary string escaping semantics.
	return containsString([]string{"class", "id", "title", "role", "aria-label", "data-test"}, name)
}

func validTagName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if r >= 'a' && r <= 'z' || (i > 0 && (r >= '0' && r <= '9' || r == '-')) {
			continue
		}
		return false
	}
	return true
}

func (c *pageCompiler) contentTag(out *strings.Builder, w string, args []string) bool {
	if !c.standardHTML("content_tag") || len(args) < 2 || !strings.HasPrefix(args[0], ":") {
		return false
	}
	tag := strings.TrimPrefix(args[0], ":")
	if !validTagName(tag) {
		return false
	}
	body, ok := c.helperValue(args[1])
	if !ok {
		return false
	}
	operands := []helperOperand{helperLiteral("symbol", tag), body}
	seen := map[string]bool{}
	for _, option := range args[2:] {
		key, value, ok := strings.Cut(option, ":")
		if !ok || !helperOptionName(key) || seen[key] {
			return false
		}
		operand, ok := c.helperValue(strings.TrimSpace(value))
		if !ok {
			return false
		}
		operand.option = key
		operands = append(operands, operand)
		seen[key] = true
	}
	return c.emitHelper(out, w, "content_tag", "", operands)
}

// A user-defined helper may be captured when its actual resolved bytecode is
// a direct wrapper around the verified ActionView content_tag helper. Every
// operand must be a literal or a positional argument, and its return must be
// the helper's result. Arbitrary Ruby (including hidden state) stays in Rails.
func contentTagWrapper(vm *pure.MrbState, method snapshot.Method, arity int) bool {
	if arity > 14 {
		return false
	}
	d := readMethodArity(vm, method, arity)
	if d == nil || len(d.ops) < 5 {
		return AnalyzeMethod(vm, method).IsContentTagWrapper(arity)
	}
	call, ret := d.ops[len(d.ops)-2], d.ops[len(d.ops)-1]
	if call.Op != pure.OpSSEND || d.symbol(call.B) != "content_tag" || call.C&15 != 2 ||
		ret.Op != pure.OpRETURN || ret.A != call.A {
		return AnalyzeMethod(vm, method).IsContentTagWrapper(arity)
	}
	keywords := int(call.C >> 4)
	if keywords > 14 {
		return false
	}
	operands := d.ops[1 : len(d.ops)-2]
	if len(operands) != 2+2*keywords {
		return false
	}
	seen := map[string]bool{}
	for i, op := range operands {
		if op.A != call.A+1+uint32(i) {
			return false
		}
		if i == 0 {
			if op.Op != pure.OpLOADSYM || !validTagName(d.symbol(op.B)) {
				return false
			}
		} else if i >= 2 && i%2 == 0 {
			name := d.symbol(op.B)
			if op.Op != pure.OpLOADSYM || !helperOptionName(name) || seen[name] {
				return false
			}
			seen[name] = true
		} else {
			switch op.Op {
			case pure.OpMOVE:
				if op.B == 0 || int(op.B) > arity {
					return false
				}
			case pure.OpSTRING:
				if int(op.B) >= len(d.irep.Pool) {
					return false
				}
			case pure.OpLOADNIL:
			default:
				return false
			}
		}
	}
	return true
}

// An interpolated string helper consists of an initial literal, a sequence
// of literal/argument string concatenations and the returned string. ERB
// applies HTML escaping to the plain Ruby string during capture.
func stringHelper(vm *pure.MrbState, method snapshot.Method, arity int) bool {
	if arity > 14 {
		return false
	}
	d := readMethodArity(vm, method, arity)
	if d == nil || len(d.ops) < 3 {
		return AnalyzeMethod(vm, method).IsPureStringExpr(arity)
	}
	first, ret := d.ops[1], d.ops[len(d.ops)-1]
	if first.Op != pure.OpSTRING || first.A <= uint32(arity) || ret.Op != pure.OpRETURN || ret.A != first.A {
		return AnalyzeMethod(vm, method).IsPureStringExpr(arity)
	}
	ops := d.ops[2 : len(d.ops)-1]
	if len(ops)%2 != 0 {
		return false
	}
	for i := 0; i < len(ops); i += 2 {
		value, concat := ops[i], ops[i+1]
		if value.A != first.A+1 || concat.Op != pure.OpSTRCAT || concat.A != first.A {
			return false
		}
		if value.Op == pure.OpMOVE {
			if value.B == 0 || int(value.B) > arity {
				return false
			}
		} else if value.Op != pure.OpSTRING {
			return false
		}
	}
	return true
}

func (c *pageCompiler) customHTMLHelper(out *strings.Builder, w, expr string) bool {
	if c.controller == nil || c.vm == nil {
		return false
	}
	name, argsText, ok := strings.Cut(expr, "(")
	if ok {
		if !strings.HasSuffix(argsText, ")") {
			return false
		}
		argsText = strings.TrimSuffix(argsText, ")")
	} else {
		name, argsText, _ = strings.Cut(expr, " ")
	}
	args := splitRubyArgs(argsText)
	if len(args) == 0 && strings.TrimSpace(argsText) != "" {
		return false
	}
	for _, method := range c.controller.Helpers {
		if method.Name != name || !token.IsIdentifier("ibisHelper"+goIdent(name)) {
			continue
		}
		if (c.standardHTML("content_tag") && contentTagWrapper(c.vm, method, len(args))) ||
			(c.snap.App.NativeStringHelpers && stringHelper(c.vm, method, len(args))) {
			operands := make([]helperOperand, 0, len(args))
			for _, arg := range args {
				operand, ok := c.helperValue(arg)
				if !ok {
					return false
				}
				operands = append(operands, operand)
			}
			return c.emitHelper(out, w, name, method.RITE, operands)
		}
		if c.rubyIslandHelper(out, w, method, args) {
			return true
		}
	}
	return false
}

func helperKey(spec snapshot.HelperSpec) string {
	data, err := json.Marshal(spec)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func helperName(spec snapshot.HelperSpec) string {
	return "ibisHelper" + goIdent(spec.Name) + spec.Key[:16]
}

func helperSlots(spec snapshot.HelperSpec) int {
	n := 0
	for _, arg := range spec.Args {
		if arg.Kind == "slot" {
			n = max(n, arg.Slot+1)
		}
	}
	for _, option := range spec.Options {
		if option.Arg.Kind == "slot" {
			n = max(n, option.Arg.Slot+1)
		}
	}
	return n
}

func validHelperTemplate(template snapshot.CapturedHelper, n int) bool {
	if template.Error != "" {
		return false
	}
	seen := make([]bool, n)
	for _, part := range template.Parts {
		if part.Slot != nil {
			if *part.Slot < 0 || *part.Slot >= n {
				return false
			}
			seen[*part.Slot] = true
		}
	}
	for _, used := range seen {
		if !used {
			return false
		}
	}
	return true
}

func (c *pageCompiler) emitHelper(out *strings.Builder, w, name, body string, operands []helperOperand) bool {
	for i, operand := range operands {
		if operand.valid != "" {
			variants := append([]helperOperand(nil), operands...)
			variants[i].valid = ""
			fmt.Fprintf(out, "if %s {\n", operand.valid)
			if !c.emitHelper(out, w, name, body, variants) {
				return false
			}
			variants[i] = helperLiteral("nil", "")
			variants[i].option = operand.option
			out.WriteString("} else {\n")
			if !c.emitHelper(out, w, name, body, variants) {
				return false
			}
			out.WriteString("}\n")
			return true
		}
	}
	spec := snapshot.HelperSpec{Controller: c.controller.Name, Name: name, Body: body, Args: []snapshot.HelperArg{}}
	var inputs []string
	for _, operand := range operands {
		arg := operand.arg
		if operand.expr != "" {
			arg.Kind = "slot"
			arg.Slot = len(inputs)
			inputs = append(inputs, operand.expr)
		}
		if operand.option == "" {
			spec.Args = append(spec.Args, arg)
		} else {
			spec.Options = append(spec.Options, snapshot.HelperOption{Name: operand.option, Arg: arg})
		}
	}
	spec.Key = helperKey(spec)
	c.helpers = append(c.helpers, spec)
	if c.capturePlanning {
		return true
	}
	template, ok := c.snap.Helpers[spec.Key]
	if !ok || !validHelperTemplate(template, len(inputs)) {
		c.failure = "helper capture unavailable: " + name
		if template.Error != "" {
			c.failure += ": " + template.Error
		} else if c.snap.HelperCaptureError != "" {
			c.failure += ": " + c.snap.HelperCaptureError
		}
		return false
	}
	if len(inputs) == 0 {
		for _, part := range template.Parts {
			fmt.Fprintf(out, "%s.WriteString(%q)\n", w, part.Text)
		}
	} else {
		fmt.Fprintf(out, "%s(%s, %s)\n", helperName(spec), w, strings.Join(inputs, ", "))
	}
	return true
}

func emitHelperFunctions(b *bytes.Buffer, snap *snapshot.Snapshot, pages []*compiledPage) {
	seen := map[string]bool{}
	for _, page := range pages {
		for _, spec := range page.helpers {
			n := helperSlots(spec)
			if seen[spec.Key] || n == 0 {
				continue
			}
			template, ok := snap.Helpers[spec.Key]
			if !ok || !validHelperTemplate(template, n) {
				continue
			}
			seen[spec.Key] = true
			fmt.Fprintf(b, "func %s(w *bytes.Buffer", helperName(spec))
			for i := 0; i < n; i++ {
				fmt.Fprintf(b, ", arg%d string", i)
			}
			b.WriteString(") {\n")
			for _, part := range template.Parts {
				if part.Slot == nil {
					fmt.Fprintf(b, "w.WriteString(%q)\n", part.Text)
				} else {
					fmt.Fprintf(b, "view.WriteEscaped(w, arg%d)\n", *part.Slot)
				}
			}
			b.WriteString("}\n")
		}
	}
}
