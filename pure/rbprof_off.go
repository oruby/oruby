//go:build !pure_rbprof

// Ruby stack sampler stubs: see rbprof_on.go.
// Port of: (none; oruby profiling aid)

package pure

const rbProfEnabled = false

func rbProfRegister(mrb *MrbState) {}

func rbProfPoll(mrb *MrbState) {}
