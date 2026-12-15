// Package tui is duxt's screen: the folders of a disk, the largest first, with
// what each grew lately, how fast the disk fills, and what grows it now.
package tui

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// mode is what the screen shows.
type mode int

const (
	modeScan mode = iota // measuring the folder
	modeMain             // its folders
	modeNow              // what grows the disk now
	modeHelp             // the keys and their commands
)

// sortBy is the order of the table.
type sortBy int

const (
	byDisk sortBy = iota // the most space first
	byNew                // the most made in the last day first
	byName               // by name
)

// periods are the moments the details show growth since, the latest first.
var periods = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour, 365 * 24 * time.Hour}

// day is the period of the table's NEW column, a place in periods.
const day = 1

// watchFor is how long each look of the now screen watches.
const watchFor = 3 * time.Second

// Messages the model gets from its commands.
type (
	// scannedMsg is a scan that ended.
	scannedMsg struct {
		r   *scan.Result
		err error
	}
	// diskMsg is the filesystem of the folder.
	diskMsg struct {
		d   mounts.Disk
		err error
	}
	// usageMsg is how full it was at a moment.
	usageMsg struct {
		at time.Time
		u  mounts.Usage
	}
	// watchedMsg is one look of the now screen, of the round it was asked in.
	watchedMsg struct {
		r     *now.Result
		err   error
		round int
	}
	// tickMsg moves the screen's clock.
	tickMsg time.Time
)

// sample is the used and free space of the disk at a moment.
type sample struct {
	at         time.Time
	used, free int64
}

// model is the screen's state.
type model struct {
	b   Backend
	ctx context.Context
	th  Theme
	// themeFixed keeps the theme the command line asked for.
	themeFixed    bool
	width, height int
	mode          mode
	// top is the folder given.
	top string
	// scanning is set while a scan runs, with its progress, its start and a
	// way to stop it.
	scanning bool
	progress *scan.Progress
	started  time.Time
	stop     context.CancelFunc
	res      *scan.Result
	err      error
	// at is when the scan started: the moments of growth count back from it.
	at time.Time
	// stack are the folders opened, from the top. sel and off are the selected
	// row and the first row shown of each.
	stack    []tree.ID
	sel, off map[tree.ID]int
	order    sortBy
	// disk is the filesystem, and samples how full it was lately.
	disk    mounts.Disk
	diskOK  bool
	samples []sample
	// watch is the last look of the now screen, round counts the looks, and
	// unwatch stops the one going.
	watch    *now.Result
	watchErr error
	round    int
	unwatch  context.CancelFunc
	// looks are what each look so far grew.
	looks []look
	// helpOff is the first line of the help shown.
	helpOff int
	// ticks turn the spinner.
	ticks int
}

// Options are how the screen starts.
type Options struct {
	// Theme is "dark", "light", or "" to ask the terminal.
	Theme string
}

// newModel is the screen before anything is read.
func newModel(ctx context.Context, b Backend, top string) model {
	return model{b: b, ctx: ctx, th: NewTheme(true), width: 120, height: 32, top: top,
		sel: map[tree.ID]int{}, off: map[tree.ID]int{}}
}

// Run opens the screen on a folder.
func Run(ctx context.Context, b Backend, top string, o Options) error {
	m := newModel(ctx, b, top)
	if o.Theme == "dark" || o.Theme == "light" {
		m.th, m.themeFixed = NewTheme(o.Theme == "dark"), true
	}
	_, err := tea.NewProgram(m).Run()
	return err
}

// Init asks the terminal for its background, finds the disk and scans.
func (m model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, m.findDisk(), m.startScan(), tick(true))
}

// moments are the times of periods back from a moment, the oldest first, as a
// scan takes them.
func moments(at time.Time) []int64 {
	list := make([]int64, len(periods))
	for i, p := range periods {
		list[len(periods)-1-i] = at.Add(-p).UnixNano()
	}
	return list
}

// sinceAt is the place in a tree's moments of periods[i].
func sinceAt(i int) int { return len(periods) - 1 - i }

// measure scans the folder in the background. The model keeps the progress
// and the way to stop it, so it is called on a model that is then kept.
func (m *model) measure() tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	p := &scan.Progress{}
	m.scanning, m.progress, m.stop, m.mode = true, p, cancel, modeScan
	m.at = m.b.Now()
	m.started = m.at
	b, top, since := m.b, m.top, moments(m.at)
	return func() tea.Msg {
		r, err := b.Scan(ctx, top, scan.Options{Since: since}, p)
		cancel()
		return scannedMsg{r, err}
	}
}

// startScan asks Update to measure: Init cannot keep what measure changes.
func (m model) startScan() tea.Cmd { return func() tea.Msg { return startMsg{} } }

