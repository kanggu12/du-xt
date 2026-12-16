//go:build !linux

package cli

import "os"

// forgetTyped does nothing: nothing is deleted on other systems.
func forgetTyped(*os.File) {}
