package pure

import (
	"slices"
	"testing"
)

// An mrbgems method that calls a C helper of mruby's pure lacks is dropped
// (loadMrbgems), and the method is silently missing: Range#overlap?,
// Array#combination and Hash#< once were. Only the ones pure answers in Go
// otherwise may be dropped.
func TestMrbgemsHelpersPresent(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	allowed := []string{"Array#count", "Array#max", "Array#min", "Array#minmax"}
	for _, m := range *droppedMrbgems.Load() {
		if !slices.Contains(allowed, m) {
			t.Errorf("mrbgems method %s dropped: port its __helper to pure", m)
		}
	}
}
