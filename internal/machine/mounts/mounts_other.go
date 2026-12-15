//go:build !linux

package mounts

import "errors"

// Find fails: filesystems are looked up on Linux only so far.
func Find(string) (Disk, error) { return Disk{}, errors.ErrUnsupported }

// Usage fails as Find does.
func (Disk) Usage() (Usage, error) { return Usage{}, errors.ErrUnsupported }

// Repeated is false.
func Repeated(string) bool { return false }
