package codegen

import (
	"bytes"
	"fmt"
	"go/format"
	"html"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type compiledPage struct {
	route                snapshot.Route
	plan                 *queryPlan
	name                 string
	body                 string
	allowModern          bool
	browserOnly          bool
	json                 bool
	helpers              []snapshot.HelperSpec
	sessionAccess        bool
	sessionKeys          []string
	auth                 *authPlan
	fused                *fusedQuery
	excludedPaths        []string
	excludedPrefixes     []string
	variantGroup         string
	conditions           []parameterCondition
	locale               *localePlan
	islands              []string
	policyIslands        []string
	hostGuardIslands     []string
	contextGuardIslands  []string
	hostContextIslands   []hostContextIsland
	abilityChecks        []abilityCheck
	resourceSetters      []resourceSetterSpec
	staticHeaders        map[string]string
	controllerName       string
	constraints          map[string]routeConstraint
	optionalLocalePrefix bool
	defaultLocale        string
	fastKind             string
	cacheTTLSeconds      int
	poll                 *pollPlan
	authCachedHTML       *authCachedHTMLPlan
	redirectStatus       int
	redirectTarget       string
	redirectParams       []string
	optionalAuthCookies  []string
	mutation             *mutationPlan
}

func supportedFrameworkCallback(cb snapshot.Callback) bool {
	for _, suffix := range []string{
		"/action_controller/metal/request_forgery_protection.rb",
		"/action_text/engine.rb",
		"/turbo/request_id_tracking.rb",
		"/action_controller/metal/allow_browser.rb",
		"/importmap/engine.rb",
		"/propshaft/railtie.rb",
	} {
		if strings.Contains(cb.Source, "/gems/") && strings.HasSuffix(cb.Source, suffix) {
			return !cb.Conditional
		}
	}
	return false
}

func supportedMiddleware(snap *snapshot.Snapshot) bool {
	if len(snap.Middleware) == 0 {
		return false
	}
	allowed := []string{
		"ActionDispatch::HostAuthorization", "Rack::Sendfile", "ActionDispatch::Static", "Propshaft::Server",
		"ActionDispatch::Executor", "ActionDispatch::ServerTiming", "ActiveSupport::Cache::Strategy::LocalCache",
		"Rack::Runtime", "Rack::MethodOverride", "ActionDispatch::RequestId", "ActionDispatch::RemoteIp",
		"Propshaft::QuietAssets", "Rails::Rack::SilenceRequest", "Rails::Rack::Logger", "ActionDispatch::ShowExceptions",
		"ActionDispatch::DebugExceptions", "ActionDispatch::ActionableExceptions", "ActionDispatch::Callbacks",
		"ActiveRecord::Migration::CheckPending", "ActionDispatch::Cookies", "ActionDispatch::Session::CookieStore",
		"ActionDispatch::Flash", "ActionDispatch::ContentSecurityPolicy::Middleware", "Rack::Head", "Rack::ConditionalGet", "Rack::ETag", "Rack::TempfileReaper",
	}
	testOnly := []string{"ActionDispatch::Reloader", "WebConsole::Middleware", "ViteRuby::DevServerProxy"}
	for _, middleware := range snap.Middleware {
		if containsString(allowed, middleware) || containsString(snap.MiddlewareIgnore, middleware) {
			continue
		}
		if snap.App.Environment == "test" && containsString(testOnly, middleware) {
			continue
		}
		if probe, ok := snap.MiddlewareProbes[middleware]; ok && probe.PassThrough && !probe.MutatesHeaders {
			continue
		}
		return false
	}
	for _, required := range []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"} {
		if !containsString(snap.Middleware, required) {
			return false
		}
	}
	return true
}

func middlewareExcludedPrefixes(snap *snapshot.Snapshot) []string {
	var prefixes []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || p == "/" {
			return
		}
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		p = strings.TrimRight(p, "/")
		if p != "" && !containsString(prefixes, p) {
			prefixes = append(prefixes, p)
		}
	}
	for _, p := range snap.FallbackPrefixes {
		add(p)
	}
	for _, mw := range snap.Middleware {
		if probe, ok := snap.MiddlewareProbes[mw]; ok && probe.ExcludePrefix != "" {
			add(probe.ExcludePrefix)
		}
	}
	return prefixes
}

func routeMatchesExcludedPrefix(pattern string, prefixes []string) string {
	clean := strings.TrimSuffix(pattern, "(.:format)")
	for _, prefix := range prefixes {
		if clean == prefix || strings.HasPrefix(clean, prefix+"/") {
			return prefix
		}
	}
	return ""
}

var stylesheetHref = regexp.MustCompile(`<link rel="stylesheet" href="([^"]+)"`)

func stylesheetPreloads(snap *snapshot.Snapshot) string {
	asset := snap.Assets.StaticHelpers[`stylesheet_link_tag :app, "data-turbo-track": "reload"`]
	var links []string
	for _, match := range stylesheetHref.FindAllStringSubmatch(asset, -1) {
		href := html.UnescapeString(match[1])
		if strings.ContainsAny(href, "<>\r\n") {
			continue
		}
		links = append(links, "<"+href+">; rel=preload; as=style; nopush")
	}
	return strings.Join(links, ",")
}

type routeConstraint struct {
	allow   string
	exclude string
}

func stripRubyRegexGroup(raw string) (inner, flags string) {
	inner = raw
	for _, prefix := range []string{"(?-mix:", "(?i-mx:", "(?m-ix:", "(?x-mi:"} {
		if strings.HasPrefix(inner, prefix) && strings.HasSuffix(inner, ")") {
			if strings.HasPrefix(prefix, "(?i") {
				flags = "(?i)"
			}
			inner = inner[len(prefix) : len(inner)-1]
			break
		}
	}
	return inner, flags
}

func anchorConstraintRegex(inner, flags string) (string, bool) {
	if inner == "" {
		return "", false
	}
	anchored := inner
	if !strings.HasPrefix(anchored, "^") && !strings.HasPrefix(anchored, `\A`) {
		anchored = "^(?:" + flags + inner + ")$"
	} else if flags != "" && !strings.HasPrefix(anchored, "(?i)") {
		anchored = flags + anchored
	}
	if _, err := regexp.Compile(anchored); err != nil {
		return "", false
	}
	return anchored, true
}

func normalizeConstraintRegex(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	inner, flags := stripRubyRegexGroup(raw)
	return anchorConstraintRegex(inner, flags)
}

func parseConstraintRegex(raw string) (allow, exclude string, ok bool) {
	if raw == "" {
		return "", "", false
	}
	inner, flags := stripRubyRegexGroup(raw)
	if strings.HasPrefix(inner, "(?!") {
		depth := 1
		escaped := false
		closeIdx := -1
		for i := 3; i < len(inner); i++ {
			ch := inner[i]
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '(' {
				depth++
			} else if ch == ')' {
				depth--
				if depth == 0 {
					closeIdx = i
					break
				}
			}
		}
		if closeIdx < 0 {
			return "", "", false
		}
		negBody := inner[3:closeIdx]
		negBody = strings.TrimSuffix(negBody, `\z`)
		negBody = strings.TrimSuffix(negBody, "$")
		if negBody == "" {
			return "", "", false
		}
		negAnchored := "^(?:" + flags + negBody + ")$"
		if strings.HasPrefix(negBody, "(?i)") {
			negAnchored = "^(?:" + negBody + ")$"
		}
		if _, err := regexp.Compile(negAnchored); err != nil {
			return "", "", false
		}
		rest := inner[closeIdx+1:]
		if rest != "" {
			allowNorm, allowOK := anchorConstraintRegex(rest, flags)
			if !allowOK {
				return "", "", false
			}
			allow = allowNorm
		}
		return allow, negAnchored, true
	}
	allowNorm, allowOK := anchorConstraintRegex(inner, flags)
	return allowNorm, "", allowOK
}

func routePatternParams(pattern string) map[string]bool {
	out := map[string]bool{}
	trimmed := strings.TrimSuffix(pattern, "(.:format)")
	for _, part := range strings.Split(trimmed, "/") {
		part = strings.TrimPrefix(strings.TrimSuffix(part, ")"), "(")
		if strings.HasPrefix(part, ":") {
			name, _, _ := strings.Cut(part[1:], ".")
			if name != "" {
				out[name] = true
			}
		}
	}
	return out
}

func validateRouteConstraints(r snapshot.Route) (map[string]routeConstraint, string) {
	params := routePatternParams(r.Pattern)
	out := map[string]routeConstraint{}
	for k, v := range r.Constraints {
		if !params[k] {
			return nil, "unsupported route constraint: " + k
		}
		allow, exclude, ok := parseConstraintRegex(v)
		if !ok {
			return nil, "unsupported regex constraint: " + k
		}
		out[k] = routeConstraint{allow: allow, exclude: exclude}
	}
	for k, v := range r.Requirements {
		if k == "controller" || k == "action" {
			continue
		}
		if k == "format" && (v == "html" || v == "json") && strings.HasSuffix(r.Pattern, "(.:format)") {
			continue
		}
		if !params[k] {
			return nil, "unsupported route requirement: " + k
		}
		if _, exists := out[k]; !exists {
			allow, exclude, ok := parseConstraintRegex(v)
			if !ok {
				return nil, "unsupported regex requirement: " + k
			}
			out[k] = routeConstraint{allow: allow, exclude: exclude}
		}
	}
	return out, ""
}

func expandOptionalLocaleRoute(snap *snapshot.Snapshot, r snapshot.Route) (snapshot.Route, string, bool) {
	if !strings.Contains(r.Pattern, "(/:locale)") {
		return r, "", false
	}
	defLoc := r.Defaults["locale"]
	if defLoc == "" && snap != nil {
		defLoc = snap.App.DefaultLocale
	}
	if defLoc == "" {
		return r, "", false
	}
	expanded := r
	expanded.Pattern = strings.Replace(r.Pattern, "(/:locale)", "/:locale", 1)
	if !containsString(expanded.RequiredParts, "locale") {
		expanded.RequiredParts = append(append([]string(nil), r.RequiredParts...), "locale")
	}
	return expanded, defLoc, true
}

