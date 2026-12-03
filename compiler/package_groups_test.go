package compiler

import (
	"slices"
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
	}, 1, "orubyapp/main")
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
