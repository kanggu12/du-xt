// Package tui is duxt's screen: the folders of a disk, the largest first, with
// what each grew lately, how fast the disk fills, and what grows it now.
package tui

import (
	"bytes"
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/report"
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
		// scan is its number.
		scan int
	}
	// diskMsg is the filesystem of the folder.
	diskMsg struct {
		d   mounts.Disk
		err error
	}
	// usageMsg is how full it was at a moment.
	usageMsg struct {
		at  time.Time
		u   mounts.Usage
		err error
	}
	// watchedMsg is one look of the now screen, of the round it was asked in.
	watchedMsg struct {
		r     *now.Result
		err   error
		round int
	}
	// filesMsg is the largest files right in a folder of a scan.
	filesMsg struct {
		res  *scan.Result
		dir  tree.ID
		list []scan.LargestFile
		err  error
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
	// top is the folder given, and shown the path that people see for it: a
	// screen left open an hour ago says little with a ".".
	top, shown string
	// scanning is set while a scan runs, with its progress, its start and a
	// way to stop it.
	scanning bool
	progress *scan.Progress
	started  time.Time
	stop     context.CancelFunc
	res      *scan.Result
	err      error
	// scans counts them. A scan that was given up has an older number, and what
	// it found is left.
	scans int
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
	// reading is set while a read of the disk's space is out: a filesystem
	// that stops answering then holds one goroutine, not one a second.
	reading bool
	// cache keeps the rows of each folder in each order for one tree: the
	// table, the pane and every key ask for them, and a folder can have a
	// hundred thousand.
	cache *rowCache
	// helpOff is the first line of the help shown, and helpFrom the screen that
	// it was opened from.
	helpOff  int
	helpFrom mode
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
	shown := top
	if abs, err := filepath.Abs(top); err == nil {
		shown = abs
	}
	return model{b: b, ctx: ctx, th: NewTheme(true), width: 120, height: 32, top: top, shown: shown,
		sel: map[tree.ID]int{}, off: map[tree.ID]int{}, cache: &rowCache{}}
}