var redirectPlaceholder = regexp.MustCompile(`%\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)

func compileFastPathRoute(r snapshot.Route, serial int) (*compiledPage, bool) {
	if r.Verb != "GET" || r.DynamicConstraint {
		return nil, false
	}
	constraints, reason := validateRouteConstraints(r)
	if reason != "" {
		return nil, false
	}
	if r.RedirectTarget != "" {
		params := routePatternParams(r.Pattern)
		var used []string
		for _, m := range redirectPlaceholder.FindAllStringSubmatch(r.RedirectTarget, -1) {
			if !params[m[1]] {
				return nil, false
			}
			if !containsString(used, m[1]) {
				used = append(used, m[1])
			}
		}
		status := r.RedirectStatus
		if status == 0 {
			status = 301
		}
		return &compiledPage{
			route:          r,
			plan:           &queryPlan{Fresh: true},
			name:           fmt.Sprintf("ibisPage%d", serial),
			constraints:    constraints,
			fastKind:       "redirect",
			redirectStatus: status,
			redirectTarget: r.RedirectTarget,
			redirectParams: used,
		}, true
	}
	if r.Controller == "rails/health" && r.Action == "show" && len(constraints) == 0 && !strings.ContainsAny(strings.TrimSuffix(r.Pattern, "(.:format)"), ":*()") {
		return &compiledPage{
			route:    r,
			plan:     &queryPlan{Fresh: true},
			name:     fmt.Sprintf("ibisPage%d", serial),
			fastKind: "health",
		}, true
	}
	return nil, false
}

func isNonGETRequestCall(v *SymVal) bool {
	if v == nil || v.Kind != SymCall || v.Recv == nil || v.Recv.Kind != SymCall || v.Recv.Method != "request" {
		return false
	}
	switch v.Method {
	case "post?", "patch?", "put?", "delete?":
		return true
	}
	return false
}

func procConditionAlwaysFalseOnGET(vm *pure.MrbState, proc snapshot.Method) bool {
	s := AnalyzeMethod(vm, proc)
	if s == nil || s.Truncated || len(s.Paths) == 0 {
		return false
	}
	for _, p := range s.Paths {
		if p.Return != nil && ((p.Return.Kind == SymBool && !p.Return.Bool) || p.Return.Kind == SymNil) {
			continue
		}
		if isNonGETRequestCall(p.Return) {
			continue
		}
		falsyReturn := false
		hasNonGETGuard := false
		for _, g := range p.Guards {
			if !g.Truthy && g.Cond != nil && g.Cond == p.Return {
				falsyReturn = true
				break
			}
			if g.Truthy && isNonGETRequestCall(g.Cond) {
				hasNonGETGuard = true
				break
			}
		}
		if falsyReturn || hasNonGETGuard {
			continue
		}
		return false
	}
	return true
}

func compilePage(vm *pure.MrbState, snap *snapshot.Snapshot, r snapshot.Route, serial int, jsonFormat, capturePlanning bool, variant *queryCase) (*compiledPage, string) {
	if r.Verb != "GET" || r.DynamicConstraint || r.Endpoint != "ActionDispatch::Routing::RouteSet::Dispatcher" {
		return nil, "unsupported HTTP verb, route endpoint or constraint"
	}
	if reqFmt := r.Requirements["format"]; reqFmt != "" {
		if !jsonFormat && reqFmt != "html" {
			return nil, "route requires non-HTML format: " + reqFmt
		}
		if jsonFormat && reqFmt != "json" {
			return nil, "route requires non-JSON format: " + reqFmt
		}
	}
	constraints, reason := validateRouteConstraints(r)
	if reason != "" {
		return nil, reason
	}
	var controller *snapshot.Controller
	for i := range snap.Controllers {
		if snap.Controllers[i].Path == r.Controller {
			controller = &snap.Controllers[i]
			break
		}
	}
	resolvedLayout, layoutBrowserOnly := resolveControllerLayout(vm, controller, r.Action, jsonFormat)
	if controller == nil || (!jsonFormat && resolvedLayout == "") || !controller.NativeView {
		return nil, "controller missing, dynamic layout or overridden rendering method"
	}
	var action snapshot.Method
	for _, method := range controller.Actions {
		if method.Name == r.Action {
			action = method
			break
		}
	}
	queryMethod := action
	plan := lowerQueryCase(vm, snap, queryMethod, nil, variant)
	var hasBrowserPolicy, unknownBrowserPolicy bool
	var sessionKeys []string
	var auth *authPlan
	var locale *localePlan
	localeSelected := false
	browserOnly := layoutBrowserOnly
	var browserCaches []string
	var policyIslands []string
	var hostGuardIslands []string
	var contextGuardIslands []string
	var hostContextIslands []hostContextIsland
	var abilityChecks []abilityCheck
	var resourceSetters []resourceSetterSpec
	var staticHeaders map[string]string
	var optionalAuthCookies []string
	setCurrentAttrs := map[string]bool{}
	for _, cb := range controller.Callbacks {
		if cb.DynamicCondition {
			// Rails evaluates conditions in order. A leading action filter
			// can exclude this action before any dynamic condition runs.
			if (len(cb.LeadingOnly) != 0 && !containsString(cb.LeadingOnly, r.Action)) || containsString(cb.LeadingExcept, r.Action) {
				continue
			}
			skipForGET := false
			for _, ifProc := range cb.IfProcs {
				if procConditionAlwaysFalseOnGET(vm, ifProc) || procConditionFalseOnUnsetCurrent(vm, ifProc, setCurrentAttrs) {
					skipForGET = true
					break
				}
			}
			if skipForGET {
				continue
			}
			if !cb.ResolvedConditions || len(cb.IfMethods)+len(cb.UnlessMethods) == 0 {
				return nil, "callback has dynamic condition: " + cb.Filter
			}
			for _, condition := range append(append([]string(nil), cb.IfMethods...), cb.UnlessMethods...) {
				cache, ok := browserRequestPredicate(vm, controller, condition)
				if !ok {
					return nil, "callback has dynamic condition: " + cb.Filter
				}
				if cache != "" {
					browserCaches = append(browserCaches, cache)
				}
			}
			if (len(cb.Only) != 0 && !containsString(cb.Only, r.Action)) || containsString(cb.Except, r.Action) {
				continue
			}
			browserOnly = true
			// Every proved API predicate is false on the admitted request.
			if len(cb.IfMethods) != 0 {
				continue
			}
			cb.Conditional = false
		}
		if (len(cb.Only) != 0 && !containsString(cb.Only, r.Action)) || containsString(cb.Except, r.Action) {
			continue
		}
		if supportedFrameworkCallback(cb) {
			if strings.HasSuffix(cb.Source, "/action_controller/metal/allow_browser.rb") {
				hasBrowserPolicy = true
				unknownBrowserPolicy = unknownBrowserPolicy || cb.BrowserPolicy != "modern"
			}
			continue
		}
		if controller.NativeSessionAccess && cb.Kind == "before" && cb.Method != nil {
			if key := sessionGuard(vm, *cb.Method); key != "" {
				if !containsString(sessionKeys, key) {
					sessionKeys = append(sessionKeys, key)
				}
				continue
			}
		}
		if auth == nil && cb.Kind == "before" {
			if cb.Method != nil {
				auth = lowerAuthentication(vm, snap, controller, *cb.Method)
			}
			if auth == nil {
				auth = lowerDeviseAuthentication(vm, snap, controller, cb)
			}
			if auth != nil {
				browserOnly = browserOnly || auth.browserOnly
				if auth.browserCache != "" {
					browserCaches = append(browserCaches, auth.browserCache)
				}
				setCurrentAttrs[auth.context.Name+"."+auth.context.Attribute] = true
				for _, del := range auth.context.Delegates {
					setCurrentAttrs[auth.context.Name+"."+del] = true
				}
				continue
			}
			if cb.Method != nil {
				if optCookie, ok := lowerOptionalResume(vm, snap, controller, *cb.Method); ok {
					if !containsString(optionalAuthCookies, optCookie) {
						optionalAuthCookies = append(optionalAuthCookies, optCookie)
					}
					browserOnly = true
					continue
				}
			}
		}
		if cb.Kind == "before" && cb.Method != nil {
			if selector, tenantAttrs := lowerLocaleCallbackWithTenant(vm, snap, auth, *cb.Method, r.RequiredParts); selector != nil {
				if localeSelected {
					return nil, "multiple locale selectors"
				}
				localeSelected = true
				if !selector.staticDefault {
					locale = selector
				}
				for _, attr := range tenantAttrs {
					setCurrentAttrs[attr] = true
				}
				continue
			}
		}
		if auth != nil && cb.Kind == "before" && cb.Method != nil {
			if auth.resume != "" && authenticationResumeName(vm, *cb.Method) == auth.resume {
				continue
			}
			if auth.lowerContextCallback(vm, snap, *cb.Method) || auth.lowerContextGuard(vm, snap, *cb.Method) {
				continue
			}
			if setAttr, ok := auth.lowerSlugOrIDContextCallback(vm, snap, *cb.Method, r.RequiredParts); ok {
				if setAttr != "" {
					setCurrentAttrs[setAttr] = true
				}
				continue
			}
		}
		if plan == nil && emptyAction(vm, action) && cb.Kind == "before" && cb.Method != nil {
			plan = lowerQuery(vm, snap, *cb.Method)
			if plan != nil && plan.Param != "" {
				queryMethod = *cb.Method
				continue
			}
		}
		if cb.Kind == "before" && cb.CanCan != nil && auth != nil && r.Verb == "GET" {
			switch cb.CanCan.Method {
			case "load_and_authorize_resource", "authorize_resource", "load_resource":
				resName := cb.CanCan.Resource
				resClass := cb.CanCan.ClassName
				if resClass == "" && resName != "" {
					if m := modelByName(snap, goIdent(resName)); m != nil {
						resClass = m.Name
					} else {
						resClass = goIdent(resName)
					}
				}
				if resClass != "" {
					userExpr := ""
					for _, cand := range []string{"Current.user.id", "current_user.id", auth.context.Name + "." + auth.context.Attribute + ".id"} {
						if u, _ := auth.field(snap, cand, "int64"); u != "" {
							userExpr = u
							break
						}
					}
					if userExpr != "" {
						resIDExpr := ""
						if resName != "" {
							if expr, col := auth.field(snap, "Current."+resName+".id", "int64"); col != nil && expr != "" {
								resIDExpr = expr
							}
						}
						if resIDExpr == "" && !containsString(r.RequiredParts, "id") {
							resIDExpr = "int64(0)"
						}
						if resIDExpr != "" {
							if cb.CanCan.Method != "load_resource" {
								abilityChecks = append(abilityChecks, abilityCheck{
									action:        r.Action,
									targetExpr:    resName,
									resourceClass: resClass,
									resourceID:    resIDExpr,
									userID:        userExpr,
								})
							}
							continue
						}
					}
				}
			}
		}
		if cb.Kind == "before" && cb.Method != nil && !cb.DynamicCondition && cb.Filter != "" {
			if auth != nil {
				if isCurrentContextIvarAlias(vm, controller, *cb.Method, setCurrentAttrs) {
					continue
				}
				if isOptionalPathParamNoopSetter(vm, *cb.Method, r.RequiredParts) {
					continue
				}
				if rs, ok := extractReadOnlyResourceSetter(vm, snap, controller, auth, *cb.Method, r.RequiredParts); ok {
					resourceSetters = append(resourceSetters, *rs)
					continue
				}
			}
			if isUnsetCurrentGuard(vm, *cb.Method, setCurrentAttrs) {
				continue
			}
			if auth != nil && isCurrentContextGuardCallback(vm, controller, *cb.Method, setCurrentAttrs) {
				if !containsString(contextGuardIslands, cb.Filter) {
					contextGuardIslands = append(contextGuardIslands, cb.Filter)
				}
				continue
			}
			if isHostOnlyGuardCallback(vm, *cb.Method) {
				if !containsString(hostGuardIslands, cb.Filter) {
					hostGuardIslands = append(hostGuardIslands, cb.Filter)
				}
				continue
			}
			if ivars, ok := extractHostContextCallback(vm, *cb.Method); ok {
				hostContextIslands = append(hostContextIslands, hostContextIsland{filter: cb.Filter, ivars: ivars})
				continue
			}
			if hdrs, ok := extractStaticResponseHeaders(vm, *cb.Method); ok {
				if staticHeaders == nil {
					staticHeaders = map[string]string{}
				}
				for k, v := range hdrs {
					staticHeaders[k] = v
				}
				continue
			}
			if summary := AnalyzeMethod(vm, *cb.Method); summary != nil && !summary.Truncated &&
				!summary.HasOptArgs && !summary.Closure && summary.Arity == 0 && summary.Effects.RequestIndependent() {
				if !containsString(policyIslands, cb.Filter) {
					policyIslands = append(policyIslands, cb.Filter)
				}
				continue
			}
		}
		return nil, "unsupported callback: " + cb.Kind + " " + cb.Filter
	}
	if browserOnly && (jsonFormat || (r.Defaults["format"] != "" && r.Defaults["format"] != "html")) {
		return nil, "browser authentication requires HTML"
	}
	if unknownBrowserPolicy {
		return nil, "unsupported browser policy"
	}
	actionEmpty := false
	if auth != nil && queryMethod == action {
		if act, targetExpr, rem, ok := extractLeadingAuthorize(vm, action); ok {
			resExpr, resCol := auth.field(snap, targetExpr+".id", "int64")
			userExpr := ""
			for _, cand := range []string{"Current.user.id", "current_user.id", auth.context.Name + "." + auth.context.Attribute + ".id"} {
				if u, _ := auth.field(snap, cand, "int64"); u != "" {
					userExpr = u
					break
				}
			}
			bindings := auth.bindings(snap)
			tb, tok := bindings[targetExpr]
			if resCol != nil && resExpr != "" && userExpr != "" && tok && tb.model != nil {
				abilityChecks = append(abilityChecks, abilityCheck{
					action:        act,
					targetExpr:    targetExpr,
					resourceClass: tb.model.Name,
					resourceID:    resExpr,
					userID:        userExpr,
				})
				if rem == nil {
					actionEmpty = true
				} else {
					plan = lowerQueryCaseOps(vm, snap, action, auth, variant, rem)
				}
			}
		} else {
			plan = lowerQueryCase(vm, snap, action, auth, variant)
		}
	}
	if plan == nil && variant == nil && len(abilityChecks) == 0 {
		plan = lowerRansackUnfiltered(vm, snap, auth, action, jsonFormat)
	}
	isJSONAction := jsonFormat || actionRendersJSON(vm, action)
	buildAuthCachedHTMLPage := func(p *queryPlan) (*compiledPage, bool) {
		if auth == nil || variant != nil {
			return nil, false
		}
		ac := tryLowerAuthCachedHTML(vm, snap, controller, action, auth, abilityChecks, resourceSetters, p)
		if ac == nil {
			return nil, false
		}
		ac.isJSON = isJSONAction
		paths, ok := pagePathParameters(auth, &queryPlan{}, locale)
		if !ok {
			return nil, false
		}
		for _, rs := range resourceSetters {
			typ := "int64"
			if rs.isSlug {
				typ = "string"
			}
			found := false
			for _, p := range paths {
				if p.name == rs.paramName {
					if p.typ != typ {
						return nil, false
					}
					found = true
					break
				}
			}
			if !found {
				paths = append(paths, pathParameter{name: rs.paramName, typ: typ})
			}
		}
		if len(paths) != len(r.RequiredParts) {
			return nil, false
		}
		pattern := strings.TrimSuffix(r.Pattern, "(.:format)")
		for _, path := range paths {
			if !containsString(r.RequiredParts, path.name) || !containsString(strings.Split(pattern, "/"), ":"+path.name) {
				return nil, false
			}
			pattern = strings.Replace(pattern, "/:"+path.name, "/id", 1)
		}
		if strings.ContainsAny(pattern, ":*()") {
			return nil, false
		}
		pc := &pageCompiler{snap: snap, controller: controller, vm: vm, fields: map[string]map[string]bool{}}
		if !auth.project(pc) {
			return nil, false
		}
		return &compiledPage{
			route:               r,
			plan:                &queryPlan{},
			authCachedHTML:      ac,
			name:                fmt.Sprintf("ibisPage%d", serial),
			allowModern:         hasBrowserPolicy && !unknownBrowserPolicy,
			browserOnly:         browserOnly,
			policyIslands:       policyIslands,
			hostGuardIslands:    hostGuardIslands,
			contextGuardIslands: contextGuardIslands,
			abilityChecks:       abilityChecks,
			resourceSetters:     resourceSetters,
			controllerName:      controller.Name,
			constraints:         constraints,
			sessionAccess:       controller.NativeSessionAccess,
			sessionKeys:         sessionKeys,
			auth:                auth,
			optionalAuthCookies: optionalAuthCookies,
		}, true
	}
	if plan == nil {
		if auth != nil && !jsonFormat && len(auth.lookups) == 0 {
			if poll := lowerPollAction(vm, snap, auth, action); poll != nil {
				pc := &pageCompiler{snap: snap, controller: controller, vm: vm, fields: map[string]map[string]bool{}}
				if auth.project(pc) {
					return &compiledPage{
						route:            r,
						plan:             &queryPlan{},
						poll:             poll,
						name:             fmt.Sprintf("ibisPage%d", serial),
						allowModern:      hasBrowserPolicy && !unknownBrowserPolicy,
						browserOnly:      browserOnly,
						hostGuardIslands: hostGuardIslands,
						controllerName:   controller.Name,
						constraints:      constraints,
						sessionAccess:    controller.NativeSessionAccess,
						sessionKeys:      sessionKeys,
						auth:             auth,
					}, ""
				}
			}
		}
		if !emptyAction(vm, action) && !actionEmpty {
			if cp, ok := buildAuthCachedHTMLPage(nil); ok {
				return cp, ""
			}
			return nil, "unsupported action bytecode"
		}
		if len(resourceSetters) > 0 {
			if cp, ok := buildAuthCachedHTMLPage(nil); ok {
				return cp, ""
			}
			return nil, "unsupported resource setter"
		}
		plan = &queryPlan{}
	}
	if variant != nil && len(variant.conditions) != 0 {
		if !plan.readsDB() || !action.TopLevelConstants {
			return nil, "unsupported conditional query constants"
		}
		plan.Complex = true
		for _, condition := range variant.conditions {
			_, defaulted := r.Defaults[condition.Name]
			if defaulted || containsString(r.RequiredParts, condition.Name) {
				return nil, "conditional query parameter also supplied by the route"
			}
			for _, input := range plan.inputs() {
				if !condition.Present && !input.Current && !input.Session && input.Name == condition.Name {
					return nil, "blank conditional query parameter requires Rails"
				}
			}
		}
	}
	if plan.Assign != "" && containsString(browserCaches, plan.Assign) {
		return nil, "action overrides browser authentication memo"
	}
	for _, input := range plan.inputs() {
		if input.Current {
			if auth == nil || !queryMethod.TopLevelConstants || auth.input(snap, input) == "" {
				return nil, "unsupported request context input"
			}
		} else if input.Session {
			if !controller.NativeSessionAccess {
				return nil, "unsupported session access"
			}
			if !containsString(sessionKeys, input.Name) {
				sessionKeys = append(sessionKeys, input.Name)
			}
		} else if !snap.App.NativeQueryParams {
			return nil, "unsupported parameter access or integer conversion"
		}
	}
	if plan.Model != nil && plan.Model.Adapter != "sqlite3" && plan.Model.Adapter != "postgresql" {
		return nil, "unsupported database adapter"
	}
	if locale != nil {
		if jsonFormat {
			return nil, "request locale requires HTML"
		}
		locale.fromPath = containsString(r.RequiredParts, locale.param)
		if _, defaulted := r.Defaults[locale.param]; defaulted && !locale.fromPath {
			return nil, "locale parameter supplied by route defaults"
		}
		locale.pageName = fmt.Sprintf("ibisPage%d", serial)
	}
	pattern := strings.TrimSuffix(r.Pattern, "(.:format)")
	paths, ok := pagePathParameters(auth, plan, locale)
	if !ok || len(paths) != len(r.RequiredParts) {
		return nil, "unsupported required route parameters"
	}
	for _, path := range paths {
		name := path.name
		for _, input := range plan.inputs() {
			if !input.Current && !input.Session && input.Name == name {
				return nil, "route parameter also used as query input"
			}
		}
		if !containsString(r.RequiredParts, name) || !containsString(strings.Split(pattern, "/"), ":"+name) {
			return nil, "unsupported route parameter"
		}
		pattern = strings.Replace(pattern, "/:"+name, "/id", 1)
	}
	if strings.ContainsAny(pattern, ":*()") {
		return nil, "unsupported route pattern"
	}
	compiler := &pageCompiler{snap: snap, controller: controller, vm: vm, capturePlanning: capturePlanning, locale: locale, vars: map[string]binding{}, active: map[string]bool{}, needed: map[string]*snapshot.Association{}, fullAssociations: map[string]bool{}, fields: map[string]map[string]bool{}}
	if len(hostContextIslands) > 0 {
		compiler.hostContextIvars = map[string]int{}
		compiler.hostContextFields = map[int][]string{}
		for i, hc := range hostContextIslands {
			for _, ivar := range hc.ivars {
				compiler.hostContextIvars[ivar] = i
			}
		}
	}
	expr := "records"
	if plan.Param != "" {
		expr = "records[0]"
	}
	if plan.Model != nil {
		compiler.vars[plan.Assign] = binding{model: plan.Model, goExpr: expr, collection: plan.Param == "" && !plan.Fresh, fresh: plan.Fresh}
	}
	if plan.readsDB() && (auth != nil || plan.Complex || (plan.Param != "" && plan.constrained())) && !queryMethod.TopLevelConstants {
		return nil, "unsupported lexical model or request context constant"
	}
	if auth != nil {
		if !controller.NativeSessionAccess || (plan.readsDB() && plan.Model.Adapter != auth.query.Model.Adapter) {
			return nil, "unsupported authentication database or session"
		}
		auth.bind(compiler)
	}
	compiler.directory = r.Controller
	if jsonFormat {
		if auth != nil {
			return nil, "unsupported authenticated JSON"
		}
		if !strings.HasSuffix(r.Pattern, "(.:format)") || !plan.readsDB() || !validQuery(snap, plan) {
			return nil, "unsupported JSON action or route"
		}
		code, ok := compiler.compileJSONView(plan, r)
		if !ok {
			return nil, "unsupported Jbuilder template or JSON configuration"
		}
		r.Pattern = strings.TrimSuffix(r.Pattern, "(.:format)") + ".json"
		return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: code, allowModern: hasBrowserPolicy, json: true, sessionAccess: controller.NativeSessionAccess, sessionKeys: sessionKeys, auth: auth}, ""
	}
	if len(resourceSetters) > 0 {
		if cp, ok := buildAuthCachedHTMLPage(plan); ok {
			return cp, ""
		}
		return nil, "unsupported resource setter"
	}
	viewSource, ok := compiler.view(r.Controller + "/" + r.Action + ".html.erb")
	layoutSource, layoutOK := compiler.view("layouts/" + resolvedLayout + ".html.erb")
	if !ok || !layoutOK {
		return nil, "missing conventional action template or layout"
	}
	viewNodes, err := ParseERB(viewSource)
	layoutNodes, layoutErr := ParseERB(layoutSource)
	if err != nil || layoutErr != nil {
		return nil, "invalid ERB"
	}
	var body strings.Builder
	body.WriteString("body := view.AcquireBuffer(); defer view.ReleaseBuffer(body)\nhead := view.AcquireBuffer(); defer view.ReleaseBuffer(head)\nvar title string\n_ = title\n")
	if !compiler.compileNodes(&body, "body", viewNodes, 0) {
		if cp, ok := buildAuthCachedHTMLPage(plan); ok {
			return cp, ""
		}
		return nil, "unsupported ERB in action: " + compiler.failure
	}
	compiler.directory = "layouts"
	if !compiler.compileNodes(&body, "w", layoutNodes, 0) {
		if cp, ok := buildAuthCachedHTMLPage(plan); ok {
			return cp, ""
		}
		return nil, "unsupported ERB in layout: " + compiler.failure
	}
	for i := range hostContextIslands {
		fields := append([]string(nil), compiler.hostContextFields[i]...)
		sort.Strings(fields)
		hostContextIslands[i].fields = fields
	}
	if locale != nil && len(locale.supportedLocales()) == 0 {
		reason := "no locale has complete captured translations"
		if snap.TranslationCaptureError != "" {
			reason += ": " + snap.TranslationCaptureError
		}
		return nil, reason
	}
	if auth != nil && !auth.project(compiler) {
		return nil, "unsupported request context projection"
	}
	if !plan.readsDB() {
		if len(compiler.needed) != 0 {
			return nil, "association load without persisted record"
		}
		return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: body.String(), allowModern: hasBrowserPolicy && !unknownBrowserPolicy, browserOnly: browserOnly, locale: locale, helpers: compiler.helpers, islands: compiler.islands, policyIslands: policyIslands, hostGuardIslands: hostGuardIslands, contextGuardIslands: contextGuardIslands, hostContextIslands: hostContextIslands, abilityChecks: abilityChecks, staticHeaders: staticHeaders, controllerName: controller.Name, constraints: constraints, sessionAccess: controller.NativeSessionAccess, sessionKeys: sessionKeys, auth: auth, optionalAuthCookies: optionalAuthCookies}, ""
	}
	for key, assoc := range compiler.needed {
		if key != plan.Model.Name+"."+assoc.Name {
			return nil, "unsupported nested association traversal"
		}
	}
	// Snapshot association order makes output reproducible.
	for i := range plan.Model.Associations {
		assoc := &plan.Model.Associations[i]
		key := plan.Model.Name + "." + assoc.Name
		if compiler.needed[key] != nil {
			use := plan.association(assoc)
			use.CountOnly = use.Macro == "has_many" && !compiler.fullAssociations[key]
		}
	}
	if !validQuery(snap, plan) {
		return nil, "unsupported primary or foreign key"
	}
	compiler.useField(plan.Model, plan.Model.PrimaryKey)
	if plan.Distinct {
		for _, order := range plan.Orders {
			compiler.useField(plan.Model, order.Column)
		}
	}
	plan.Columns = selectedColumns(plan.Model, compiler.fields[plan.Model.Name])
	if !nativeScalarColumns(plan.Columns) {
		return nil, "unsupported attribute type"
	}
	for i := range plan.Associations {
		use := &plan.Associations[i]
		if use.CountOnly {
			continue
		}
		target := modelByName(snap, use.ClassName)
		compiler.useField(target, target.PrimaryKey)
		if use.Macro == "has_many" {
			compiler.useField(target, use.ForeignKey)
		}
		use.Columns = selectedColumns(target, compiler.fields[target.Name])
		if !nativeScalarColumns(use.Columns) {
			return nil, "unsupported associated attribute type"
		}
	}

	return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: body.String(), allowModern: hasBrowserPolicy && !unknownBrowserPolicy, browserOnly: browserOnly, locale: locale, helpers: compiler.helpers, islands: compiler.islands, policyIslands: policyIslands, hostGuardIslands: hostGuardIslands, contextGuardIslands: contextGuardIslands, hostContextIslands: hostContextIslands, abilityChecks: abilityChecks, staticHeaders: staticHeaders, controllerName: controller.Name, constraints: constraints, sessionAccess: controller.NativeSessionAccess, sessionKeys: sessionKeys, auth: auth, optionalAuthCookies: optionalAuthCookies}, ""
}

func nativeScalarColumns(columns []snapshot.Column) bool {
	for _, col := range columns {
		switch col.ValueType {
		case "ActiveRecord::ConnectionAdapters::SQLite3Adapter::SQLite3Integer", "ActiveModel::Type::Integer", "ActiveModel::Type::String", "ActiveRecord::Type::Text", "ActiveModel::Type::ImmutableString", "ActiveModel::Type::Boolean":
		default:
			return false
		}
	}
	return true
}

// earlierRouteOverlap conservatively preserves Journey's route precedence.
// Slug segments may also match an earlier literal route.
var slugSegment = regexp.MustCompile("^[A-Za-z0-9_-]+$")

func earlierRouteOverlap(earlier, candidate snapshot.Route, slugPaths map[string]bool) bool {
	if earlier.Verb != "ANY" && !containsString(strings.Split(earlier.Verb, "|"), "GET") {
		return false
	}
	parts := func(pattern string) []string {
		pattern = strings.TrimSuffix(pattern, "(.:format)")
		if pattern == "/" {
			return nil
		}
		return strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	}
	constraints, _ := validateRouteConstraints(candidate)
	a, b := parts(earlier.Pattern), parts(candidate.Pattern)
	parenDepth := 0
	for i := 0; i < min(len(a), len(b)); i++ {
		if parenDepth > 0 {
			return true
		}
		seg := a[i]
		if strings.ContainsAny(seg, "*()") {
			if strings.HasSuffix(seg, "(") {
				lit := strings.TrimSuffix(seg, "(")
				if lit != "" && !strings.ContainsAny(lit, "*()") {
					parenDepth += strings.Count(seg, "(") - strings.Count(seg, ")")
					seg = lit
				} else {
					return true
				}
			} else {
				return true
			}
		}
		if strings.HasPrefix(seg, ":") {
			continue
		}
		if strings.HasPrefix(b[i], ":") {
			literal := strings.TrimSuffix(seg, ".json")
			name := strings.TrimPrefix(strings.TrimSuffix(b[i], ".json"), ":")
			if slugPaths[name] {
				if !slugSegment.MatchString(literal) {
					return false
				}
				if earlier.Controller != "" {
					if c, ok := constraints[name]; ok {
						if c.allow != "" && !regexp.MustCompile(c.allow).MatchString(literal) {
							return false
						}
						if c.exclude != "" && regexp.MustCompile(c.exclude).MatchString(literal) {
							return false
						}
					}
				}
			} else {
				id, err := strconv.ParseInt(literal, 10, 64)
				if err != nil || id <= 0 {
					return false
				}
			}
		} else if seg != b[i] {
			return false
		}
	}
	if len(a) == len(b) {
		return true
	}
	if earlier.Controller == "" && len(a) < len(b) {
		return true
	} // mounted endpoint
	if len(a) > len(b) && (parenDepth > 0 || strings.HasPrefix(a[len(b)], "(") || strings.HasPrefix(a[len(b)], "*")) {
		return true
	}
	return false
}

func validQuery(snap *snapshot.Snapshot, plan *queryPlan) bool {
	pk := columnByName(plan.Model, plan.Model.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" {
		return false
	}
	for _, use := range plan.Associations {
		if !validAssociation(snap, plan.Model, use.Association) {
			return false
		}
	}
	return true
}

func quoteSQL(identifier string) string { return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"` }

