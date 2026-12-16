package doctor

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/kanggu12/du-xt/internal/engine/snap"
)

// TestAPipeIsNoFolder asks about a pipe that nobody writes to. Opening it would wait for that.
func TestAPipeIsNoFolder(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	if r := Run(pipe, snap.Store{Dir: t.TempDir()}, nil); !errors.Is(r.ProbeErr, syscall.ENOTDIR) {
		t.Errorf("%v", r.ProbeErr)
	}
}
