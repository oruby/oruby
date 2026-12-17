//go:build !gc_verify

package pure

const gcVerifyEnabled = false

func (mrb *MrbState) verifyMinorGC(start, n uint32) {}
