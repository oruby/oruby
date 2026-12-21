package codegen

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

var publicMaxAgeRx = regexp.MustCompile(`max-age=([0-9]+)`)

func compileCachedJSONRoute(vm *pure.MrbState, snap *snapshot.Snapshot, r snapshot.Route, serial int) (*compiledPage, bool) {
	if r.Verb != "GET" || r.DynamicConstraint || r.Endpoint != "ActionDispatch::Routing::RouteSet::Dispatcher" {
		return nil, false
	}
	constraints, reason := validateRouteConstraints(r)
	if reason != "" {
		return nil, false
	}
	var controller *snapshot.Controller
	for i := range snap.Controllers {
		if snap.Controllers[i].Path == r.Controller {
			controller = &snap.Controllers[i]
			break
		}
	}
	if controller == nil {
		return nil, false
	}
	var action snapshot.Method
	for _, m := range controller.Actions {
		if m.Name == r.Action {
			action = m
			break
		}
	}
	if action.Closure || action.RITE == "" {
		return nil, false
	}
	data, err := base64.StdEncoding.DecodeString(action.RITE)
	if err != nil {
		return nil, false
	}
	binary, err := pure.ReadIrep(vm, data)
	if err != nil || binary.Irep == nil {
		return nil, false
	}
	ttlSeconds := 0
	hasCacheControl := false
	hasRender := false
	hasJSON := false
	for _, pool := range binary.Irep.Pool {
		if pool.Type != pure.PoolStr && pool.Type != pure.PoolSStr {
			continue
		}
		s := string(pool.Str)
		if s == "Cache-Control" {
			hasCacheControl = true
		}
		if strings.Contains(s, "public") && strings.Contains(s, "max-age=") {
			if m := publicMaxAgeRx.FindStringSubmatch(s); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
					ttlSeconds = n
				}
			}
		}
	}
	d := &decodedMethod{vm: vm, irep: binary.Irep}
	for i := range d.irep.Syms {
		switch d.symbol(uint16(i)) {
		case "render":
			hasRender = true
		case "json":
			hasJSON = true
		}
	}
	if !hasCacheControl || ttlSeconds <= 0 || !hasRender || !hasJSON {
		return nil, false
	}
	return &compiledPage{
		route:           r,
		plan:            &queryPlan{Fresh: true},
		name:            fmt.Sprintf("ibisPage%d", serial),
		constraints:     constraints,
		fastKind:        "cached_json",
		cacheTTLSeconds: ttlSeconds,
	}, true
}
