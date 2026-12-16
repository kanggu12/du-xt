//go:build throwaway

package remove

import (
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/throwaway"
)

// TestMain runs the tests of this package where nothing can be lost.
func TestMain(m *testing.M) { throwaway.Main(m) }
