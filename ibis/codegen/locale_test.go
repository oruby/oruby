package codegen

import (
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestLowerLocaleCallback(t *testing.T) {
	snap := &snapshot.Snapshot{
		App: snapshot.AppConfig{
			NativeLocale: true, NativeQueryParams: true, NativeStringHelpers: true,
			DefaultLocale: "en", AvailableLocales: []string{"fr", "en"},
		},
		ResolvedTranslations: map[string]map[string]snapshot.CapturedTranslation{
			"en": {"catalog.title": {Value: "Catalog"}},
		},
	}
	symbols := []string{"I18n", "params", "locale", "presence", "default_locale", "locale="}
	code := []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpSSEND), 4, 1, 0,
		byte(pure.OpLOADSYM), 5, 2,
		byte(pure.OpGETIDX), 4,
		byte(pure.OpSEND0), 4, 3,
		byte(pure.OpJMPIF), 4, 0, 6,
		byte(pure.OpGETCONST), 4, 0,
		byte(pure.OpSEND0), 4, 4,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 5, 1,
		byte(pure.OpRETURN), 2,
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	method := relationMethod(t, "set_locale", symbols, code)
	method.TopLevelConstants = true
	plan := lowerLocaleCallback(vm, snap, nil, method)
	if plan == nil || plan.param != "locale" || plan.staticDefault {
		t.Fatalf("incorrect locale plan: %#v", plan)
	}
	plan.translation(snap, "catalog.title", false)
	if locales := plan.supportedLocales(); len(locales) != 1 || locales[0] != "en" {
		t.Fatalf("missing translation should exclude locale: %v", locales)
	}
	code[22] = 5
	method = relationMethod(t, "set_locale", symbols, code)
	method.TopLevelConstants = true
	if lowerLocaleCallback(vm, snap, nil, method) != nil {
		t.Fatal("accepted unexpected branch target")
	}
	method = relationMethod(t, "reset_locale", symbols, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpGETCONST), 4, 0,
		byte(pure.OpSEND0), 4, 4,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 5, 1,
		byte(pure.OpRETURN), 2,
	})
	method.TopLevelConstants = true
	if plan := lowerLocaleCallback(vm, snap, nil, method); plan == nil || !plan.staticDefault {
		t.Fatalf("incorrect default locale plan: %#v", plan)
	}
}
