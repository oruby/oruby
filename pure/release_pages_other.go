//go:build !linux

package pure

// ReleaseBootPages does nothing here (see release_pages_linux.go).
func (mrb *MrbState) ReleaseBootPages() {}
