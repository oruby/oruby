package codegen

import "github.com/oruby/oruby/ibis/snapshot"

// CompilationReport explains the outcome of every route inspected at build time.
type CompilationReport struct {
	Native int             `json:"native"`
	Routes []RouteDecision `json:"routes"`
}

type RouteDecision struct {
	Verb            string   `json:"verb"`
	Pattern         string   `json:"pattern"`
	Controller      string   `json:"controller"`
	Action          string   `json:"action"`
	Native          bool     `json:"native"`
	Reason          string   `json:"reason,omitempty"`
	SQLSource       string   `json:"sql_source,omitempty"`
	SQLCaptureIssue string   `json:"sql_capture_issue,omitempty"`
	CapturedHelpers int      `json:"captured_helpers,omitempty"`
	SessionKeys     []string `json:"required_session_keys,omitempty"`
	NamedScopes     []string `json:"named_scopes,omitempty"`
	SignedCookie    string   `json:"signed_cookie,omitempty"`
	RequestContext  string   `json:"request_context,omitempty"`
	BatchedQueries  int      `json:"batched_queries,omitempty"`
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
