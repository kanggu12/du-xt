package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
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

// TestOnGPFSTheProgramsAreLookedFor takes a folder for GPFS, with mmlsattr in PATH and no eeadm.
func TestOnGPFSTheProgramsAreLookedFor(t *testing.T) {
	bin := t.TempDir()
	mmlsattr := filepath.Join(bin, "mmlsattr")
	if err := os.WriteFile(mmlsattr, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if r := Run(t.TempDir(), snap.Store{}, errors.New("none")); r.Archive || r.Mmlsattr != "" {
		t.Errorf("%+v", r)
	}
	archive = func(string) bool { return true }
	defer func() { archive = mounts.Archive }()
	if r := Run(t.TempDir(), snap.Store{}, errors.New("none")); !r.Archive || r.Mmlsattr != mmlsattr || r.Eeadm != "" {
		t.Errorf("%v %q %q", r.Archive, r.Mmlsattr, r.Eeadm)
	}
}