func selectedColumns(model *snapshot.Model, fields map[string]bool) []snapshot.Column {
	var columns []snapshot.Column
	for _, col := range model.Columns {
		if fields[col.Name] {
			columns = append(columns, col)
		}
	}
	return columns
}

func selectSQL(model *snapshot.Model, selected []snapshot.Column, extra string) string {
	columns := make([]string, len(selected))
	for i, col := range selected {
		columns[i] = quoteSQL(col.Name)
	}
	return "SELECT " + strings.Join(columns, ", ") + extra + " FROM " + quoteSQL(model.TableName)
}

func scanArguments(columns []snapshot.Column, record string) string {
	args := make([]string, len(columns))
	for i, col := range columns {
		args[i] = "&" + record + "." + goIdent(col.Name)
	}
	return strings.Join(args, ", ")
}

func placeholder(adapter string, index int) string {
	if adapter == "postgresql" {
		return "$" + strconv.Itoa(index)
	}
	return "?"
}

func emitQuery(b *bytes.Buffer, snap *snapshot.Snapshot, page *compiledPage) {
	plan := page.plan
	model := plan.Model
	var extra, joins string
	for i, a := range plan.Associations {
		target := modelByName(snap, a.ClassName)
		if a.Macro == "belongs_to" {
			alias := fmt.Sprintf("ibis_join%d", i)
			joins += " LEFT JOIN " + quoteSQL(target.TableName) + " AS " + alias + " ON ibis_parent." + quoteSQL(a.ForeignKey) + " = " + alias + "." + quoteSQL(target.PrimaryKey)
			for _, col := range a.Columns {
				extra += ", " + alias + "." + quoteSQL(col.Name)
			}
		} else if a.CountOnly {
			extra += ", (SELECT COUNT(*) FROM " + quoteSQL(target.TableName) + " AS ibis_child WHERE ibis_child." + quoteSQL(a.ForeignKey) + " = ibis_parent." + quoteSQL(model.PrimaryKey) + ")"
		}
	}
	projection := queryProjection(plan, "record")
	recordInit := ""
	for _, init := range projection.init {
		recordInit += init + "; "
	}
	extraScan := ""
	for _, arg := range projection.scan()[len(plan.Columns):] {
		extraScan += ", " + arg
	}
	parentColumn := func(name string) string {
		if joins != "" {
			return "ibis_parent." + quoteSQL(name)
		}
		return quoteSQL(name)
	}
	columns := make([]string, len(plan.Columns))
	for i, col := range plan.Columns {
		columns[i] = parentColumn(col.Name)
	}
	query := "SELECT " + strings.Join(columns, ", ") + extra + " FROM " + quoteSQL(model.TableName)
	if extra != "" {
		query += " AS ibis_parent"
	}
	query += joins

	argument := ""
	inputs := plan.inputs()
	inputName := func(in queryInput) string {
		for i, v := range inputs {
			if v == in {
				return fmt.Sprintf("input%d", i)
			}
		}
		panic("missing query input")
	}
	inputDecls := ""
	for i, in := range inputs {
		inputDecls += fmt.Sprintf(", input%d %s", i, in.Type)
	}
	if plan.Param != "" {
		query += " WHERE " + parentColumn(model.PrimaryKey) + " = " + placeholder(model.Adapter, 1)
		argument = ", id"
		argCount := 1
		for _, filter := range plan.Filters {
			condition := parentColumn(filter.Column)
			if filter.Value == nil {
				condition += " IS NULL"
			} else {
				argCount++
				condition += " = " + placeholder(model.Adapter, argCount)
				if in, ok := filter.Value.(queryInput); ok {
					argument += ", " + inputName(in)
				} else {
					argument += fmt.Sprintf(", %#v", filter.Value)
				}
			}
			query += " AND " + condition
		}
	} else {
		var conditions []string
		argCount := 0
		for _, filter := range plan.Filters {
			condition := parentColumn(filter.Column)
			if filter.Value == nil {
				condition += " IS NULL"
			} else {
				argCount++
				condition += " = " + placeholder(model.Adapter, argCount)
				if in, ok := filter.Value.(queryInput); ok {
					argument += ", " + inputName(in)
				} else {
					argument += fmt.Sprintf(", %#v", filter.Value)
				}
			}
			conditions = append(conditions, condition)
		}
		if len(conditions) != 0 {
			query += " WHERE " + strings.Join(conditions, " AND ")
		}
		orders := make([]string, len(plan.Orders))
		for i, order := range plan.Orders {
			orders[i] = parentColumn(order.Column) + " ASC"
			if order.Descending {
				orders[i] = parentColumn(order.Column) + " DESC"
			}
		}
		query += " ORDER BY " + strings.Join(orders, ", ")
		if plan.Limit != nil {
			query += " LIMIT " + strconv.FormatInt(*plan.Limit, 10)
		} else if plan.LimitParam != "" {
			argCount++
			query += " LIMIT " + placeholder(model.Adapter, argCount)
			argument += ", " + inputName(queryInput{Name: plan.LimitParam, Type: "int64", Nonnegative: true})
		}
		if plan.Offset != nil {
			query += " OFFSET " + strconv.FormatInt(*plan.Offset, 10)
		} else if plan.OffsetParam != "" {
			argCount++
			query += " OFFSET " + placeholder(model.Adapter, argCount)
			argument += ", " + inputName(queryInput{Name: plan.OffsetParam, Type: "int64", Nonnegative: true})
		}

	}
	if sql, args, ok := railsQuery(snap, plan); ok {
		query, argument = sql, args
	}
	fmt.Fprintf(b, "const %sSQL = %q\n", page.name, query)
	if plan.Param != "" {
		for i, use := range plan.Associations {
			if use.CountOnly || use.Macro == "belongs_to" {
				continue
			}
			target := modelByName(snap, use.ClassName)
			childQuery := selectSQL(target, use.Columns, "") + " WHERE " + quoteSQL(use.ForeignKey) + " = " + placeholder(model.Adapter, 1) + " ORDER BY " + quoteSQL(target.PrimaryKey) + " ASC"
			fmt.Fprintf(b, "const %sChildrenSQL%d = %q\n", page.name, i, childQuery)
		}
	}
	if plan.postgresBatchSize() != 0 {
		emitPostgresBatchLoader(b, snap, page, inputDecls, argument, recordInit, extraScan)
		return
	}

	if model.Adapter == "postgresql" {
		fmt.Fprintf(b, "func %sLoad(ctx context.Context, db *ibisdb.Pool, id int64%s) ([]%s, error) {\n", page.name, inputDecls, modelType(model.Name))
		fmt.Fprintf(b, "rows, err := db.Query(ctx, %sSQL%s); if err != nil { return nil, err }; defer rows.Close()\n", page.name, argument)
	} else {
		fmt.Fprintf(b, "func %sLoad(ctx context.Context, db *sql.DB, stmt *sql.Stmt, childrenStmts []*sql.Stmt, id int64%s) ([]%s, error) {\n", page.name, inputDecls, modelType(model.Name))
		fmt.Fprintf(b, "rows, err := stmt.QueryContext(ctx%s); if err != nil { return nil, err }; defer rows.Close()\n", argument)
	}
	fmt.Fprintf(b, "var records []%s\n", modelType(model.Name))
	emitParentRows(b, plan, recordInit, extraScan)
	for i, assoc := range plan.Associations {
		if assoc.CountOnly || assoc.Macro == "belongs_to" {
			continue
		}
		target := modelByName(snap, assoc.ClassName)
		if plan.Param != "" {
			var query string
			if model.Adapter == "postgresql" {
				query = fmt.Sprintf("db.Query(ctx, %sChildrenSQL%d, id)", page.name, i)
			} else {
				query = fmt.Sprintf("childrenStmts[%d].QueryContext(ctx, id)", i)
			}
			fmt.Fprintf(b, `if len(records) == 1 {
children, err := %s; if err != nil { return nil, err }; defer children.Close()
for children.Next() { var child %s; if err := children.Scan(%s); err != nil { return nil, err }; records[0].%s = append(records[0].%s, child); records[0].ibisCount%s++ }; if err := children.Err(); err != nil { return nil, err }; children.Close()
}
`, query, modelType(target.Name), scanArguments(assoc.Columns, "child"), goIdent(assoc.Name), goIdent(assoc.Name), goIdent(assoc.Name))
		} else if model.Adapter == "postgresql" {
			q := postgresCollectionSQL(target, assoc)
			fmt.Fprintf(b, `if len(records) != 0 {
ids := make([]int64, len(records)); indexes := make(map[int64]int, len(records)); for i := range records { ids[i] = records[i].%s; indexes[records[i].%s] = i }
children, err := db.Query(ctx, %q, ids); if err != nil { return nil, err }; defer children.Close()
for children.Next() { var child %s; if err := children.Scan(%s); err != nil { return nil, err }; if i, ok := indexes[child.%s]; ok { records[i].%s = append(records[i].%s, child); records[i].ibisCount%s++ } }; if err := children.Err(); err != nil { return nil, err }; children.Close()
}
`, goIdent(model.PrimaryKey), goIdent(model.PrimaryKey), q, modelType(target.Name), scanArguments(assoc.Columns, "child"), goIdent(assoc.ForeignKey), goIdent(assoc.Name), goIdent(assoc.Name), goIdent(assoc.Name))
		} else {
			q := selectSQL(target, assoc.Columns, "") + " WHERE " + quoteSQL(assoc.ForeignKey) + " IN ("
			trail := ") ORDER BY " + quoteSQL(target.PrimaryKey) + " ASC"
			fmt.Fprintf(b, `if len(records) != 0 {
ids := make([]any, len(records)); indexes := make(map[int64]int, len(records)); for i := range records { ids[i] = records[i].%s; indexes[records[i].%s] = i }
for start := 0; start < len(ids); start += 500 {
end := min(start+500, len(ids)); children, err := db.QueryContext(ctx, %q + strings.Repeat("?,", end-start-1) + "?" + %q, ids[start:end]...); if err != nil { return nil, err }
for children.Next() { var child %s; if err := children.Scan(%s); err != nil { children.Close(); return nil, err }; if i, ok := indexes[child.%s]; ok { records[i].%s = append(records[i].%s, child); records[i].ibisCount%s++ } }; err = children.Err(); children.Close(); if err != nil { return nil, err }
}
}
`, goIdent(model.PrimaryKey), goIdent(model.PrimaryKey), q, trail, modelType(target.Name), scanArguments(assoc.Columns, "child"), goIdent(assoc.ForeignKey), goIdent(assoc.Name), goIdent(assoc.Name), goIdent(assoc.Name))
		}
	}
	b.WriteString("return records, nil\n}\n")
}

