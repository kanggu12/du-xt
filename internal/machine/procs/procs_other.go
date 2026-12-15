//go:build !linux

package procs

import "errors"

// Scan fails: open files are looked up on Linux only so far.
func Scan(func(dev uint64) bool) ([]Open, int, error) { return nil, 0, errors.ErrUnsupported }

// Name is empty.
func Name(int) string { return "" }
