package compiler

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanSourceGemGroups(t *testing.T) {
	gem := sourceGemDir("gems/example-1.0/lib/sub.rb")
	groups := planGroups([]rawModule{
		{index: 0, text: "func Mod_0_Init() {}"},
		{index: 1, text: "func Mod_1_Init() {}", gem: gem},
		{index: 2, text: "func Mod_2_Init() {}", gem: gem},
		{index: 3, text: "func Mod_3_Init() { Mod_4_Init() }"},
		{index: 4, text: "func Mod_4_Init() {}", gem: "gems/shared-1.0"},
	}, 1, 0, "orubyapp/main")
	if len(groups) != 3 {
		t.Fatalf("groups: %+v", groups)
	}
	if groups[1].importPath != "orubyapp/main/gems/example-1.0" || !slices.Equal(groups[1].modules, []int{1, 2}) {
		t.Fatalf("gem package: %+v", groups[1])
	}
	if !slices.Equal(groups[2].modules, []int{3, 4}) {
		t.Fatalf("shared calls split across packages: %+v", groups[2])
	}
}

func TestPlanBoundedGemGroups(t *testing.T) {
	gem := "gems/example-1.0"
	groups := planGroups([]rawModule{
		{index: 0, text: "func Mod_0_Init() {}"},
		{index: 1, text: strings.Repeat("x", 60) + " Mod_3_Init()", gem: gem},
		{index: 2, text: strings.Repeat("x", 60), gem: gem},
		{index: 3, text: "func Mod_3_Init() {}", gem: gem},
	}, 40, 100, "orubyapp/main")
	if len(groups) != 3 || !slices.Equal(groups[1].modules, []int{1, 3}) || !slices.Equal(groups[2].modules, []int{2}) {
		t.Fatalf("expected two gem packages with direct calls kept together: %+v", groups)
	}
	for _, group := range groups[1:] {
		if !strings.HasPrefix(group.importPath, "orubyapp/main/"+gem+"/") {
			t.Fatalf("gem package outside gem directory: %+v", group)
		}
	}
}