func emitParentRows(b *bytes.Buffer, plan *queryPlan, recordInit, extraScan string) {
	fmt.Fprintf(b, "for rows.Next() { var record %s; %sif err := rows.Scan(%s%s); err != nil { return nil, err }; records = append(records, record) }; if err := rows.Err(); err != nil { return nil, err }; rows.Close()\n", modelType(plan.Model.Name), recordInit, scanArguments(plan.Columns, "record"), extraScan)
}

// GenerateRoutes instantiates the supported controller and view idioms for
// this application. Any unsupported route is left with the embedded Rails
// bytecode. Native dispatch is opt-in during the initial compatibility phase.
func GenerateRoutes(snap *snapshot.Snapshot, pkg string) ([]byte, error) {
	return generateRoutes(snap, pkg, nil)
}

func supportedRailsVersion(v string) bool {
	if v == "" {
		return true
	}
	major, _, _ := strings.Cut(strings.TrimSpace(v), ".")
	return major == "7" || major == "8"
}

func compileHostPolicy(sec snapshot.SecurityConfig) ([]string, []string, bool) {
	hasDynamic := sec.HostPatterns
	var patterns []string
	for _, raw := range sec.AllowedHostPatterns {
		norm, ok := normalizeConstraintRegex(raw)
		if !ok {
			hasDynamic = true
			continue
		}
		patterns = append(patterns, norm)
	}
	var cidrs []string
	for _, raw := range sec.AllowedHostCIDRs {
		if _, err := netip.ParsePrefix(raw); err != nil {
			hasDynamic = true
			continue
		}
		cidrs = append(cidrs, raw)
	}
	return patterns, cidrs, hasDynamic
}

// IbisVersion identifies the Ibis compiler/runtime release embedded in generated binaries.
const IbisVersion = "0.1.0-dev"

func unsupportedApplication(snap *snapshot.Snapshot) string {
	hostPatterns, hostCIDRs, hasDynamicHosts := compileHostPolicy(snap.Security)
	cspStaticFallback := snap.Security.CSPDynamic ||
		(snap.Security.CSPHeaderName == "" && snap.Assets.StaticHelpers["csp_meta_tag"] != "" && !strings.Contains(snap.Assets.StaticHelpers["csp_meta_tag"], "BEGIN "))
	switch {
	case snap.Version != 0 && snap.Version != snapshot.SchemaVersion:
		return fmt.Sprintf("unsupported snapshot schema version: %d (expected %d)", snap.Version, snapshot.SchemaVersion)
	case !supportedRailsVersion(snap.App.RailsVersion):
		return "unsupported Rails version: " + snap.App.RailsVersion
	case snap.App.Environment != "production" && snap.App.Environment != "test":
		return "application environment is not production or test"
	case !snap.Security.NativeSession:
		return "unsupported Rails session configuration"
	case !snap.Security.TurboDefaultSigner:
		return "unsupported Turbo stream signer configuration"
	case !snap.Security.DefaultSecurityHeader:
		return "custom default security headers"
	case hasDynamicHosts && len(snap.Security.AllowedHosts) == 0 && len(hostPatterns) == 0 && len(hostCIDRs) == 0:
		return "dynamic host authorization patterns"
	case cspStaticFallback:
		return "custom content security policy"
	case !supportedMiddleware(snap):
		return "unsupported middleware stack: " + strings.Join(snap.Middleware, ", ")
	}
	return ""
}