// startMsg starts the first scan from Update, where the model can keep it.
type startMsg struct{}

// findDisk finds the filesystem of the folder.
func (m model) findDisk() tea.Cmd {
	b, top := m.b, m.top
	return func() tea.Msg {
		d, err := b.Disk(top)
		return diskMsg{d, err}
	}
}

// readUsage reads how full the disk is.
func (m model) readUsage() tea.Cmd {
	if !m.diskOK {
		return nil
	}
	b, d := m.b, m.disk
	return func() tea.Msg {
		u, err := b.Usage(d)
		if err != nil {
			return nil
		}
		return usageMsg{b.Now(), u}
	}
}

// look starts one look of the now screen.
func (m *model) look() tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	m.round++
	m.unwatch = cancel
	b, top, round := m.b, m.top, m.round
	return func() tea.Msg {
		r, err := b.Watch(ctx, top, now.Options{For: watchFor, Every: time.Second})
		cancel()
		return watchedMsg{r, err, round}
	}
}

// tick moves the clock: often while something moves, once a second else,
// which is how often the disk is read.
func tick(moving bool) tea.Cmd {
	d := time.Second
	if moving {
		d = 120 * time.Millisecond
	}
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Update handles one message.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		if !m.themeFixed {
			m.th = NewTheme(msg.IsDark())
		}
	case startMsg:
		return m, m.measure()
	case scannedMsg:
		m.scanning, m.res, m.err = false, msg.r, msg.err
		if m.mode == modeScan {
			m.mode = modeMain
		}
		// A new tree has new folders: the places in the old one mean nothing.
		m.stack, m.sel, m.off = []tree.ID{tree.Top}, map[tree.ID]int{}, map[tree.ID]int{}
	case diskMsg:
		m.disk, m.diskOK = msg.d, msg.err == nil
		return m, m.readUsage()
	case usageMsg:
		m.samples = append(m.samples, sample{msg.at, msg.u.Used, msg.u.Free})
		// Ten seconds back are enough for a rate, and keep it current.
		for len(m.samples) > 11 {
			m.samples = m.samples[1:]
		}
	case watchedMsg:
		if msg.round != m.round {
			return m, nil
		}
		m.watch, m.watchErr = msg.r, msg.err
		if msg.err == nil {
			m.looks = append(m.looks, look{at: m.b.Now(), grew: msg.r.After.Used - msg.r.Before.Used, took: msg.r.Took})
			m.looks = m.looks[max(len(m.looks)-mostLooks, 0):]
		}
		if m.mode == modeNow && msg.err == nil {
			return m, m.look()
		}
	case tickMsg:
		m.ticks++
		cmds := []tea.Cmd{tick(m.scanning)}
		// The disk is read once a second, on the slow ticks.
		if !m.scanning || m.ticks%8 == 0 {
			cmds = append(cmds, m.readUsage())
		}
		return m, tea.Batch(cmds...)
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

// key handles a key press.
func (m model) key(k string) (tea.Model, tea.Cmd) {
	if k == "ctrl+c" {
		m.end()
		return m, tea.Quit
	}
	switch m.mode {
	case modeScan:
		switch k {
		case "esc":
			// What was measured so far is shown.
			m.stop()
		case "q":
			m.end()
			return m, tea.Quit
		}
		return m, nil
	case modeNow, modeHelp:
		if m.mode == modeHelp {
			switch k {
			case "up", "k":
				m.helpScroll(-1)
			case "down", "j":
				m.helpScroll(1)
			case "pgup":
				m.helpScroll(-m.bodyHeight())
			case "pgdown", "space":
				m.helpScroll(m.bodyHeight())
			}
		}
		switch k {
		case "esc", "left", "backspace", "h", "n", "?":
			if m.unwatch != nil {
				m.unwatch()
			}
			m.round++
			m.mode = modeMain
		case "q":
			m.end()
			return m, tea.Quit
		}
		return m, nil
	}
	rows := m.rows()
	dir := m.dir()
	switch k {
	case "q":
		m.end()
		return m, tea.Quit
	case "up", "k":
		m.move(-1, len(rows))
	case "down", "j":
		m.move(1, len(rows))
	case "pgup":
		m.move(-m.tableRows(), len(rows))
	case "pgdown":
		m.move(m.tableRows(), len(rows))
	case "home", "g":
		m.move(-len(rows), len(rows))
	case "end", "G":
		m.move(len(rows), len(rows))
	case "right", "enter", "l":
		if r, ok := m.selected(); ok && !r.files && m.res != nil {
			m.stack = append(m.stack, r.id)
		}
	case "left", "backspace", "h":
		if len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
		}
	case "s":
		m.order = (m.order + 1) % 3
		m.sel[dir], m.off[dir] = 0, 0
	case "n":
		m.mode, m.watch, m.watchErr, m.looks = modeNow, nil, nil, nil
		return m, m.look()
	case "?":
		m.mode, m.helpOff = modeHelp, 0
	case "r":
		if !m.scanning {
			return m, m.measure()
		}
	}
	return m, nil
}

