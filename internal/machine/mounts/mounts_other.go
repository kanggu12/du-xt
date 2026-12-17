//go:build !linux

package mounts

import "errors"

// Find fails: filesystems are looked up on Linux only.
func Find(string) (Disk, error) { return Disk{}, errors.ErrUnsupported }

// Table fails as Find does.
func Table(string) ([]Mount, error) { return nil, errors.ErrUnsupported }

// Whole fails as Find does.
func Whole() ([]Mount, error) { return nil, errors.ErrUnsupported }

// Usage fails as Find does.
func (Disk) Usage() (Usage, error) { return Usage{}, errors.ErrUnsupported }

// Repeated does not know.
func Repeated(string) (twice, loop bool) { return false, true }

// Archive is false.
func Archive(string) bool { return false }

// ArchiveBelow is never so here.
func ArchiveBelow(string) bool { return false }

// Archives are the GPFS filesystems mounted here. There are none.
func Archives() []uint64 { return nil }
