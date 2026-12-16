//go:build throwaway

package files

import (
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/throwaway"
)

// TestMain starts no test of this package where a wrong deletion could cost something.
func TestMain(m *testing.M) { throwaway.Main(m) }