// end stops what runs.
func (m model) end() {
	if m.stop != nil {
		m.stop()
	}
	if m.unwatch != nil {
		m.unwatch()
	}
}

// dir is the folder open.
func (m model) dir() tree.ID {
	if len(m.stack) == 0 {
		return tree.Top
	}
	return m.stack[len(m.stack)-1]
}

// move moves the selection by n rows, and the rows shown with it.
func (m *model) move(n, count int) {
	dir := m.dir()
	sel := min(max(m.sel[dir]+n, 0), max(count-1, 0))
	m.sel[dir] = sel
	off, h := m.off[dir], m.tableRows()
	switch {
	case sel < off:
		off = sel
	case sel >= off+h:
		off = sel - h + 1
	}
	m.off[dir] = max(off, 0)
}

// row is one line of the table: a folder, or the files directly in the open
// folder.
type row struct {
	id    tree.ID
	files bool
	name  string
	sizes tree.Sizes
	// grew is its growth in each period.
	grew []tree.Growth
}

// rows are the open folder's folders, in the order asked for, and its files.
func (m model) rows() []row {
	if m.res == nil {
		return nil
	}
	t, dir := m.res.Tree, m.dir()
	first, n := t.Children(dir)
	list := make([]row, 0, n+1)
	var kids tree.Sizes
	kidGrew := make([]tree.Growth, len(periods))
	for i := range n {
		id := first + tree.ID(i)
		r := row{id: id, name: string(t.Name(id)), sizes: t.Sizes(id), grew: growth(t, id)}
		list = append(list, r)
		kids = add(kids, r.sizes)
		for j := range periods {
			kidGrew[j] = plus(kidGrew[j], r.grew[j])
		}
	}
	// The files directly in it are what the folder has beyond its folders,
	// itself left out.
	all := t.Sizes(dir)
	own := tree.Sizes{
		Disk:     all.Disk.Minus(kids.Disk),
		Apparent: all.Apparent.Minus(kids.Apparent),
		Inodes:   all.Inodes.Minus(kids.Inodes).Minus(ledger.Exactly(1)),
	}
	if least(own.Inodes) > 0 {
		g := growth(t, dir)
		for j := range periods {
			g[j] = tree.Growth{New: g[j].New.Minus(kidGrew[j].New), Written: g[j].Written.Minus(kidGrew[j].Written)}
		}
		list = append(list, row{id: dir, files: true, sizes: own, grew: g})
	}
	slices.SortFunc(list, func(a, b row) int {
		switch m.order {
		case byNew:
			if c := cmp.Compare(least(b.grew[day].New), least(a.grew[day].New)); c != 0 {
				return c
			}
		case byName:
			// The files have no name: they come after the folders.
			if a.files != b.files {
				if a.files {
					return 1
				}
				return -1
			}
			if c := bytes.Compare([]byte(a.name), []byte(b.name)); c != 0 {
				return c
			}
		}
		return cmp.Or(cmp.Compare(least(b.sizes.Disk), least(a.sizes.Disk)), cmp.Compare(a.name, b.name))
	})
	return list
}

// growth is a folder's growth since each of periods.
func growth(t *tree.Tree, id tree.ID) []tree.Growth {
	g := make([]tree.Growth, len(periods))
	for i := range periods {
		g[i] = t.Grew(id, sinceAt(i))
	}
	return g
}

// add adds the three sizes of the table.
func add(a, b tree.Sizes) tree.Sizes {
	return tree.Sizes{Disk: a.Disk.Plus(b.Disk), Apparent: a.Apparent.Plus(b.Apparent), Inodes: a.Inodes.Plus(b.Inodes)}
}

// plus adds two growths.
func plus(a, b tree.Growth) tree.Growth {
	return tree.Growth{New: a.New.Plus(b.New), Written: a.Written.Plus(b.Written)}
}

// selected is the selected row.
func (m model) selected() (row, bool) {
	rows := m.rows()
	if len(rows) == 0 {
		return row{}, false
	}
	return rows[min(m.sel[m.dir()], len(rows)-1)], true
}

// rate is how fast the disk filled in the last seconds, in bytes a second,
// and whether that is known.
func (m model) rate() (float64, bool) {
	if len(m.samples) < 3 {
		return 0, false
	}
	a, b := m.samples[0], m.samples[len(m.samples)-1]
	secs := b.at.Sub(a.at).Seconds()
	if secs < 2 {
		return 0, false
	}
	return float64(b.used-a.used) / secs, true
}