func analyzePages(snap *snapshot.Snapshot, report *CompilationReport, capturePlanning bool) ([]*compiledPage, string) {
	if reason := unsupportedApplication(snap); reason != "" {
		for _, route := range snap.Routes {
			report.add(route, reason)
		}
		return nil, ""
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	var pages []*compiledPage
	adapter := ""
	mwPrefixes := middlewareExcludedPrefixes(snap)
	for i, route := range snap.Routes {
		if prefix := routeMatchesExcludedPrefix(route.Pattern, mwPrefixes); prefix != "" {
			report.add(route, "excluded by middleware prefix: "+prefix)
			continue
		}
		if route.Verb == "POST" || route.Verb == "PATCH" || route.Verb == "PUT" || route.Verb == "DELETE" {
			p, reason := compileMutationRoute(vm, snap, route, len(pages))
			if p != nil {
				if adapter == "" {
					adapter = p.mutation.Model.Adapter
				} else if adapter != p.mutation.Model.Adapter {
					p, reason = nil, "additional mutation database adapter"
				}
			}
			report.add(route, reason)
			if p != nil {
				report.Routes[len(report.Routes)-1].FastPathKind = "mutation:" + p.mutation.Kind
				pages = append(pages, p)
			}
			continue
		}
		if route.Verb != "GET" {
			report.add(route, "unsupported HTTP verb")
			continue
		}
		if fp, ok := compileFastPathRoute(route, len(pages)); ok {
			report.add(route, "")
			if report != nil {
				report.Routes[len(report.Routes)-1].FastPathKind = fp.fastKind
			}
			pages = append(pages, fp)
			continue
		}
		if cj, ok := compileCachedJSONRoute(vm, snap, route, len(pages)); ok {
			report.add(route, "")
			if report != nil {
				report.Routes[len(report.Routes)-1].FastPathKind = cj.fastKind
			}
			pages = append(pages, cj)
			continue
		}
		if ch, ok := compileCachedHTMLRoute(vm, snap, route, len(pages)); ok {
			report.add(route, "")
			if report != nil {
				report.Routes[len(report.Routes)-1].FastPathKind = ch.fastKind
			}
			pages = append(pages, ch)
			continue
		}
		expandedRoute, defaultLocale, hasOptLocale := expandOptionalLocaleRoute(snap, route)

		hasJSON := false
		if strings.HasSuffix(route.Pattern, "(.:format)") {
			for _, v := range snap.Views {
				if v.Path == route.Controller+"/"+route.Action+".json.jbuilder" {
					hasJSON = true
					break
				}
			}
		}
		formats := []bool{false}
		if hasJSON {
			formats = append(formats, true)
		}
		cases := routeQueryCases(vm, snap, route)
		for _, jsonFormat := range formats {
			for _, variant := range cases {
				decision := route
				if jsonFormat {
					decision.Pattern = strings.TrimSuffix(route.Pattern, "(.:format)") + ".json"
				}
				p, reason := compilePage(vm, snap, expandedRoute, len(pages), jsonFormat, capturePlanning, variant)
				if p != nil && hasOptLocale {
					p.optionalLocalePrefix = true
					p.defaultLocale = defaultLocale
				}
				if p != nil && variant != nil && len(variant.conditions) != 0 {
					p.variantGroup = fmt.Sprintf("queryGroup%d_%t", i, jsonFormat)
					p.conditions = variant.conditions
				}
				if p != nil {
					paths, _ := pagePathParameters(p.auth, p.plan, p.locale)
					slugs := map[string]bool{}
					for _, path := range paths {
						if path.typ == "string" {
							slugs[path.name] = true
						}
					}
					for _, earlier := range snap.Routes[:i] {
						if !earlierRouteOverlap(earlier, p.route, slugs) {
							continue
						}
						literal := strings.TrimSuffix(earlier.Pattern, "(.:format)")
						// An earlier literal dispatcher shadows only that exact
						// URL. Preserve Journey's precedence without disabling
						// every other native slug on the route.
						if len(slugs) != 0 && earlier.Endpoint == "ActionDispatch::Routing::RouteSet::Dispatcher" &&
							!strings.ContainsAny(literal, ":*()") {
							if !containsString(p.excludedPaths, literal) {
								p.excludedPaths = append(p.excludedPaths, literal)
							}
							continue
						}
						if earlier.Controller == "" && literal != "/" && !strings.ContainsAny(literal, ":*()") {
							if !containsString(p.excludedPrefixes, literal) {
								p.excludedPrefixes = append(p.excludedPrefixes, literal)
							}
							continue
						}
						p, reason = nil, "earlier route may match: "+earlier.Verb+" "+earlier.Pattern
						break
					}
				}
				if p != nil && p.auth != nil {
					if adapter == "" {
						adapter = p.auth.query.Model.Adapter
					}
					if adapter != p.auth.query.Model.Adapter {
						p, reason = nil, "additional authentication database adapter"
					} else if !capturePlanning {
						for _, record := range p.auth.records() {
							if _, _, ok := railsQuery(snap, record.query); !ok {
								p, reason = nil, "Rails request context query capture unavailable"
								break
							}
						}
						if p != nil {
							for _, guard := range p.auth.guards {
								for _, term := range guard.terms {
									if term.query != nil {
										if _, _, ok := railsQuery(snap, term.query); !ok {
											p, reason = nil, "Rails authorization query capture unavailable"
											break
										}
									}
								}
							}
						}
					}
				}
				if p != nil && p.plan.readsDB() {
					if adapter == "" {
						adapter = p.plan.Model.Adapter
					}
					if adapter != p.plan.Model.Adapter {
						p, reason = nil, "additional primary database adapter"
					}
				}
				// A normal application build captures Rails' own SQL. If Rails
				// cannot compile the proven projection, preserve its Ruby path.
				if p != nil && p.plan.readsDB() && (snap.QueryCaptureAttempted || p.plan.UsesScopes || p.plan.Complex || (p.plan.Param != "" && p.plan.constrained())) && !capturePlanning {
					if _, _, ok := railsQuery(snap, p.plan); !ok {
						reason = "Rails query capture unavailable"
						if issue := queryCaptureIssue(snap, p.plan); issue != "" {
							reason += ": " + issue
						}
						p = nil
					}
				}
				if p != nil && p.poll != nil && !capturePlanning {
					if _, _, ok := railsQuery(snap, p.poll.query); !ok {
						p, reason = nil, "Rails poll query capture unavailable"
					}
				}
				if p != nil && p.authCachedHTML != nil && !capturePlanning {
					if !fuseAuthCachedHTMLQuery(snap, p) {
						p, reason = nil, "Rails auth-cached HTML query fusion unavailable"
					}
				}
				// An earlier exact JSON route may shadow this variant.
				if jsonFormat && p != nil {
					for _, earlier := range snap.Routes[:i] {
						if earlier.Verb == "GET" && strings.TrimSuffix(earlier.Pattern, "(.:format)") == decision.Pattern {
							p, reason = nil, "earlier explicit JSON route"
							break
						}
					}
				}
				report.add(decision, reason)
				if report != nil && variant != nil {
					report.Routes[len(report.Routes)-1].QueryConditions = variant.conditions
				}
				if p != nil {
					if !capturePlanning {
						if p.poll != nil {
							fusePollQuery(snap, p)
						} else {
							p.fused = fuseAuthenticatedQuery(snap, p)
						}
					}
					if report != nil {
						row := &report.Routes[len(report.Routes)-1]
						row.SessionKeys = p.sessionKeys
						if p.fused != nil || (p.poll != nil && p.poll.fusedSQL != "") || (p.authCachedHTML != nil && p.authCachedHTML.fusedSQL != "") {
							row.DatabaseRoundTrips = 1
							row.FusedContext = true
						}
						if p.authCachedHTML != nil {
							if p.authCachedHTML.isJSON {
								row.FastPathKind = "auth_cached_json"
							} else {
								row.FastPathKind = "auth_cached_html"
							}
						}
						if p.auth != nil {
							row.SignedCookie = p.auth.cookie
							row.BrowserAuthentication = p.auth.browserOnly
							row.RequestContext = p.auth.context.Name + "." + p.auth.context.Attribute
							for _, lookup := range p.auth.lookups {
								row.ContextLookups = append(row.ContextLookups, lookup.name())
							}
							for name := range p.auth.aliases {
								row.ContextAliases = append(row.ContextAliases, name)
							}
							sort.Strings(row.ContextAliases)
							row.ContextGuards = len(p.auth.guards)
							for _, guard := range p.auth.guards {
								for _, term := range guard.terms {
									if term.query != nil {
										row.ContextPolicyQueries++
									}
								}
							}
							row.SQLSource = "rails"
						}
						if p.plan.Source != nil {
							row.RelationSource = p.plan.Source.Owner.Name + "." + p.plan.Source.Association
						}
						row.JoinAssociations = p.plan.JoinAssociations
						row.Subqueries = p.plan.subqueryCount()
						row.Distinct = p.plan.Distinct
						row.DefaultScoped = p.plan.DefaultScoped
						if p.locale != nil {
							row.Locales = p.locale.supportedLocales()
						}
						for _, step := range p.plan.Steps {
							if step.Name == "scope" {
								row.NamedScopes = append(row.NamedScopes, step.Scope)
							}
						}
					}
					if report != nil && len(p.helpers) != 0 {
						seen := map[string]bool{}
						for _, helper := range p.helpers {
							seen[helper.Key] = true
						}
						report.Routes[len(report.Routes)-1].CapturedHelpers = len(seen)
					}
					if report != nil && len(p.islands) != 0 {
						report.Routes[len(report.Routes)-1].RubyIslands = append([]string(nil), p.islands...)
					}
					if report != nil && len(p.policyIslands) != 0 {
						report.Routes[len(report.Routes)-1].PolicyIslands = append([]string(nil), p.policyIslands...)
					}
					if report != nil && len(p.hostGuardIslands) != 0 {
						for _, f := range p.hostGuardIslands {
							report.Routes[len(report.Routes)-1].PolicyIslands = append(report.Routes[len(report.Routes)-1].PolicyIslands, "host_guard:"+f)
						}
					}
					if report != nil && len(p.contextGuardIslands) != 0 {
						for _, f := range p.contextGuardIslands {
							report.Routes[len(report.Routes)-1].PolicyIslands = append(report.Routes[len(report.Routes)-1].PolicyIslands, "context_guard:"+f)
						}
					}
					if report != nil && len(p.hostContextIslands) != 0 {
						for _, hc := range p.hostContextIslands {
							report.Routes[len(report.Routes)-1].RubyIslands = append(report.Routes[len(report.Routes)-1].RubyIslands, "host_context:"+hc.filter)
						}
					}
					if report != nil && len(p.abilityChecks) != 0 {
						for _, ac := range p.abilityChecks {
							report.Routes[len(report.Routes)-1].PolicyIslands = append(report.Routes[len(report.Routes)-1].PolicyIslands, "ability:"+ac.action+":"+ac.resourceClass)
						}
					}
					if report != nil && p.plan.readsDB() {
						row := &report.Routes[len(report.Routes)-1]
						if p.fused == nil {
							row.BatchedQueries = p.plan.postgresBatchSize()
						}
						if _, _, ok := railsQuery(snap, p.plan); ok {
							row.SQLSource = "rails"
						} else {
							row.SQLSource = "ibis"
							row.SQLCaptureIssue = queryCaptureIssue(snap, p.plan)
						}
					}
					for _, prefix := range mwPrefixes {
						if strings.Contains(p.route.Pattern, ":") && !containsString(p.excludedPrefixes, prefix) {
							p.excludedPrefixes = append(p.excludedPrefixes, prefix)
						}
					}
					pages = append(pages, p)
				}
			}
		}

	}
	return pages, adapter
}

func pageQueryKeys(page *compiledPage) []string {
	var keys []string
	for _, input := range page.plan.inputs() {
		if page.plan != nil && page.plan.PageLimit > 0 && input.Name == page.plan.OffsetParam {
			continue
		}
		if !input.Session && !input.Current && !containsString(keys, input.Name) {
			keys = append(keys, input.Name)
		}
	}
	return keys
}

func emitRouteRegistration(b *bytes.Buffer, page *compiledPage) {
	pattern := strings.TrimSuffix(page.route.Pattern, "(.:format)")
	paths, _ := pagePathParameters(page.auth, page.plan, page.locale)
	if len(paths) == 0 && len(page.constraints) == 0 && !strings.Contains(pattern, ":") {
		fmt.Fprintf(b, "rt.HandleExact(%q, ", pattern)
	} else {
		fmt.Fprintf(b, "rt.HandlePattern(%q, ", pattern)
	}
}

func emitOptionalLocaleRegistration(b *bytes.Buffer, page *compiledPage, handlerExpr string) {
	if !page.optionalLocalePrefix {
		return
	}
	omitted := strings.Replace(strings.TrimSuffix(page.route.Pattern, "(.:format)"), "/:locale", "", 1)
	if omitted == "" {
		omitted = "/"
	}
	wrapped := fmt.Sprintf("ibishttp.WithDefaultParams(%s, [2]string{\"locale\", %q})", handlerExpr, page.defaultLocale)
	if !strings.Contains(omitted, ":") {
		fmt.Fprintf(b, "rt.HandleExact(%q, %s)\n", omitted, wrapped)
		return
	}
	fmt.Fprintf(b, "rt.HandlePattern(%q, %s", omitted, wrapped)
	paths, _ := pagePathParameters(page.auth, page.plan, page.locale)
	for _, path := range paths {
		if path.name == "locale" {
			continue
		}
		emitSingleConstraint(b, path.name, path.typ, page.constraints[path.name])
	}
	b.WriteString(")\n")
}

func emitSingleConstraint(b *bytes.Buffer, name, typ string, custom routeConstraint) {
	if typ != "" {
		pattern := "^[1-9][0-9]*$"
		if typ == "string" {
			pattern = slugSegment.String()
		}
		fmt.Fprintf(b, ", ibishttp.SegmentConstraint{Param: %q, Pattern: regexp.MustCompile(%q)}", name, pattern)
	}
	if custom.allow != "" || custom.exclude != "" {
		fmt.Fprintf(b, ", ibishttp.SegmentConstraint{Param: %q", name)
		if custom.allow != "" {
			fmt.Fprintf(b, ", Pattern: regexp.MustCompile(%q)", custom.allow)
		}
		if custom.exclude != "" {
			fmt.Fprintf(b, ", Exclude: regexp.MustCompile(%q)", custom.exclude)
		}
		b.WriteString("}")
	}
}

func emitRouteConstraints(b *bytes.Buffer, page *compiledPage) {
	paths, _ := pagePathParameters(page.auth, page.plan, page.locale)
	seen := map[string]bool{}
	for _, path := range paths {
		seen[path.name] = true
		emitSingleConstraint(b, path.name, path.typ, page.constraints[path.name])
	}
	for _, rs := range page.resourceSetters {
		if !seen[rs.paramName] {
			seen[rs.paramName] = true
			typ := "int64"
			if rs.isSlug {
				typ = "string"
			}
			emitSingleConstraint(b, rs.paramName, typ, page.constraints[rs.paramName])
		}
	}
	for name, custom := range page.constraints {
		if !seen[name] {
			emitSingleConstraint(b, name, "", custom)
		}
	}
	b.WriteString(")\n")
}

func generateRoutes(snap *snapshot.Snapshot, pkg string, report *CompilationReport) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by ibis-gen. DO NOT EDIT.\n\npackage %s\n\n", pkg)
	pages, adapter := analyzePages(snap, report, false)

	if len(pages) == 0 {
		b.WriteString("// No routes have been lowered: unsupported controller or view.\n")
		return format.Source(b.Bytes())
	}
	hasIslands := false
	for _, page := range pages {
		if len(page.islands) != 0 || len(page.policyIslands) != 0 || len(page.hostGuardIslands) != 0 || len(page.contextGuardIslands) != 0 || len(page.hostContextIslands) != 0 || len(page.abilityChecks) != 0 {
			hasIslands = true
			break
		}
	}
	b.WriteString(`import (
"bytes"
"context"
"database/sql"
"net/http"
"os"
"regexp"
"strconv"
"strings"
"time"
"github.com/oruby/oruby/gem/rack"
	ibisdb "github.com/oruby/oruby/ibis/db"
	ibishttp "github.com/oruby/oruby/ibis/http"
	ibisruby "github.com/oruby/oruby/ibis/ruby"
	"github.com/oruby/oruby/ibis/view"
)
var _ = bytes.Buffer{}
var _ = context.Background
var _ *sql.DB
var _ = ibisdb.OpenSQLiteReadOnly
var _ = regexp.MustCompile
var _ = strconv.FormatInt
var _ = strings.Repeat
var _ = time.Now
var _ = view.AcquireBuffer
`)
	emitHelperFunctions(&b, snap, pages)
	for _, page := range pages {
		if page.fastKind != "" || page.mutation != nil {
			continue
		}
		if page.poll != nil {
			if page.poll.fusedSQL == "" {
				emitQuery(&b, snap, &compiledPage{name: page.name + "Auth", plan: page.auth.query})
			}
			emitPollLoader(&b, snap, page)
			continue
		}
		if page.authCachedHTML != nil {
			emitAuthCachedHTMLLoader(&b, page)
			continue
		}
		params := ""
		if page.fused != nil {
			emitFusedQuery(&b, page, page.fused)
		}
		if page.plan.readsDB() {
			if page.fused == nil {
				emitQuery(&b, snap, page)
			}
			params = ", records []" + modelType(page.plan.Model.Name)
		}
		if page.auth != nil {
			if page.fused == nil {
				emitQuery(&b, snap, &compiledPage{name: page.name + "Auth", plan: page.auth.query})
			}
			params += ", identity " + modelType(page.auth.query.Model.Name)
			for i, lookup := range page.auth.lookups {
				if page.fused == nil {
					emitQuery(&b, snap, &compiledPage{name: page.name + "Context" + strconv.Itoa(i), plan: lookup.query})
				}
				params += ", " + lookup.variable + " " + modelType(lookup.query.Model.Name)
			}
			if page.fused == nil {
				for i, guard := range page.auth.guards {
					for j, term := range guard.terms {
						if term.query != nil {
							emitExistenceCheck(&b, snap, guardQueryName(page.name, i, j), term.query)
						}
					}
				}
			}
		}
		if page.locale != nil {
			emitLocaleTables(&b, page.locale)
			params += ", localeIndex int"
		}
		for i, hc := range page.hostContextIslands {
			if len(hc.fields) > 0 {
				params += fmt.Sprintf(", hostCtx%d map[string]string", i)
			}
		}
		if page.json {
			fmt.Fprintf(&b, "func %sRender(w *bytes.Buffer, baseURL string%s) {\n%s}\n", page.name, params, page.body)
		} else if len(page.islands) != 0 {
			fmt.Fprintf(&b, "func %sRender(ctx context.Context, bridge *ibisruby.Bridge, w *bytes.Buffer, tokens *ibishttp.PageTokens, signer *ibishttp.TurboSigner%s) error {\n%s\nreturn nil\n}\n", page.name, params, page.body)
		} else {
			fmt.Fprintf(&b, "func %sRender(w *bytes.Buffer, tokens *ibishttp.PageTokens, signer *ibishttp.TurboSigner%s) {\n%s}\n", page.name, params, page.body)
		}
	}
	b.WriteString(`func init() {
if os.Getenv("ORUBY_IBIS_FAST") != "1" { return }
`)
	fmt.Fprintf(&b, "ibishttp.SetBuildInfo(ibishttp.BuildInfo{IbisVersion: %q, SchemaVersion: %d, RailsVersion: %q, Environment: %q, NativeRoutes: %d, TotalRoutes: %d})\n",
		IbisVersion, snapshot.SchemaVersion, snap.App.RailsVersion, snap.App.Environment, len(pages), len(snap.Routes))
	b.WriteString(`rack.SetCustomFastHandler(func(fallback http.Handler) (rack.FastHandler, error) {
secret := os.Getenv("SECRET_KEY_BASE"); if secret == "" { return nil, nil }
`)
	fmt.Fprintf(&b, "codec, err := ibishttp.NewSessionCodec(ibishttp.SessionConfig{SecretKeyBase: secret, CookieName: %q, Salt: %q, Iterations: %d}); if err != nil { return nil, nil }; _ = codec\n", snap.Security.SessionCookieName, snap.Security.EncryptedCookieSalt, snap.Security.KeyIterations)
	fmt.Fprintf(&b, "signer, err := ibishttp.NewTurboSigner(secret, %d); if err != nil { return nil, nil }; _ = signer\n", snap.Security.KeyIterations)
	hasCookieVerifier := false
	for _, page := range pages {
		if page.auth != nil && page.auth.cookie != "" {
			hasCookieVerifier = true
			fmt.Fprintf(&b, "cookieVerifier, err := ibishttp.NewSignedCookieVerifier(ibishttp.SignedCookieConfig{SecretKeyBase: secret, Salt: %q, Iterations: %d}); if err != nil { return nil, nil }\n", snap.Security.SignedCookieSalt, snap.Security.KeyIterations)
			break
		}
	}
	hasReads, hasMutations := false, false
	for _, page := range pages {
		if page.mutation != nil {
			hasMutations = true
		} else if page.plan.readsDB() || page.auth != nil {
			hasReads = true
		}
	}
	switch adapter {
	case "sqlite3":
		if hasReads {
			b.WriteString(`db, err := ibisdb.OpenSQLiteReadOnly(os.Getenv("DATABASE_URL")); if err != nil { return nil, nil }
closeDB := func() { db.Close() }
`)
		}
		if hasMutations {
			b.WriteString(`rwDB, err := ibisdb.OpenSQLiteReadWrite(os.Getenv("DATABASE_URL")); if err != nil { return nil, nil }
`)
		}
	case "postgresql":
		if hasMutations {
			b.WriteString(`db, err := ibisdb.Open(context.Background(), os.Getenv("DATABASE_URL")); if err != nil { return nil, nil }
`)
		} else {
			b.WriteString(`db, err := ibisdb.OpenPostgresReadOnly(context.Background(), os.Getenv("DATABASE_URL")); if err != nil { return nil, nil }
`)
		}
	}
	b.WriteString("rt := ibishttp.NewRouter(fallback)\n")
	if hasIslands {
		b.WriteString("bridge := ibisruby.NewBridgeFromFallback(fallback)\n")
	} else {
		b.WriteString("var bridge *ibisruby.Bridge\nif ibishttp.HasCustomRoutes() { bridge = ibisruby.NewBridgeFromFallback(fallback) }\n")
	}
	b.WriteString("if bridge != nil { rt.OnMutation = func() { bridge.InvalidateAbilityCache(); ibishttp.InvalidateAllAuthHTMLCaches() } } else { rt.OnMutation = ibishttp.InvalidateAllAuthHTMLCaches }\n")
	hostPatterns, hostCIDRs, hasDynamicHosts := compileHostPolicy(snap.Security)
	useHostPolicy := len(hostPatterns) > 0 || len(hostCIDRs) > 0 || hasDynamicHosts
	fmt.Fprintf(&b, "hosts := %#v\n", snap.Security.AllowedHosts)
	if useHostPolicy {
		fmt.Fprintf(&b, "hostPolicy := ibishttp.NewHostPolicy(hosts, %#v, %#v, %t)\n", hostPatterns, hostCIDRs, hasDynamicHosts)
	}
	hostGuardExpr := "hosts"
	if useHostPolicy {
		hostGuardExpr = "nil"
	}
	var groups [][]*compiledPage
	for _, page := range pages {
		if page.mutation != nil {
			emitMutationHandler(&b, page, adapter, useHostPolicy)
			continue
		}
		if page.fastKind != "" {
			if page.fastKind == "cached_html" {
				fmt.Fprintf(&b, "%sCache := ibishttp.NewAnonymousHTMLCache(256)\n", page.name)
				fmt.Fprintf(&b, "%sHandler := ibishttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request, _ ibishttp.Params) error {\n", page.name)
				if useHostPolicy {
					b.WriteString("if !hostPolicy.Allows(r) { return ibishttp.ErrFallback }\n")
				} else {
					b.WriteString("if !ibishttp.AllowedHost(r, hosts) { return ibishttp.ErrFallback }\n")
				}
				fmt.Fprintf(&b, "%sCache.Serve(w, r, codec, fallback, %d*time.Second, time.Now())\nreturn nil\n})\n", page.name, page.cacheTTLSeconds)
				emitRouteRegistration(&b, page)
				fmt.Fprintf(&b, "%sHandler", page.name)
				emitRouteConstraints(&b, page)
				continue
			}
			if page.fastKind == "cached_json" {
				fmt.Fprintf(&b, "%sCache := ibishttp.NewPublicResponseCache(256)\n", page.name)
				fmt.Fprintf(&b, "%sHandler := ibishttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request, _ ibishttp.Params) error {\n", page.name)
				if useHostPolicy {
					b.WriteString("if !hostPolicy.Allows(r) || r.Header.Get(\"Authorization\") != \"\" { return ibishttp.ErrFallback }\n")
				} else {
					b.WriteString("if !ibishttp.AllowedHost(r, hosts) || r.Header.Get(\"Authorization\") != \"\" { return ibishttp.ErrFallback }\n")
				}
				fmt.Fprintf(&b, "%sCache.Serve(w, r, fallback, %d*time.Second, time.Now())\nreturn nil\n})\n", page.name, page.cacheTTLSeconds)
				emitRouteRegistration(&b, page)
				fmt.Fprintf(&b, "%sHandler", page.name)
				emitRouteConstraints(&b, page)
				if strings.HasSuffix(page.route.Pattern, "(.:format)") {
					jsonRoute := *page
					jsonRoute.route.Pattern = strings.TrimSuffix(page.route.Pattern, "(.:format)") + ".json"
					emitRouteRegistration(&b, &jsonRoute)
					fmt.Fprintf(&b, "%sHandler", page.name)
					emitRouteConstraints(&b, &jsonRoute)
				}
				continue
			}
			emitRouteRegistration(&b, page)
			if page.fastKind == "health" {
				b.WriteString("func(w http.ResponseWriter, r *http.Request, _ ibishttp.Params) error {\n")
				if useHostPolicy {
					b.WriteString("if !hostPolicy.Allows(r) { return ibishttp.ErrFallback }\n")
				} else {
					b.WriteString("if !ibishttp.AllowedHost(r, hosts) { return ibishttp.ErrFallback }\n")
				}
				b.WriteString("ibishttp.WriteHealth(w, r)\nreturn nil\n}")
			} else {
				b.WriteString("func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\n")
				if useHostPolicy {
					b.WriteString("if !hostPolicy.Allows(r) { return ibishttp.ErrFallback }\n")
				} else {
					b.WriteString("if !ibishttp.AllowedHost(r, hosts) { return ibishttp.ErrFallback }\n")
				}
				fmt.Fprintf(&b, "target := %q\n", page.redirectTarget)
				for _, p := range page.redirectParams {
					fmt.Fprintf(&b, "target = strings.ReplaceAll(target, %q, params.Get(%q))\n", "%{"+p+"}", p)
				}
				fmt.Fprintf(&b, "http.Redirect(w, r, target, %d)\nreturn nil\n}", page.redirectStatus)
			}
			emitRouteConstraints(&b, page)
			continue
		}
		childStmt := "nil"
		if page.auth != nil && adapter == "sqlite3" {
			if page.poll != nil && page.poll.fusedSQL == "" {
				fmt.Fprintf(&b, "%sPollStmt, err := db.Prepare(%sPollSQL); if err != nil { closeDB(); return nil, nil }\n", page.name, page.name)
			}
			fmt.Fprintf(&b, "%sAuthStmt, err := db.Prepare(%sAuthSQL); if err != nil { closeDB(); return nil, nil }\n", page.name, page.name)
			for i := range page.auth.lookups {
				name := page.name + "Context" + strconv.Itoa(i)
				fmt.Fprintf(&b, "%sStmt, err := db.Prepare(%sSQL); if err != nil { closeDB(); return nil, nil }\n", name, name)
			}
			for i, guard := range page.auth.guards {
				for j, term := range guard.terms {
					if term.query != nil {
						name := guardQueryName(page.name, i, j)
						fmt.Fprintf(&b, "%sStmt, err := db.Prepare(%sSQL); if err != nil { closeDB(); return nil, nil }\n", name, name)
					}
				}
			}
		}
		if page.plan.readsDB() && adapter == "sqlite3" {
			fmt.Fprintf(&b, "%sStmt, err := db.Prepare(%sSQL); if err != nil { closeDB(); return nil, nil }\n", page.name, page.name)
		}
		if page.plan.Param != "" && adapter == "sqlite3" {
			var statements []string
			for i, use := range page.plan.Associations {
				if use.CountOnly || use.Macro == "belongs_to" {
					statements = append(statements, "nil")
					continue
				}
				name := fmt.Sprintf("%sChildrenStmt%d", page.name, i)
				fmt.Fprintf(&b, "%s, err := db.Prepare(%sChildrenSQL%d); if err != nil { closeDB(); return nil, nil }\n", name, page.name, i)
				statements = append(statements, name)
			}
			if len(statements) != 0 {
				childStmt = page.name + "Children"
				fmt.Fprintf(&b, "%s := []*sql.Stmt{%s}\n", childStmt, strings.Join(statements, ","))
			}
		}
		if page.poll != nil {
			emitRouteRegistration(&b, page)
			b.WriteString("func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\n")
			if useHostPolicy {
				b.WriteString("if !hostPolicy.Allows(r) || !ibishttp.PollRequest(r) { return ibishttp.ErrFallback }; started := time.Now()\n")
			} else {
				b.WriteString("if !ibishttp.AllowedHost(r, hosts) || !ibishttp.PollRequest(r) { return ibishttp.ErrFallback }; started := time.Now()\n")
			}
			for _, path := range page.excludedPaths {
				fmt.Fprintf(&b, "if r.URL.Path == %q { return ibishttp.ErrFallback }\n", path)
			}
			for _, prefix := range page.excludedPrefixes {
				fmt.Fprintf(&b, "if r.URL.Path == %q || strings.HasPrefix(r.URL.Path, %q) { return ibishttp.ErrFallback }\n", prefix, prefix+"/")
			}
			for _, filter := range page.hostGuardIslands {
				fmt.Fprintf(&b, "if ok, err := bridge.EvalHostGuard(r.Context(), %q, %q, r.Host, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n", page.controllerName, filter)
			}
			b.WriteString("_, tokens, err := codec.CompiledPageSession(r); if err != nil { return ibishttp.ErrFallback }\n_ = tokens\n")
			if page.auth.wardenScope != "" {
				fmt.Fprintf(&b, "identityID, wardenSalt, ok := tokens.WardenKey(%q); if !ok { return ibishttp.ErrFallback }\n", page.auth.wardenScope)
			} else {
				fmt.Fprintf(&b, "identityID, err := cookieVerifier.RequestInteger(r, %q, %q); if err != nil { return ibishttp.ErrFallback }\n", page.auth.cookie, snap.Security.SignedCookieDigest)
			}
			if page.poll.fusedSQL != "" {
				fmt.Fprintf(&b, "identity, count, maxID, err := %sPollLoad(r.Context(), db, identityID); if err != nil { return ibishttp.ErrFallback }\n", page.name)
				if page.auth.wardenScope != "" {
					if page.auth.wardenPasswordNullable {
						b.WriteString("if !identity.EncryptedPassword.Valid || !ibishttp.VerifyWardenSalt(identity.EncryptedPassword.String, wardenSalt) { return ibishttp.ErrFallback }\n")
					} else {
						b.WriteString("if !ibishttp.VerifyWardenSalt(identity.EncryptedPassword, wardenSalt) { return ibishttp.ErrFallback }\n")
					}
				} else {
					b.WriteString("_ = identity\n")
				}
			} else {
				if adapter == "postgresql" {
					fmt.Fprintf(&b, "identities, err := %sAuthLoad(r.Context(), db, identityID)\n", page.name)
				} else {
					fmt.Fprintf(&b, "identities, err := %sAuthLoad(r.Context(), db, %sAuthStmt, nil, identityID)\n", page.name, page.name)
				}
				b.WriteString("if err != nil || len(identities) != 1 { return ibishttp.ErrFallback }; identity := identities[0]\n")
				if page.auth.wardenScope != "" {
					if page.auth.wardenPasswordNullable {
						b.WriteString("if !identity.EncryptedPassword.Valid || !ibishttp.VerifyWardenSalt(identity.EncryptedPassword.String, wardenSalt) { return ibishttp.ErrFallback }\n")
					} else {
						b.WriteString("if !ibishttp.VerifyWardenSalt(identity.EncryptedPassword, wardenSalt) { return ibishttp.ErrFallback }\n")
					}
				}
				pollArg := page.auth.input(snap, page.poll.query.Source.ID)
				if adapter == "postgresql" {
					fmt.Fprintf(&b, "count, maxID, err := %sPollLoad(r.Context(), db, %s); if err != nil { return ibishttp.ErrFallback }\n", page.name, pollArg)
				} else {
					fmt.Fprintf(&b, "count, maxID, err := %sPollLoad(r.Context(), %sPollStmt, %s); if err != nil { return ibishttp.ErrFallback }\n", page.name, page.name, pollArg)
				}
			}
			b.WriteString(`etag := "W/\"" + strconv.FormatInt(count, 10) + "-" + strconv.FormatInt(maxID, 10) + "\""` + "\n")
			b.WriteString("ibishttp.WritePollJSON(w, r, etag, \"no-cache\", count, maxID, started)\nreturn nil\n}")
			emitRouteConstraints(&b, page)
			continue
		}
		if page.authCachedHTML != nil {
			if page.authCachedHTML.isJSON {
				fmt.Fprintf(&b, "%sAuthCache := ibishttp.NewAuthenticatedJSONCache(512)\n", page.name)
			} else {
				fmt.Fprintf(&b, "%sAuthCache := ibishttp.NewAuthenticatedHTMLCache(512)\n", page.name)
			}
			emitRouteRegistration(&b, page)
			b.WriteString("func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\n")
			if useHostPolicy {
				b.WriteString("if !hostPolicy.Allows(r) { return ibishttp.ErrFallback }; started := time.Now()\n")
			} else {
				b.WriteString("if !ibishttp.AllowedHost(r, hosts) { return ibishttp.ErrFallback }; started := time.Now()\n")
			}
			if page.authCachedHTML.isJSON {
				b.WriteString("if r.Header.Get(\"Authorization\") != \"\" { return ibishttp.ErrFallback }\n")
			} else if page.browserOnly {
				b.WriteString("if !ibishttp.BrowserAuthenticationRequest(r) { return ibishttp.ErrFallback }\n")
			}
			for _, path := range page.excludedPaths {
				fmt.Fprintf(&b, "if r.URL.Path == %q { return ibishttp.ErrFallback }\n", path)
			}
			for _, prefix := range page.excludedPrefixes {
				fmt.Fprintf(&b, "if r.URL.Path == %q || strings.HasPrefix(r.URL.Path, %q) { return ibishttp.ErrFallback }\n", prefix, prefix+"/")
			}
			for _, filter := range page.hostGuardIslands {
				fmt.Fprintf(&b, "if ok, err := bridge.EvalHostGuard(r.Context(), %q, %q, r.Host, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n", page.controllerName, filter)
			}
			if page.authCachedHTML.isJSON && page.auth.wardenScope == "" {
				fmt.Fprintf(&b, "identityID, err := cookieVerifier.RequestInteger(r, %q, %q); if err != nil { return ibishttp.ErrFallback }\n", page.auth.cookie, snap.Security.SignedCookieDigest)
			} else {
				b.WriteString("cookie, tokens, err := codec.CompiledPageSession(r); if err != nil { return ibishttp.ErrFallback }\n")
				if page.auth.wardenScope != "" {
					fmt.Fprintf(&b, "identityID, wardenSalt, ok := tokens.WardenKey(%q); if !ok { return ibishttp.ErrFallback }\n", page.auth.wardenScope)
				} else {
					fmt.Fprintf(&b, "identityID, err := cookieVerifier.RequestInteger(r, %q, %q); if err != nil { return ibishttp.ErrFallback }\n", page.auth.cookie, snap.Security.SignedCookieDigest)
				}
			}
			emitContextInputs(&b, page)
			loadArgs := "r.Context(), db, identityID"
			for i, lookup := range page.auth.lookups {
				if lookup.query.Param != "" {
					loadArgs += fmt.Sprintf(", contextID%d", i)
				}
				for j, in := range lookup.query.inputs() {
					if !in.Current {
						loadArgs += ", " + contextInputName(i, j)
					}
				}
			}
			fmt.Fprintf(&b, "%s, verKey, err := %sAuthCacheLoad(%s); if err != nil { return ibishttp.ErrFallback }\n", fusedRecordVars(page), page.name, loadArgs)
			for _, lookup := range page.auth.lookups {
				fmt.Fprintf(&b, "_ = %s\n", lookup.variable)
			}
			if page.auth.wardenScope != "" {
				if page.auth.wardenPasswordNullable {
					b.WriteString("if !identity.EncryptedPassword.Valid || !ibishttp.VerifyWardenSalt(identity.EncryptedPassword.String, wardenSalt) { return ibishttp.ErrFallback }\n")
				} else {
					b.WriteString("if !ibishttp.VerifyWardenSalt(identity.EncryptedPassword, wardenSalt) { return ibishttp.ErrFallback }\n")
				}
			}
			for _, ac := range page.abilityChecks {
				fmt.Fprintf(&b, "if ok, err := bridge.EvalAbilityCached(r.Context(), %q, %q, %s, %q, %s, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n",
					page.controllerName, ac.action, ac.userID, ac.resourceClass, ac.resourceID)
			}
			for _, filter := range page.contextGuardIslands {
				uExpr, pExpr, oExpr := contextGuardIDArgs(snap, page.auth)
				fmt.Fprintf(&b, "if ok, err := bridge.EvalContextGuardCached(r.Context(), %q, %q, %s, %s, %s, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n",
					page.controllerName, filter, uExpr, pExpr, oExpr)
			}
			fmt.Fprintf(&b, "cacheKey := strings.ToLower(r.Host) + \"\\x00\" + r.URL.RequestURI() + \"\\x00\" + strconv.FormatInt(%s, 10) + \"\\x00\" + verKey\n", page.authCachedHTML.userIDExpr)
			if page.authCachedHTML.isJSON {
				if page.auth.wardenScope != "" {
					b.WriteString("_ = cookie; _ = tokens\n")
				}
				fmt.Fprintf(&b, "%sAuthCache.Serve(w, r, fallback, cacheKey, %d*time.Second, started)\nreturn nil\n}", page.name, page.authCachedHTML.ttlSeconds)
			} else {
				fmt.Fprintf(&b, "%sAuthCache.Serve(w, r, cookie, tokens, fallback, cacheKey, %d*time.Second, started)\nreturn nil\n}", page.name, page.authCachedHTML.ttlSeconds)
			}
			emitRouteConstraints(&b, page)
			continue
		}
		if page.variantGroup == "" {
			if page.optionalLocalePrefix {
				fmt.Fprintf(&b, "%sHandler := ibishttp.HandlerFunc(", page.name)
			} else {
				emitRouteRegistration(&b, page)
			}
		} else {
			if len(groups) == 0 || groups[len(groups)-1][0].variantGroup != page.variantGroup {
				groups = append(groups, []*compiledPage{})
			}
			groups[len(groups)-1] = append(groups[len(groups)-1], page)
			fmt.Fprintf(&b, "%sHandler := ibishttp.HandlerFunc(", page.name)
		}
		guard := "AnonymousHTML"
		if page.json {
			guard = "AnonymousJSON"
		}
		inputs := page.plan.inputs()
		queryKeys := pageQueryKeys(page)
		optionalKeys := optionalQueryKeys(page)
		var sessionInputs bool
		for _, in := range inputs {
			sessionInputs = sessionInputs || in.Session
		}
		if len(queryKeys) != 0 || len(optionalKeys) != 0 || page.variantGroup != "" {
			guard += "Query"
		}
		if useHostPolicy {
			fmt.Fprintf(&b, "func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\nif !hostPolicy.Allows(r) || !ibishttp.%s(r, %s, %t) { return ibishttp.ErrFallback }; started := time.Now()\n", guard, hostGuardExpr, page.allowModern)
		} else {
			fmt.Fprintf(&b, "func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\nif !ibishttp.%s(r, hosts, %t) { return ibishttp.ErrFallback }; started := time.Now()\n", guard, page.allowModern)
		}
		if page.browserOnly {
			b.WriteString("if !ibishttp.BrowserAuthenticationRequest(r) { return ibishttp.ErrFallback }\n")
		}
		for _, cookieName := range page.optionalAuthCookies {
			fmt.Fprintf(&b, "if ibishttp.HasCookie(r, %q) { return ibishttp.ErrFallback }\n", cookieName)
		}
		for _, path := range page.excludedPaths {
			fmt.Fprintf(&b, "if r.URL.Path == %q { return ibishttp.ErrFallback }\n", path)
		}
		for _, prefix := range page.excludedPrefixes {
			fmt.Fprintf(&b, "if r.URL.Path == %q || strings.HasPrefix(r.URL.Path, %q) { return ibishttp.ErrFallback }\n", prefix, prefix+"/")
		}
		for _, filter := range page.policyIslands {
			fmt.Fprintf(&b, "if ok, err := bridge.EvalPolicy(r.Context(), %q, %q); err != nil || !ok { return ibishttp.ErrFallback }\n", page.controllerName, filter)
		}
		for _, filter := range page.hostGuardIslands {
			fmt.Fprintf(&b, "if ok, err := bridge.EvalHostGuard(r.Context(), %q, %q, r.Host, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n", page.controllerName, filter)
		}
		var hostContextArgs string
		for i, hc := range page.hostContextIslands {
			if len(hc.fields) == 0 {
				fmt.Fprintf(&b, "if _, err := bridge.LoadHostContext(r.Context(), %q, %q, r.Host, nil, 10*time.Second); err != nil { return ibishttp.ErrFallback }\n", page.controllerName, hc.filter)
			} else {
				fmt.Fprintf(&b, "hostCtx%d, err := bridge.LoadHostContext(r.Context(), %q, %q, r.Host, %#v, 10*time.Second); if err != nil { return ibishttp.ErrFallback }\n", i, page.controllerName, hc.filter, hc.fields)
				hostContextArgs += fmt.Sprintf(", hostCtx%d", i)
			}
		}
		if page.plan.readsDB() && (page.fused == nil || page.plan.Param != "") {
			b.WriteString("var id int64\n")
		}
		inputArgs := ""
		if len(queryKeys) != 0 || len(optionalKeys) != 0 {
			if page.variantGroup != "" {
				b.WriteString("queryValues := params.QueryValues()\n")
			} else if len(optionalKeys) != 0 {
				fmt.Fprintf(&b, "queryValues, ok := ibishttp.QueryValuesWithOptional(r, %#v, %#v); if !ok { return ibishttp.ErrFallback }\n", queryKeys, optionalKeys)
			} else {
				quoted := make([]string, len(queryKeys))
				for i, key := range queryKeys {
					quoted[i] = strconv.Quote(key)
				}
				fmt.Fprintf(&b, "queryValues, ok := ibishttp.QueryValues(r, %s); if !ok { return ibishttp.ErrFallback }\n", strings.Join(quoted, ", "))
			}
		}
		for i, in := range inputs {
			name := fmt.Sprintf("input%d", i)
			inputArgs += ", " + name
			if !in.Session && !in.Current {
				if in.Type == "int64" {
					if page.plan != nil && page.plan.PageLimit > 0 && in.Name == page.plan.OffsetParam {
						fmt.Fprintf(&b, "var %s int64\nif rawPage := queryValues.Get(%q); rawPage != \"\" {\np, ok := ibishttp.QueryInteger(rawPage, true); if !ok || p < 1 { return ibishttp.ErrFallback }\n%s = (p - 1) * %d\n}\n", name, in.Name, name, page.plan.PageLimit)
					} else {
						fmt.Fprintf(&b, "%s, ok := ibishttp.QueryInteger(queryValues.Get(%q), %t); if !ok { return ibishttp.ErrFallback }\n", name, in.Name, in.Nonnegative)
					}
				} else {
					fmt.Fprintf(&b, "%s := queryValues.Get(%q)\n", name, in.Name)
				}
			}
		}
		if page.plan.Param != "" {
			fmt.Fprintf(&b, "id, err := strconv.ParseInt(params.Get(%q), 10, 64); if err != nil || id <= 0 { return ibishttp.ErrFallback }\n", page.plan.Param)
		}
		emitContextInputs(&b, page)
		sessionCall := "codec.PageSession(r)"
		if page.sessionAccess {
			args := "r"
			for _, key := range page.sessionKeys {
				args += ", " + strconv.Quote(key)
			}
			sessionCall = "codec.CompiledPageSession(" + args + ")"
		}
		if page.json {
			if sessionInputs {
				fmt.Fprintf(&b, "_, tokens, err := %s; if err != nil { return ibishttp.ErrFallback }\n", sessionCall)
			} else if len(page.sessionKeys) != 0 {
				fmt.Fprintf(&b, "if _, _, err := %s; err != nil { return ibishttp.ErrFallback }\n", sessionCall)
			} else {
				fmt.Fprintf(&b, "if len(r.Header.Values(\"Cookie\")) != 0 { if _, _, err := %s; err != nil { return ibishttp.ErrFallback } }\n", sessionCall)
			}
		} else {
			fmt.Fprintf(&b, "cookie, tokens, err := %s; if err != nil { return ibishttp.ErrFallback }\n", sessionCall)
		}
		if page.auth != nil {
			if page.auth.wardenScope != "" {
				fmt.Fprintf(&b, "identityID, wardenSalt, ok := tokens.WardenKey(%q); if !ok { return ibishttp.ErrFallback }\n", page.auth.wardenScope)
			} else {
				fmt.Fprintf(&b, "identityID, err := cookieVerifier.RequestInteger(r, %q, %q); if err != nil { return ibishttp.ErrFallback }\n", page.auth.cookie, snap.Security.SignedCookieDigest)
			}
			if page.fused == nil {
				if adapter == "postgresql" {
					fmt.Fprintf(&b, "identities, err := %sAuthLoad(r.Context(), db, identityID)\n", page.name)
				} else {
					fmt.Fprintf(&b, "identities, err := %sAuthLoad(r.Context(), db, %sAuthStmt, nil, identityID)\n", page.name, page.name)
				}
				b.WriteString("if err != nil || len(identities) != 1 { return ibishttp.ErrFallback }; identity := identities[0]\n")
				if page.auth.wardenScope != "" {
					if page.auth.wardenPasswordNullable {
						b.WriteString("if !identity.EncryptedPassword.Valid || !ibishttp.VerifyWardenSalt(identity.EncryptedPassword.String, wardenSalt) { return ibishttp.ErrFallback }\n")
					} else {
						b.WriteString("if !ibishttp.VerifyWardenSalt(identity.EncryptedPassword, wardenSalt) { return ibishttp.ErrFallback }\n")
					}
				}
				emitContextLoads(&b, snap, page, adapter)
			}
		}
		for i, in := range inputs {
			if in.Current {
				if page.fused == nil {
					fmt.Fprintf(&b, "input%d := %s\n", i, page.auth.input(snap, in))
				}
			} else if in.Session {
				fmt.Fprintf(&b, "input%d := tokens.SessionInteger(%q)\n", i, in.Name)
			}
		}
		renderArgs := ""
		if page.plan.readsDB() {
			if page.fused != nil {
				fmt.Fprintf(&b, "%s, records, err := %sFusedLoad(r.Context(), db%s); if err != nil { return ibishttp.ErrFallback }\n", fusedRecordVars(page), page.name, fusedCallArguments(page))
				if page.auth != nil && page.auth.wardenScope != "" {
					if page.auth.wardenPasswordNullable {
						b.WriteString("if !identity.EncryptedPassword.Valid || !ibishttp.VerifyWardenSalt(identity.EncryptedPassword.String, wardenSalt) { return ibishttp.ErrFallback }\n")
					} else {
						b.WriteString("if !ibishttp.VerifyWardenSalt(identity.EncryptedPassword, wardenSalt) { return ibishttp.ErrFallback }\n")
					}
				}
			} else if adapter == "postgresql" {
				fmt.Fprintf(&b, "records, err := %sLoad(r.Context(), db, id%s); if err != nil { return ibishttp.ErrFallback }\n", page.name, inputArgs)
			} else {
				fmt.Fprintf(&b, "records, err := %sLoad(r.Context(), db, %sStmt, %s, id%s); if err != nil { return ibishttp.ErrFallback }\n", page.name, page.name, childStmt, inputArgs)
			}
			if page.plan.Param != "" {
				b.WriteString("if len(records) != 1 { return ibishttp.ErrFallback }\n")
			}
			renderArgs = ", records"
		}
		if page.fused != nil && page.fused.contextOnly {
			fmt.Fprintf(&b, "%s, err := %sFusedLoad(r.Context(), db%s); if err != nil { return ibishttp.ErrFallback }\n", fusedRecordVars(page), page.name, fusedCallArguments(page))
		}
		for _, ac := range page.abilityChecks {
			fmt.Fprintf(&b, "if ok, err := bridge.EvalAbilityCached(r.Context(), %q, %q, %s, %q, %s, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n",
				page.controllerName, ac.action, ac.userID, ac.resourceClass, ac.resourceID)
		}
		for _, filter := range page.contextGuardIslands {
			uExpr, pExpr, oExpr := contextGuardIDArgs(snap, page.auth)
			fmt.Fprintf(&b, "if ok, err := bridge.EvalContextGuardCached(r.Context(), %q, %q, %s, %s, %s, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n",
				page.controllerName, filter, uExpr, pExpr, oExpr)
		}
		if page.auth != nil {
			renderArgs += ", identity"
			for _, lookup := range page.auth.lookups {
				renderArgs += ", " + lookup.variable
			}
		}
		if page.locale != nil {
			emitLocaleSelection(&b, snap, page.locale)
			renderArgs += ", localeIndex"
		}
		renderArgs += hostContextArgs
		b.WriteString("buf := view.AcquireBuffer(); defer view.ReleaseBuffer(buf)\n")
		if len(page.staticHeaders) > 0 {
			keys := make([]string, 0, len(page.staticHeaders))
			for k := range page.staticHeaders {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "w.Header().Set(%q, %q)\n", k, page.staticHeaders[k])
			}
		}
		if page.json {
			if snap.Security.CSPHeaderName != "" && snap.Security.CSPHeaderValue != "" && !snap.Security.CSPNonce {
				fmt.Fprintf(&b, "ibishttp.WriteCSPHeader(w, %q, %q, nil); ", snap.Security.CSPHeaderName, snap.Security.CSPHeaderValue)
			}
			fmt.Fprintf(&b, "%sRender(buf, \"http://\" + r.Host%s); ibishttp.WriteJSONPage(w,r,buf.Bytes(),started); return nil\n}", page.name, renderArgs)
		} else if len(page.islands) != 0 {
			cspStmt := ""
			if snap.Security.CSPHeaderName != "" && snap.Security.CSPHeaderValue != "" {
				cspStmt = fmt.Sprintf("ibishttp.WriteCSPHeader(w, %q, %q, tokens); ", snap.Security.CSPHeaderName, snap.Security.CSPHeaderValue)
			}
			fmt.Fprintf(&b, "if err := %sRender(r.Context(), bridge, buf, tokens, signer%s); err != nil { return err }; %sibishttp.WritePage(w, r, cookie, %q, buf.Bytes(), started); return nil\n}", page.name, renderArgs, cspStmt, stylesheetPreloads(snap))
		} else {
			cspStmt := ""
			if snap.Security.CSPHeaderName != "" && snap.Security.CSPHeaderValue != "" {
				cspStmt = fmt.Sprintf("ibishttp.WriteCSPHeader(w, %q, %q, tokens); ", snap.Security.CSPHeaderName, snap.Security.CSPHeaderValue)
			}
			fmt.Fprintf(&b, "%sRender(buf, tokens, signer%s); %sibishttp.WritePage(w, r, cookie, %q, buf.Bytes(), started); return nil\n}", page.name, renderArgs, cspStmt, stylesheetPreloads(snap))
		}
		if page.authCachedHTML != nil {
			if page.authCachedHTML.isJSON {
				fmt.Fprintf(&b, "%sAuthCache := ibishttp.NewAuthenticatedJSONCache(512)\n", page.name)
			} else {
				fmt.Fprintf(&b, "%sAuthCache := ibishttp.NewAuthenticatedHTMLCache(512)\n", page.name)
			}
			emitRouteRegistration(&b, page)
			b.WriteString("func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\n")
			if useHostPolicy {
				b.WriteString("if !hostPolicy.Allows(r) { return ibishttp.ErrFallback }; started := time.Now()\n")
			} else {
				b.WriteString("if !ibishttp.AllowedHost(r, hosts) { return ibishttp.ErrFallback }; started := time.Now()\n")
			}
			if page.authCachedHTML.isJSON {
				b.WriteString("if r.Header.Get(\"Authorization\") != \"\" { return ibishttp.ErrFallback }\n")
			} else if page.browserOnly {
				b.WriteString("if !ibishttp.BrowserAuthenticationRequest(r) { return ibishttp.ErrFallback }\n")
			}
			for _, path := range page.excludedPaths {
				fmt.Fprintf(&b, "if r.URL.Path == %q { return ibishttp.ErrFallback }\n", path)
			}
			for _, prefix := range page.excludedPrefixes {
				fmt.Fprintf(&b, "if r.URL.Path == %q || strings.HasPrefix(r.URL.Path, %q) { return ibishttp.ErrFallback }\n", prefix, prefix+"/")
			}
			for _, filter := range page.hostGuardIslands {
				fmt.Fprintf(&b, "if ok, err := bridge.EvalHostGuard(r.Context(), %q, %q, r.Host, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n", page.controllerName, filter)
			}
			if page.authCachedHTML.isJSON && page.auth.wardenScope == "" {
				fmt.Fprintf(&b, "identityID, err := cookieVerifier.RequestInteger(r, %q, %q); if err != nil { return ibishttp.ErrFallback }\n", page.auth.cookie, snap.Security.SignedCookieDigest)
			} else {
				b.WriteString("cookie, tokens, err := codec.CompiledPageSession(r); if err != nil { return ibishttp.ErrFallback }\n")
				if page.auth.wardenScope != "" {
					fmt.Fprintf(&b, "identityID, wardenSalt, ok := tokens.WardenKey(%q); if !ok { return ibishttp.ErrFallback }\n", page.auth.wardenScope)
				} else {
					fmt.Fprintf(&b, "identityID, err := cookieVerifier.RequestInteger(r, %q, %q); if err != nil { return ibishttp.ErrFallback }\n", page.auth.cookie, snap.Security.SignedCookieDigest)
				}
			}
			emitContextInputs(&b, page)
			loadArgs := "r.Context(), db, identityID"
			for i, lookup := range page.auth.lookups {
				if lookup.query.Param != "" {
					loadArgs += fmt.Sprintf(", contextID%d", i)
				}
				for j, in := range lookup.query.inputs() {
					if !in.Current {
						loadArgs += ", " + contextInputName(i, j)
					}
				}
			}
			fmt.Fprintf(&b, "%s, verKey, err := %sAuthCacheLoad(%s); if err != nil { return ibishttp.ErrFallback }\n", fusedRecordVars(page), page.name, loadArgs)
			for _, lookup := range page.auth.lookups {
				fmt.Fprintf(&b, "_ = %s\n", lookup.variable)
			}
			if page.auth.wardenScope != "" {
				if page.auth.wardenPasswordNullable {
					b.WriteString("if !identity.EncryptedPassword.Valid || !ibishttp.VerifyWardenSalt(identity.EncryptedPassword.String, wardenSalt) { return ibishttp.ErrFallback }\n")
				} else {
					b.WriteString("if !ibishttp.VerifyWardenSalt(identity.EncryptedPassword, wardenSalt) { return ibishttp.ErrFallback }\n")
				}
			}
			for _, ac := range page.abilityChecks {
				fmt.Fprintf(&b, "if ok, err := bridge.EvalAbilityCached(r.Context(), %q, %q, %s, %q, %s, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n",
					page.controllerName, ac.action, ac.userID, ac.resourceClass, ac.resourceID)
			}
			for _, filter := range page.contextGuardIslands {
				uExpr, pExpr, oExpr := contextGuardIDArgs(snap, page.auth)
				fmt.Fprintf(&b, "if ok, err := bridge.EvalContextGuardCached(r.Context(), %q, %q, %s, %s, %s, 10*time.Second); err != nil || !ok { return ibishttp.ErrFallback }\n",
					page.controllerName, filter, uExpr, pExpr, oExpr)
			}
			fmt.Fprintf(&b, "cacheKey := strings.ToLower(r.Host) + \"\\x00\" + r.URL.RequestURI() + \"\\x00\" + strconv.FormatInt(%s, 10) + \"\\x00\" + verKey\n", page.authCachedHTML.userIDExpr)
			if page.authCachedHTML.isJSON {
				if page.auth.wardenScope != "" {
					b.WriteString("_ = cookie; _ = tokens\n")
				}
				fmt.Fprintf(&b, "%sAuthCache.Serve(w, r, fallback, cacheKey, %d*time.Second, started)\nreturn nil\n}", page.name, page.authCachedHTML.ttlSeconds)
			} else {
				fmt.Fprintf(&b, "%sAuthCache.Serve(w, r, cookie, tokens, fallback, cacheKey, %d*time.Second, started)\nreturn nil\n}", page.name, page.authCachedHTML.ttlSeconds)
			}
			emitRouteConstraints(&b, page)
			continue
		}
		if page.variantGroup == "" {
			if page.optionalLocalePrefix {
				b.WriteString(")\n")
				emitRouteRegistration(&b, page)
				fmt.Fprintf(&b, "%sHandler", page.name)
				emitRouteConstraints(&b, page)
				emitOptionalLocaleRegistration(&b, page, page.name+"Handler")
			} else {
				emitRouteConstraints(&b, page)
			}
		} else {
			b.WriteString(")\n")
		}
	}
	for _, group := range groups {
		emitRouteRegistration(&b, group[0])
		b.WriteString("ibishttp.QueryVariants(\n")
		for _, page := range group {
			fmt.Fprintf(&b, "ibishttp.QueryVariant{Required: %#v, Optional: %#v, Conditions: []ibishttp.QueryCondition{", pageQueryKeys(page), optionalQueryKeys(page))
			for _, condition := range page.conditions {
				fmt.Fprintf(&b, "{Name: %q, Present: %t},", condition.Name, condition.Present)
			}
			fmt.Fprintf(&b, "}, Handler: %sHandler},\n", page.name)
		}
		b.WriteString(")")
		emitRouteConstraints(&b, group[0])
	}
	b.WriteString("ibishttp.ApplyCustomRoutes(ibishttp.CustomContext{\n")
	b.WriteString("Router: rt, Fallback: fallback, SessionCodec: codec, TurboSigner: signer, AllowedHosts: hosts, Bridge: bridge")
	if hasCookieVerifier {
		b.WriteString(", CookieVerifier: cookieVerifier")
	}
	if useHostPolicy {
		b.WriteString(", HostPolicy: hostPolicy")
	}
	if (hasReads || hasMutations) && adapter == "postgresql" {
		b.WriteString(", PostgresDB: db")
	} else if hasReads && adapter == "sqlite3" {
		b.WriteString(", SQLiteDB: db")
	}
	b.WriteString(",\n})\n")
	b.WriteString("return rt.ServeFast, nil\n})\n}\n")
	return format.Source(b.Bytes())
}
