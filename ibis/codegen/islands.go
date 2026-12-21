package codegen

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
)

func (c *pageCompiler) islandArg(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	switch expr {
	case "true":
		return "true", true
	case "false":
		return "false", true
	case "nil":
		return "nil", true
	}
	if n, err := strconv.ParseInt(expr, 10, 64); err == nil {
		return "int64(" + strconv.FormatInt(n, 10) + ")", true
	}
	if v, ok := c.value(expr); ok {
		return v, true
	}
	return "", false
}

// rubyIslandHelper lowers a request-independent application helper that cannot
// be statically captured (e.g. contains conditionals or calls other Ruby
// methods) into a pooled Ruby island call inside the native Go renderer.
func (c *pageCompiler) rubyIslandHelper(out *strings.Builder, w string, method snapshot.Method, args []string) bool {
	if c.controller == nil || c.vm == nil || method.Closure || method.RITE == "" {
		return false
	}
	summary := AnalyzeMethod(c.vm, method)
	if summary == nil || summary.Truncated || summary.HasOptArgs || summary.Closure ||
		summary.Arity != len(args) || !summary.Effects.RequestIndependent() {
		return false
	}
	goArgs := make([]string, 0, len(args))
	for _, arg := range args {
		goArg, ok := c.islandArg(arg)
		if !ok {
			return false
		}
		goArgs = append(goArgs, goArg)
	}
	callArgs := ""
	if len(goArgs) > 0 {
		callArgs = ", " + strings.Join(goArgs, ", ")
	}
	fmt.Fprintf(out, "if islandVal, islandSafe, err := bridge.RenderHelperHTML(ctx, %q, %q%s); err != nil {\n",
		c.controller.Name, method.Name, callArgs)
	out.WriteString("return ibishttp.ErrFallback\n")
	out.WriteString("} else if islandSafe {\n")
	fmt.Fprintf(out, "%s.WriteString(islandVal)\n", w)
	out.WriteString("} else {\n")
	fmt.Fprintf(out, "view.WriteEscaped(%s, islandVal)\n", w)
	out.WriteString("}\n")
	if !containsString(c.islands, method.Name) {
		c.islands = append(c.islands, method.Name)
	}
	return true
}

// rubyIslandPartial lowers an unlowered literal partial with scalar locals
// into a pooled Ruby island call, provided we are not inside an uncached loop.
func (c *pageCompiler) rubyIslandPartial(out *strings.Builder, w, partial string, locals map[string]string) bool {
	if c.controller == nil || c.loopDepth > 0 && c.cacheDepth == 0 {
		return false
	}
	var pairs []string
	for k, rawExpr := range locals {
		goArg, ok := c.islandArg(rawExpr)
		if !ok {
			return false
		}
		pairs = append(pairs, fmt.Sprintf("%q: %s", k, goArg))
	}
	localsLiteral := "nil"
	if len(pairs) > 0 {
		localsLiteral = "map[string]any{" + strings.Join(pairs, ", ") + "}"
	}
	fmt.Fprintf(out, "if islandHTML, err := bridge.RenderPartialHTML(ctx, %q, %q, %s); err != nil {\n",
		c.controller.Name, partial, localsLiteral)
	out.WriteString("return ibishttp.ErrFallback\n")
	out.WriteString("} else {\n")
	fmt.Fprintf(out, "%s.WriteString(islandHTML)\n", w)
	out.WriteString("}\n")
	tag := "partial:" + partial
	if !containsString(c.islands, tag) {
		c.islands = append(c.islands, tag)
	}
	return true
}
