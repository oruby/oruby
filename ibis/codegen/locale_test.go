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
	plan := lowerLocaleCallback(vm, snap, nil, method, nil)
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
	if lowerLocaleCallback(vm, snap, nil, method, nil) != nil {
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
	if plan := lowerLocaleCallback(vm, snap, nil, method, nil); plan == nil || !plan.staticDefault {
		t.Fatalf("incorrect default locale plan: %#v", plan)
	}

	// Composite callback: sets I18n.locale = ... with Current.user.try(:lang) fallback (auth == nil)
	// followed by trailing context lookup on :shortcode.
	comp := compiledTestMethod(t, vm, `
		class CompositeLocaleCtrl
			def set_locale_and_current_project
				requested = params[:locale].to_s.presence
				I18n.locale = if requested && %w[en sr].include?(requested)
					requested
				else
					Current.user.try(:lang).presence || I18n.default_locale
				end
				request.path_parameters[:shortcode]
			end
		end
	`, "CompositeLocaleCtrl", "set_locale_and_current_project")
	comp.TopLevelConstants = true
	if plan := lowerLocaleCallback(vm, snap, nil, comp, []string{"locale"}); plan == nil || plan.param != "locale" {
		t.Fatalf("expected composite locale callback to lower on [locale], got %#v", plan)
	}
	if plan := lowerLocaleCallback(vm, snap, nil, comp, []string{"shortcode"}); plan != nil {
		t.Fatalf("expected composite locale callback to reject when shortcode is required, got %#v", plan)
	}

	// Reject composite callback when trailing code writes @ivar or calls redirect_to.
	badComp := compiledTestMethod(t, vm, `
		class BadCompositeLocaleCtrl
			def set_locale_bad
				I18n.locale = params[:locale].presence || I18n.default_locale
				@branding = nil
			end
		end
	`, "BadCompositeLocaleCtrl", "set_locale_bad")
	badComp.TopLevelConstants = true
	if plan := lowerLocaleCallback(vm, snap, nil, badComp, []string{"locale"}); plan != nil {
		t.Fatalf("expected composite locale callback writing @ivar to be rejected, got %#v", plan)
	}
}

func TestSymbolI18nWithDefaultOption(t *testing.T) {
	c := &pageCompiler{
		snap: &snapshot.Snapshot{
			App: snapshot.AppConfig{NativeI18n: true, DefaultLocale: "en"},
			I18n: map[string]map[string]string{
				"en": {"known_key": "Known Translation"},
			},
		},
	}
	got, ok := c.value(`t(:user_approvals, default: "User Approvals")`)
	if !ok || got != `"User Approvals"` {
		t.Fatalf("t(:user_approvals, default: ...) = (%q, %v)", got, ok)
	}
	got2, ok2 := c.value(`t(:known_key, default: "Fallback")`)
	if !ok2 || got2 != `"Known Translation"` {
		t.Fatalf("t(:known_key, default: ...) = (%q, %v)", got2, ok2)
	}
}
