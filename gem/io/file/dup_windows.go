package file

import "errors"

// dupOnto: Windows has no dup2 of a handle onto another; the callers give
// the IO a duplicate of the handle instead
func dupOnto(oldfd, newfd int) error { return errors.ErrUnsupported }
