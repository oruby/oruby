package codegen

import "github.com/oruby/oruby/ibis/snapshot"

// CompilationReport explains the outcome of every route inspected at build time.
type CompilationReport struct {
	Native int             `json:"native"`
	Routes []RouteDecision `json:"routes"`
}

type RouteDecision struct {
	Verb                  string               `json:"verb"`
	Pattern               string               `json:"pattern"`
	Controller            string               `json:"controller"`
	Action                string               `json:"action"`
	Native                bool                 `json:"native"`
	FastPathKind          string               `json:"fast_path_kind,omitempty"`
	QueryConditions       []parameterCondition `json:"query_conditions,omitempty"`
	Reason                string               `json:"reason,omitempty"`
	SQLSource             string               `json:"sql_source,omitempty"`
	SQLCaptureIssue       string               `json:"sql_capture_issue,omitempty"`
	CapturedHelpers       int                  `json:"captured_helpers,omitempty"`
	RubyIslands           []string             `json:"ruby_islands,omitempty"`
	PolicyIslands         []string             `json:"policy_islands,omitempty"`
	SessionKeys           []string             `json:"required_session_keys,omitempty"`
	NamedScopes           []string             `json:"named_scopes,omitempty"`
	Locales               []string             `json:"locales,omitempty"`
	RelationSource        string               `json:"relation_source,omitempty"`
	JoinAssociations      []string             `json:"join_associations,omitempty"`
	Subqueries            int                  `json:"subqueries,omitempty"`
	DefaultScoped         bool                 `json:"default_scoped,omitempty"`
	Distinct              bool                 `json:"distinct,omitempty"`
	BrowserAuthentication bool                 `json:"browser_authentication,omitempty"`
	SignedCookie          string               `json:"signed_cookie,omitempty"`
	ContextAliases        []string             `json:"context_aliases,omitempty"`
	ContextLookups        []string             `json:"context_lookups,omitempty"`
	ContextPolicyQueries  int                  `json:"context_policy_queries,omitempty"`
	ContextGuards         int                  `json:"context_guards,omitempty"`
	RequestContext        string               `json:"request_context,omitempty"`
	FusedContext          bool                 `json:"fused_context,omitempty"`
	DatabaseRoundTrips    int                  `json:"database_round_trips,omitempty"`
	BatchedQueries        int                  `json:"batched_queries,omitempty"`
}

func (r *CompilationReport) add(route snapshot.Route, reason string) {
	if r == nil {
		return
	}
	native := reason == ""
	if native {
		r.Native++
	}
	r.Routes = append(r.Routes, RouteDecision{Verb: route.Verb, Pattern: route.Pattern, Controller: route.Controller, Action: route.Action, Native: native, Reason: reason})
}
