package codegen

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
)

// ERBNodeKind classifies a parsed ERB AST node.
type ERBNodeKind int

const (
	ERBText    ERBNodeKind = iota
	ERBExpr                // <%= ... %>
	ERBRaw                 // <%== ... %>
	ERBStmt                // <% ... %>
	ERBComment             // <%# ... %>
)

// ERBNode represents one node in a parsed ERB template.
type ERBNode struct {
	Kind ERBNodeKind
	Text string
}

// ParseERB tokenizes an ERB template string into coalesced ERBNode items,
// applying Rails Erubi whitespace/newline trimming for <%-, -%>, and
// standalone statement/comment lines.
func ParseERB(src string) ([]ERBNode, error) {
	var raw []ERBNode
	i := 0
	for i < len(src) {
		openIdx := strings.Index(src[i:], "<%")
		if openIdx < 0 {
			if i < len(src) {
				raw = append(raw, ERBNode{Kind: ERBText, Text: src[i:]})
			}
			break
		}
		openIdx += i
		if openIdx > i {
			raw = append(raw, ERBNode{Kind: ERBText, Text: src[i:openIdx]})
		}

		// Escaped <%%
		if openIdx+2 < len(src) && src[openIdx+2] == '%' {
			raw = append(raw, ERBNode{Kind: ERBText, Text: "<%"})
			i = openIdx + 3
			continue
		}

		closeIdx := strings.Index(src[openIdx+2:], "%>")
		if closeIdx < 0 {
			return nil, fmt.Errorf("ibis/codegen: unclosed ERB tag at offset %d", openIdx)
		}
		closeIdx += openIdx + 2

		inner := src[openIdx+2 : closeIdx]
		trimLeft := false
		trimRight := false

		if strings.HasPrefix(inner, "-") {
			trimLeft = true
			inner = inner[1:]
		}
		if strings.HasSuffix(inner, "-") {
			trimRight = true
			inner = inner[:len(inner)-1]
		}

		var kind ERBNodeKind
		switch {
		case strings.HasPrefix(inner, "#"):
			kind = ERBComment
			inner = inner[1:]
		case strings.HasPrefix(inner, "=="):
			kind = ERBRaw
			inner = inner[2:]
		case strings.HasPrefix(inner, "="):
			kind = ERBExpr
			inner = inner[1:]
		default:
			kind = ERBStmt
		}
		inner = strings.TrimSpace(inner)

		// Apply left trim if <%- or standalone statement/comment line
		if trimLeft && len(raw) > 0 && raw[len(raw)-1].Kind == ERBText {
			raw[len(raw)-1].Text = trimTrailingSpacesOnLine(raw[len(raw)-1].Text)
		}

		nextPos := closeIdx + 2
		if (kind == ERBStmt || kind == ERBComment) && isStandaloneTag(raw, src[nextPos:]) {
			if len(raw) > 0 && raw[len(raw)-1].Kind == ERBText {
				raw[len(raw)-1].Text = trimTrailingSpacesOnLine(raw[len(raw)-1].Text)
			}
			trimRight = true
		}

		if trimRight {
			nextPos += lenLeadingSpacesAndNewline(src[nextPos:])
		}

		if kind != ERBComment {
			raw = append(raw, ERBNode{Kind: kind, Text: inner})
		}
		i = nextPos
	}

	// Coalesce adjacent ERBText nodes
	out := make([]ERBNode, 0, len(raw))
	for _, n := range raw {
		if n.Kind == ERBText && n.Text == "" {
			continue
		}
		if n.Kind == ERBText && len(out) > 0 && out[len(out)-1].Kind == ERBText {
			out[len(out)-1].Text += n.Text
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

func trimTrailingSpacesOnLine(s string) string {
	idx := len(s)
	for idx > 0 && (s[idx-1] == ' ' || s[idx-1] == '\t') {
		idx--
	}
	return s[:idx]
}

func isStandaloneTag(prev []ERBNode, rest string) bool {
	if len(prev) > 0 && prev[len(prev)-1].Kind == ERBText {
		t := prev[len(prev)-1].Text
		nl := strings.LastIndexByte(t, '\n')
		tail := t
		if nl >= 0 {
			tail = t[nl+1:]
		}
		for i := 0; i < len(tail); i++ {
			if tail[i] != ' ' && tail[i] != '\t' {
				return false
			}
		}
	}
	return lenLeadingSpacesAndNewline(rest) > 0 || rest == ""
}

func lenLeadingSpacesAndNewline(s string) int {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i < len(s) && s[i] == '\r' {
		i++
	}
	if i < len(s) && s[i] == '\n' {
		return i + 1
	}
	return 0
}

// ERBCompileCtx configures build-time constant folding and Go lowering for CompileERB.
type ERBCompileCtx struct {
	Snap        *snapshot.Snapshot
	Locale      string
	NamedRoutes map[string]string
	Vars        map[string]string
	Conds       map[string]string
}

var (
	rxTCall     = regexp.MustCompile(`^t\s*\(?\s*[:'\"]([a-zA-Z0-9_.]+)['\"]?(?:\s*,\s*default:\s*['\"]([^'\"]*)['\"])?\s*\)?$`)
	rxRawCall   = regexp.MustCompile(`^raw\s*\((.+)\)$`)
	rxEachDo    = regexp.MustCompile(`^([a-zA-Z0-9_@.]+)\.each\s+do\s+\|([a-zA-Z0-9_]+)\|$`)
	rxIdentCall = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
)

// CompileERB lowers a parsed ERB AST into idiomatic Go statements writing to `w *bytes.Buffer`,
// constant-folding static text, I18n `t(...)` calls, named routes, and asset tags.
func CompileERB(nodes []ERBNode, ctx *ERBCompileCtx) (string, error) {
	if ctx == nil {
		ctx = &ERBCompileCtx{}
	}
	var out strings.Builder
	var staticBuf strings.Builder

	flushStatic := func() {
		if staticBuf.Len() > 0 {
			fmt.Fprintf(&out, "\tw.WriteString(%q)\n", staticBuf.String())
			staticBuf.Reset()
		}
	}

	for _, n := range nodes {
		switch n.Kind {
		case ERBText:
			staticBuf.WriteString(n.Text)

		case ERBExpr, ERBRaw:
			expr := n.Text
			isRaw := n.Kind == ERBRaw
			if m := rxRawCall.FindStringSubmatch(expr); m != nil {
				isRaw = true
				expr = strings.TrimSpace(m[1])
			}

			// 1. Constant-fold static t(...) calls
			if m := rxTCall.FindStringSubmatch(expr); m != nil {
				val := FoldT(ctx.Snap, ctx.Locale, m[1], m[2])
				if !isRaw {
					val = escHTMLBuild(val)
				}
				staticBuf.WriteString(val)
				continue
			}

			// 2. Constant-fold static named routes
			if ctx.NamedRoutes != nil {
				if route, ok := ctx.NamedRoutes[expr]; ok {
					staticBuf.WriteString(route)
					continue
				}
			}

			// 3. Constant-fold snapshot asset tags and app metadata
			if ctx.Snap != nil {
				switch expr {
				case "vite_client_tag":
					staticBuf.WriteString(ctx.Snap.Assets.ViteClientTag)
					continue
				case "vite_stylesheet_tag 'application', data: { \"turbo-track\": \"reload\" }":
					staticBuf.WriteString(ctx.Snap.Assets.ViteStylesheetTag)
					continue
				case "vite_javascript_tag 'application'":
					staticBuf.WriteString(ctx.Snap.Assets.ViteJavascriptTag)
					continue
				case "app_name":
					val := ctx.Snap.App.Name
					if !isRaw {
						val = escHTMLBuild(val)
					}
					staticBuf.WriteString(val)
					continue
				case "brand_theme_day":
					staticBuf.WriteString(ctx.Snap.App.BrandThemeDay)
					continue
				case "brand_theme_night":
					staticBuf.WriteString(ctx.Snap.App.BrandThemeNight)
					continue
				}
			}

			// 4. Special Go runtime helpers
			if expr == "csrf_meta_tags" {
				flushStatic()
				out.WriteString("\tview.WriteCSRFMetaTags(w, t.CSRFToken)\n")
				continue
			}

			// 5. Variable substitution from ctx.Vars
			if goExpr, ok := ctx.Vars[expr]; ok {
				flushStatic()
				if isRaw {
					fmt.Fprintf(&out, "\tw.WriteString(%s)\n", goExpr)
				} else {
					fmt.Fprintf(&out, "\tview.WriteEscaped(w, %s)\n", goExpr)
				}
				continue
			}

			return "", fmt.Errorf("ibis/codegen: unsupported ERB expression %q", n.Text)

		case ERBStmt:
			stmt := n.Text
			switch {
			case stmt == "else":
				flushStatic()
				out.WriteString("\t} else {\n")
			case stmt == "end":
				flushStatic()
				out.WriteString("\t}\n")
			case strings.HasPrefix(stmt, "if "):
				cond := strings.TrimSpace(strings.TrimPrefix(stmt, "if "))
				goCond, ok := resolveCond(cond, ctx.Conds)
				if !ok {
					return "", fmt.Errorf("ibis/codegen: unsupported ERB if condition %q", cond)
				}
				flushStatic()
				fmt.Fprintf(&out, "\tif %s {\n", goCond)
			case strings.HasPrefix(stmt, "elsif "):
				cond := strings.TrimSpace(strings.TrimPrefix(stmt, "elsif "))
				goCond, ok := resolveCond(cond, ctx.Conds)
				if !ok {
					return "", fmt.Errorf("ibis/codegen: unsupported ERB elsif condition %q", cond)
				}
				flushStatic()
				fmt.Fprintf(&out, "\t} else if %s {\n", goCond)
			default:
				if m := rxEachDo.FindStringSubmatch(stmt); m != nil {
					sliceExpr, ok := ctx.Vars[m[1]]
					if !ok {
						return "", fmt.Errorf("ibis/codegen: unknown collection %q in each", m[1])
					}
					flushStatic()
					fmt.Fprintf(&out, "\tfor _, %s := range %s {\n", m[2], sliceExpr)
					continue
				}
				return "", fmt.Errorf("ibis/codegen: unsupported ERB statement %q", stmt)
			}
		}
	}

	flushStatic()
	return out.String(), nil
}

func resolveCond(cond string, conds map[string]string) (string, bool) {
	if conds != nil {
		if g, ok := conds[cond]; ok {
			return g, true
		}
	}
	if rxIdentCall.MatchString(cond) && conds != nil {
		if g, ok := conds[cond]; ok {
			return g, true
		}
	}
	return "", false
}
