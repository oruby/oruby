package codegen

import (
	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func isFormatPredicateGuard(g SymGuard) (string, bool) {
	if g.Cond == nil || g.Cond.Kind != SymCall || g.Cond.Recv == nil {
		return "", false
	}
	if g.Cond.Recv.Kind != SymCall || g.Cond.Recv.Method != "format" || g.Cond.Recv.Recv == nil || g.Cond.Recv.Recv.Kind != SymCall || g.Cond.Recv.Recv.Method != "request" {
		return "", false
	}
	switch g.Cond.Method {
	case "jsonapi?", "json?", "xml?":
		return g.Cond.Method, true
	}
	return "", false
}

func evalActionNameGuard(g SymGuard, actionName string) (bool, bool) {
	if g.Cond == nil || g.Cond.Kind != SymCall || g.Cond.Method != "==" || len(g.Cond.Args) != 1 {
		return false, false
	}
	l, r := g.Cond.Recv, g.Cond.Args[0]
	var lit string
	switch {
	case l != nil && l.Kind == SymCall && l.Method == "action_name" && r != nil && r.Kind == SymString:
		lit = r.Str
	case r != nil && r.Kind == SymCall && r.Method == "action_name" && l != nil && l.Kind == SymString:
		lit = l.Str
	default:
		return false, false
	}
	eq := lit == actionName
	if g.Truthy {
		return eq, true
	}
	return !eq, true
}

func layoutFromReturn(v *SymVal, defLayout string) (string, bool) {
	if v == nil {
		return "", false
	}
	switch v.Kind {
	case SymString:
		if v.Str == "" {
			return "", false
		}
		return v.Str, true
	case SymNil:
		return defLayout, true
	}
	return "", false
}

func resolveControllerLayout(vm *pure.MrbState, controller *snapshot.Controller, actionName string, jsonFormat bool) (string, bool) {
	if controller == nil || !controller.NativeView {
		return "", false
	}
	if controller.Layout != "" {
		return controller.Layout, false
	}
	if jsonFormat {
		return "", false
	}
	defLayout := controller.DefaultLayout
	if defLayout == "" {
		defLayout = "application"
	}
	if controller.LayoutProc != nil {
		s := AnalyzeMethod(vm, *controller.LayoutProc)
		if s == nil || s.Truncated || len(s.Paths) == 0 {
			return "", false
		}
		if ret, ok := s.SingleReturn(); ok {
			if name, ok := layoutFromReturn(ret, defLayout); ok {
				return name, false
			}
			return "", false
		}
		chosen := ""
		matchedPaths := 0
		for _, p := range s.Paths {
			allNegFormat := len(p.Guards) > 0
			for _, g := range p.Guards {
				if _, ok := isFormatPredicateGuard(g); !ok || g.Truthy {
					allNegFormat = false
					break
				}
			}
			if !allNegFormat {
				continue
			}
			name, ok := layoutFromReturn(p.Return, defLayout)
			if !ok {
				return "", false
			}
			if chosen == "" {
				chosen = name
			} else if chosen != name {
				return "", false
			}
			matchedPaths++
		}
		if matchedPaths > 0 {
			return chosen, true
		}
		return "", false
	}
	if controller.LayoutMethod != "" {
		var m *snapshot.Method
		for i := range controller.Methods {
			if controller.Methods[i].Name == controller.LayoutMethod {
				m = &controller.Methods[i]
				break
			}
		}
		if m == nil {
			return "", false
		}
		s := AnalyzeMethod(vm, *m)
		if s == nil || s.Truncated || len(s.Paths) == 0 {
			return "", false
		}
		chosen := ""
		matchedPaths := 0
		for _, p := range s.Paths {
			consistent := true
			for _, g := range p.Guards {
				if g.Cond == nil {
					consistent = false
					break
				}
				if okVal, isActionGuard := evalActionNameGuard(g, actionName); isActionGuard {
					if !okVal {
						consistent = false
						break
					}
					continue
				}
				consistent = false
				break
			}
			if !consistent {
				continue
			}
			name, ok := layoutFromReturn(p.Return, defLayout)
			if !ok {
				return "", false
			}
			if chosen == "" {
				chosen = name
			} else if chosen != name {
				return "", false
			}
			matchedPaths++
		}
		if matchedPaths > 0 {
			return chosen, false
		}
	}
	return "", false
}
