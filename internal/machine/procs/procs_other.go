//go:build !linux

package procs

import (
	"errors"

	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Scanner looks at the open files of all programs.
type Scanner struct{}

// NewScanner makes a Scanner.
func NewScanner(func(mounts.Mount) bool) *Scanner { return &Scanner{} }

// Scan fails: open files are looked up on Linux only.
func (*Scanner) Scan() ([]Open, int, error) { return nil, 0, errors.ErrUnsupported }

// Mapped is none.
func (*Scanner) Mapped() []Open { return nil }

// Loops are none.
func Loops() map[string]string { return nil }

// Others are none.
func Others() []Apart { return nil }

// Name is empty.
func Name(int) string { return "" }