// Run opens the screen on a folder. complete says whether the last scan it
// showed measured all of the folder, as the exit code of a command does.
func Run(ctx context.Context, b Backend, top string, o Options) (complete bool, err error) {
	m := newModel(ctx, b, top)
	if o.Theme == "dark" || o.Theme == "light" {
		m.th, m.themeFixed = NewTheme(o.Theme == "dark"), true
	}
	end, err := tea.NewProgram(m).Run()
	if err != nil {
		return false, err
	}
	// A scan that failed, or never ended, measured nothing whole.
	last, ok := end.(model)
	return ok && last.err == nil && last.res != nil && report.Complete(last.res), nil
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
	m.started = m.b.Now()
	m.scans++
	// The moments of growth count back from the start of the scan.
	b, top, since, n := m.b, m.top, moments(m.started), m.scans
	return func() tea.Msg {
		r, err := b.Scan(ctx, top, scan.Options{Since: since}, p)
		cancel()
		return scannedMsg{r, err, n}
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

// readUsage reads how full the disk is, unless a read is still out. It is
// called on a model that is then kept, which knows the read is out.
func (m *model) readUsage() tea.Cmd {
	if !m.diskOK || m.reading {
		return nil
	}
	m.reading = true
	b, d := m.b, m.disk
	return func() tea.Msg {
		u, err := b.Usage(d)
		// A failed read comes back too, so the next can start.
		return usageMsg{b.Now(), u, err}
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

// Update takes a message. After it the files of a row that was selected by it are asked for.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	m = next.(model)
	return m, tea.Batch(cmd, m.askFiles())
}

// askFiles asks for the largest files right in the open folder, once, when their row is
// selected.
func (m model) askFiles() tea.Cmd {
	if m.mode != modeMain || m.res == nil || m.cache == nil {
		return nil
	}
	r, ok := m.selected()
	if !ok || !r.files {
		return nil
	}
	if _, asked := m.cache.files[r.id]; asked {
		return nil
	}
	m.cache.files[r.id] = nil
	b, ctx, res := m.b, m.ctx, m.res
	path := scan.Join(m.res.Path, strings.Join(m.openNames(), "/"))
	return func() tea.Msg {
		list, err := b.Files(ctx, path, mostGrown)
		return filesMsg{res, r.id, list, err}
	}
}

// update is Update without the files.
func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		if !m.themeFixed {
			m.th = NewTheme(msg.IsDark())
		}
	case startMsg:
		// The command changes m, so it is made before m is returned.
		cmd := m.measure()
		return m, cmd
	case scannedMsg:
		if msg.scan != m.scans {
			return m, nil
		}
		open, selected := m.way()
		m.scanning, m.res, m.err = false, msg.r, msg.err
		if m.mode == modeScan {
			m.mode = modeMain
		}
		// A new tree has new folders: the places in the old one mean nothing,
		// and the names still do.
		m.stack, m.sel, m.off = []tree.ID{tree.Top}, map[tree.ID]int{}, map[tree.ID]int{}
		m.follow(open, selected)
	case diskMsg:
		m.disk, m.diskOK = msg.d, msg.err == nil
		// The command changes m, so it is made before m is returned.
		cmd := m.readUsage()
		return m, cmd
	case usageMsg:
		m.reading = false
		if msg.err != nil {
			return m, nil
		}
		m.samples = append(m.samples, sample{msg.at, msg.u.Used, msg.u.Free})
		// The last ten seconds are the rate, and a minute says whether it lasts.
		for len(m.samples) > 61 {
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
			// The command changes m, so it is made before m is returned.
			cmd := m.look()
			return m, cmd
		}
	case filesMsg:
		if msg.res == m.res {
			m.cache.files[msg.dir] = &msg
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
			// What was measured so far is shown. A key typed ahead can come
			// before the scan has started, with nothing to stop yet.
			if m.stop != nil {
				m.stop()
			}
			// A scan again is given up, and the one before it stays whole.
			if m.res != nil {
				m.scans++
				m.scanning, m.mode = false, modeMain
			}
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
		case "r":
			// After a look that failed there is no next one by itself.
			if m.mode == modeNow && m.watchErr != nil {
				m.watchErr = nil
				cmd := m.look()
				return m, cmd
			}
		case "?":
			if m.mode == modeNow {
				// The looks go on when the help is closed.
				m.endLook()
				m.mode, m.helpFrom, m.helpOff = modeHelp, modeNow, 0
				return m, nil
			}
			return m.leave()
		case "esc", "left", "backspace", "h", "n":
			return m.leave()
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
		// Nothing is sorted on a screen with an error.
		if m.res == nil {
			return m, nil
		}
		m.order = (m.order + 1) % 3
		m.sel[dir], m.off[dir] = 0, 0
		// Each folder above keeps the one opened from it selected, wherever
		// the new order puts it.
		for i, id := range m.stack[:len(m.stack)-1] {
			for j, r := range m.rowsOf(id) {
				if !r.files && r.id == m.stack[i+1] {
					m.sel[id] = j
				}
			}
		}
	case "n":
		m.mode, m.watch, m.watchErr, m.looks = modeNow, nil, nil, nil
		// The command changes m, so it is made before m is returned.
		cmd := m.look()
		return m, cmd
	case "?":
		m.mode, m.helpFrom, m.helpOff = modeHelp, modeMain, 0
	case "r":
		if !m.scanning {
			// The command changes m, so it is made before m is returned.
			cmd := m.measure()
			return m, cmd
		}
	}
	return m, nil
}

// endLook stops the look that is going. What it finds is of an older round then.
func (m *model) endLook() {
	if m.unwatch != nil {
		m.unwatch()
	}
	m.round++
}

// leave closes the now screen or the help, and goes back to where that was opened.
func (m model) leave() (tea.Model, tea.Cmd) {
	m.endLook()
	if m.mode == modeHelp && m.helpFrom == modeNow {
		m.mode = modeNow
		// The command changes m, so it is made before m is returned.
		cmd := m.look()
		return m, cmd
	}
	m.mode = modeMain
	return m, nil
}

// way is the names of the folders open, from the top, and of the selected one, or "".
func (m model) way() (open []string, selected string) {
	if m.res == nil || len(m.stack) == 0 {
		return nil, ""
	}
	for _, id := range m.stack[1:] {
		open = append(open, string(m.res.Tree.Name(id)))
	}
	if r, ok := m.selected(); ok && !r.files {
		selected = r.name
	}
	return open, selected
}

// follow opens the folders of a way again in a new tree, as far as they are still there,
// and selects the one that was selected.
func (m *model) follow(open []string, selected string) {
	// find selects a folder by its name in the one that is open.
	find := func(name string) (row, bool) {
		rows := m.rows()
		at := slices.IndexFunc(rows, func(r row) bool { return !r.files && r.name == name })
		if at < 0 {
			return row{}, false
		}
		m.sel[m.dir()] = at
		return rows[at], true
	}
	for _, name := range open {
		r, ok := find(name)
		if !ok {
			return
		}
		m.stack = append(m.stack, r.id)
	}
	find(selected)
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

// rowCache is the rows of the folders of one scan, by folder and order.
type rowCache struct {
	res  *scan.Result
	rows map[rowsKey][]row
	// grown are the folders that grew in each, and inside the largest ones.
	grown  map[tree.ID][]grownRow
	inside map[tree.ID][]tree.ID
	// files are the largest files right in a folder, which the scan only adds up.
	// They are asked for when their row is selected, and nil until they are there.
	files map[tree.ID]*filesMsg
}

// rowsKey is one folder in one order.
type rowsKey struct {
	dir   tree.ID
	order sortBy
}

// rows are the open folder's folders, in the order asked for, and its files.
func (m model) rows() []row { return m.rowsOf(m.dir()) }

// rowsOf are a folder's rows, from the cache when it has them: a tree does
// not change after its scan, so they only change with the order.
func (m model) rowsOf(dir tree.ID) []row {
	if m.res == nil {
		return nil
	}
	c := m.cache
	if c == nil {
		return m.sorted(dir)
	}
	// Another scan has other folders under the same IDs.
	if c.res != m.res {
		*c = rowCache{m.res, map[rowsKey][]row{}, map[tree.ID][]grownRow{}, map[tree.ID][]tree.ID{}, map[tree.ID]*filesMsg{}}
	}
	k := rowsKey{dir, m.order}
	if r, ok := c.rows[k]; ok {
		return r
	}
	r := m.sorted(dir)
	c.rows[k] = r
	return r
}

// sorted works out a folder's rows in the order asked for.
func (m model) sorted(dir tree.ID) []row {
	t := m.res.Tree
	first, n := t.Children(dir)
	list := make([]row, 0, n+1)
	for i := range n {
		id := first + tree.ID(i)
		list = append(list, row{id: id, name: string(t.Name(id)), sizes: t.Sizes(id), grew: growth(t, id)})
	}
	// The files right in it are one row, when it has any.
	if own := t.Files(dir); least(own.Inodes) > 0 {
		g := make([]tree.Growth, len(periods))
		for i := range periods {
			g[i] = t.FilesGrew(dir, sinceAt(i))
		}
		list = append(list, row{id: dir, files: true, sizes: own, grew: g})
	}
	slices.SortFunc(list, func(a, b row) int {
		switch m.order {
		case byNew:
			// Then what was written to: with nothing new it is all there is.
			if c := cmp.Or(
				cmp.Compare(least(b.grew[day].New), least(a.grew[day].New)),
				cmp.Compare(least(b.grew[day].Written), least(a.grew[day].Written)),
			); c != 0 {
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

// selected is the selected row.
func (m model) selected() (row, bool) {
	rows := m.rows()
	if len(rows) == 0 {
		return row{}, false
	}
	return rows[min(m.sel[m.dir()], len(rows)-1)], true
}

// rate is how fast the disk filled in the last ten seconds, in bytes a second, and
// whether that is known.
func (m model) rate() (float64, bool) { return m.rateOver(10 * time.Second) }

// rateOver is how fast it filled in a time up to now, or since the screen was opened.
func (m model) rateOver(back time.Duration) (float64, bool) {
	if len(m.samples) < 3 {
		return 0, false
	}
	b := m.samples[len(m.samples)-1]
	a := b
	for i := len(m.samples) - 1; i >= 0 && b.at.Sub(a.at) < back; i-- {
		a = m.samples[i]
	}
	secs := b.at.Sub(a.at).Seconds()
	if secs < 2 {
		return 0, false
	}
	return float64(b.used-a.used) / secs, true
}
