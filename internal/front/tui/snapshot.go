package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// Snapshot draws one frame of the screen without a terminal: the folder is
// measured, the disk read for some seconds of the backend's clock, then the
// keys pressed in order. The tests read it, and the README's pictures are
// made from it.
//
// Nobody reads the list of what goes before the next key is pressed here, so nothing but the
// demo can be deleted from.
func Snapshot(b Backend, top string, w, h int, dark, readOnly bool, keys []string) (string, error) {
	m := newModel(context.Background(), b, top)
	_, demo := b.(*Demo)
	m.readOnly = readOnly || !demo
	m.width, m.height, m.th = w, h, NewTheme(dark)
	// measure, look and readUsage change the model they are called on, so
	// each is called before the model is handed to step.
	cmd := m.measure(false)
	m = step(m, cmd)
	m = step(m, m.findDisk())
	// step leaves the read the disk asks for untaken: the reads below are
	// the ones the frame shows.
	m.reading = false
	// Eleven reads, a second apart on the demo's clock: the rate needs ten
	// seconds.
	for range 11 {
		cmd := m.readUsage()
		m = step(m, cmd)
	}
	for _, k := range keys {
		// wait lets the now screen take one more look.
		if k == "wait" {
			if m.mode == modeNow {
				cmd := m.look()
				m = step(m, cmd)
			}
			continue
		}
		msg, err := snapshotKey(k)
		if err != nil {
			return "", err
		}
		next, cmd := m.Update(msg)
		m = next.(model)
		// A look of the now screen is taken once, so the frame shows it; the
		// screen would then take the next.
		if m.mode == modeNow && m.watch == nil {
			m = step(m, cmd)
		}
		// A scan again is measured before the next key, and so are the review of what is
		// marked and the deletion.
		if m.busy() {
			m = step(m, cmd)
		}
		m = withFiles(m)
	}
	return withFiles(m).View().Content, nil
}

// withFiles waits for the files of the open folder, where their row is selected or they are open:
// they come a moment after that.
func withFiles(m model) model {
	if r, ok := m.selected(); m.mode == modeMain && (m.inFiles || ok && r.files) && m.cache.files[m.dir()] == nil {
		delete(m.cache.files, m.dir())
		m = step(m, m.askFiles())
	}
	return m
}

// step runs a command and gives its message to the model, once: what the
// model asks for next is left.
func step(m model, cmd tea.Cmd) model {
	if cmd == nil {
		return m
	}
	msg := cmd()
	if msg == nil {
		return m
	}
	next, _ := m.Update(msg)
	return next.(model)
}

// snapshotKey is a key pressed by its name, as tea writes it.
func snapshotKey(name string) (tea.KeyPressMsg, error) {
	codes := map[string]rune{
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "backspace": tea.KeyBackspace,
		"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
		"space": tea.KeySpace,
	}
	if c, ok := codes[name]; ok {
		return tea.KeyPressMsg{Code: c}, nil
	}
	if r := []rune(name); len(r) == 1 {
		return tea.KeyPressMsg{Code: r[0], Text: name}, nil
	}
	return tea.KeyPressMsg{}, fmt.Errorf("no key %q: use up, down, left, right, enter, esc, backspace, pgup, pgdown, home, end, space, wait, or one letter", name)
}
