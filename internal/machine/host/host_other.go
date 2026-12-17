//go:build !linux

package host

import "errors"

// Now knows nothing elsewhere.
func Now() Busy { return Busy{} }

// StepBack is not there.
func StepBack() error { return errors.ErrUnsupported }
