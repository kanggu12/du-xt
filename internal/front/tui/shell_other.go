//go:build !unix

package tui

import tea "charm.land/bubbletea/v2"

// resumable is false: there is no fg.
var resumable = func() bool { return false }

// suspend is not asked for.
func (model) suspend() tea.Cmd { return nil }
