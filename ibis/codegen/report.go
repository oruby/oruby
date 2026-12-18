package codegen

import "github.com/oruby/oruby/ibis/snapshot"

// CompilationReport explains the outcome of every route inspected at build time.
type CompilationReport struct {
	Native int             `json:"native"`
	Routes []RouteDecision `json:"routes"`
}

type RouteDecision struct {
	Verb       string `json:"verb"`
	Pattern    string `json:"pattern"`
	Controller string `json:"controller"`
	Action     string `json:"action"`
	Native     bool   `json:"native"`
	Reason     string `json:"reason,omitempty"`
}

func (r *CompilationReport) add(route snapshot.Route, reason string) {
	if r == nil {
		return
	}
	native := reason == ""
	if native {
		r.Native++
	}
	r.Routes = append(r.Routes, RouteDecision{route.Verb, route.Pattern, route.Controller, route.Action, native, reason})
}
