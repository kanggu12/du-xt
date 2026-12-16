//go:build !linux

package files

import (
	"context"
	"errors"

	"github.com/kanggu12/du-xt/internal/core/tree"
)

// Target is a folder or a file to delete.
type Target struct{ Entry tree.Entry }

// Aim fails: folders are read on Linux only.
func Aim(string, []string) (*Target, error) { return nil, errors.ErrUnsupported }

// Room is one, as there is none to find.
func Room() int { return 1 }

// Close does nothing.
func (*Target) Close() {}

// Seen is not reached without Aim.
func (*Target) Seen() error { return nil }

// Mount is not reached without Aim.
func (*Target) Mount() int { return 0 }

// Path is not reached without Aim.
func (*Target) Path() string { return "" }

// Watcher is told how a deletion goes.
type Watcher struct {
	Gone func(path func() string, disk int64)
	Left func(path string, err error)
}

// Delete is not reached without Aim.
func (*Target) Delete(context.Context, Watcher) bool { return false }
