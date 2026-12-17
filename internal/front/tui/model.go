// Package tui is duxt's screen: the folders of a disk, the largest first, with
// what each grew lately, how fast the disk fills, and what grows it now.
package tui

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// mode is what the screen shows.
type mode int

const (
	modeScan    mode = iota // measuring the folder
	modeMain                // its folders
	modeNow                 // what grows the disk now
	modeHelp                // the keys and their commands
	modeReview              // what is marked, before it is deleted
	modeDelete              // deleting it
	modeDeleted             // how that went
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
	// themeFixed keeps the theme the command line asked for, and profile is how many colors
	// the terminal has.
	themeFixed    bool
	profile       colorprofile.Profile
	width, height int
	mode          mode
	// top is the folder given, and shown the path that people see for it: a
	// screen left open an hour ago says little with a ".".
	top, shown string
	// scanning is set while a scan runs, with its progress, its start and a
	// way to stop it. started is the start of the one that is shown.
	scanning bool
	progress *scan.Progress
	began    time.Time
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
	sel, off map[place]int
	order    sortBy
	// inFiles is set when the files right in the last of them are open, one in each row. again
	// is the file to select when their list is there, after another scan.
	inFiles bool
	again   string
	// readOnly takes the keys away that delete. marks are the entries to be deleted, del
	// is the review of them and what came of it, and gone what was deleted since the scan.
	readOnly bool
	marks    []mark
	del      deletion
	gone     []string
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
	// left is told when the screen ends while it is suspended.
	left chan bool
}

// whole reports whether the last scan measured all of the folder. One that failed, or never
// ended, measured nothing whole.
func (m model) whole() bool { return m.err == nil && m.res != nil && report.Complete(m.res) }

// Options are how the screen starts.
type Options struct {
	// Theme is "dark", "light", or "" to ask the terminal.
	Theme string
	// ReadOnly is a screen that deletes nothing.
	ReadOnly bool
}

// newModel is the screen before anything is read.
func newModel(ctx context.Context, b Backend, top string) model {
	shown := top
	if abs, err := mounts.Absolute(top); err == nil {
		shown = abs
	}
	return model{b: b, ctx: ctx, th: NewTheme(true), width: 120, height: 32, top: top, shown: shown,
		sel: map[place]int{}, off: map[place]int{}, cache: &rowCache{}}
}

// Run opens the screen on a folder. complete says whether the last scan it
// showed measured all of the folder, as the exit code of a command does.
func Run(ctx context.Context, b Backend, top string, o Options) (complete bool, err error) {
	m := newModel(ctx, b, top)
	m.readOnly, m.left = o.ReadOnly, make(chan bool, 1)
	if o.Theme == "dark" || o.Theme == "light" {
		m.th, m.themeFixed = NewTheme(o.Theme == "dark"), true
	}
	p := tea.NewProgram(m)
	// A terminal that is closed ends the screen in order, also where its signal was to be
	// ignored: nobody would see the screen again.
	closed, ended := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(closed, syscall.SIGHUP)
	go func() {
		select {
		case <-closed:
			p.Quit()
		case <-ended:
		}
	}()
	var end tea.Model
	done := make(chan struct{})
	go func() {
		defer close(done)
		end, err = p.Run()
	}()
	select {
	case <-done:
	case complete = <-m.left:
		// The terminal is as it was already, and the shell's.
		return complete, nil
	}
	signal.Stop(closed)
	close(ended)
	last, ok := end.(model)
	// Asked to end by a signal, it ends as with q.
	if errors.Is(err, tea.ErrInterrupted) {
		err = nil
	}
	// Nobody saw how far it was.
	if cut := last.cut(); ok && cut != nil {
		return false, cut
	}
	if err != nil {
		return false, err
	}
	return ok && last.whole(), nil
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
// and the way to stop it, so it is called on a model that is then kept. A quiet
// scan leaves the table of the one before it on the screen.
func (m *model) measure(quiet bool) tea.Cmd {
	// What one that still runs finds is not waited for.
	if m.scanning {
		m.stop()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	p := &scan.Progress{}
	m.scanning, m.progress, m.stop = true, p, cancel
	if !quiet {
		m.mode = modeScan
	}
	m.began = m.b.Now()
	m.scans++
	// The moments of growth count back from the start of the scan.
	b, top, since, n := m.b, m.top, moments(m.began), m.scans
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
// selected or they are open.
func (m model) askFiles() tea.Cmd {
	if m.mode != modeMain || m.res == nil || m.cache == nil {
		return nil
	}
	// This makes the cache of a new scan.
	r, ok := m.selected()
	if !m.inFiles && (!ok || !r.files) {
		return nil
	}
	dir := m.dir()
	if _, asked := m.cache.files[dir]; asked {
		return nil
	}
	m.cache.files[dir] = nil
	b, ctx, res, path := m.b, m.ctx, m.res, m.folderPath(dir)
	return func() tea.Msg {
		list, err := b.Files(ctx, path, mostFiles)
		return filesMsg{res, dir, list, err}
	}
}

// mostFiles is how many files of a folder are listed by name.
const mostFiles = 1000

// update is Update without the files.
func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		// The word is for a list that is on the screen.
		if m.tooSmall() {
			m.del.typed = ""
		}
	case tea.BackgroundColorMsg:
		if !m.themeFixed {
			m.th = NewTheme(msg.IsDark()).In(m.profile)
		}
	case tea.ColorProfileMsg:
		m.profile = msg.Profile
		m.th = NewTheme(m.th.Dark).In(m.profile)
	case startMsg:
		// The command changes m, so it is made before m is returned.
		cmd := m.measure(false)
		return m, cmd
	case plannedMsg:
		return m.planned(msg), nil
	case deletedMsg:
		return m.deleted(msg), nil
	case scannedMsg:
		if msg.scan != m.scans {
			return m, nil
		}
		open, last := m.way()
		inFiles, file := m.inFiles, m.sel[place{m.dir(), true}]
		m.scanning, m.res, m.err, m.started = false, msg.r, msg.err, m.began
		// What was deleted is not in it any more.
		m.gone = nil
		if m.mode == modeScan {
			m.mode = modeMain
		}
		// A new tree has new folders: the places in the old one mean nothing,
		// and the names still do.
		m.stack, m.sel, m.off, m.inFiles = []tree.ID{tree.Top}, map[place]int{}, map[place]int{}, false
		m.follow(open, last)
		if inFiles && len(m.stack) == len(open)+1 {
			// The files are read again after this. Then the same one is selected, or the row
			// that it was in when it is gone.
			m.openFiles()
			m.sel[m.at()], m.again = file, last.name
		}
		m.refreshMarks()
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
			delete(m.cache.listed, msg.dir)
			if m.inFiles && msg.dir == m.dir() {
				rows := m.rows()
				if i := slices.IndexFunc(rows, func(r row) bool { return r.name == m.again }); i >= 0 {
					m.sel[m.at()] = i
				}
				m.again = ""
				m.move(0, len(rows))
			}
		}
	case tickMsg:
		m.ticks++
		cmds := []tea.Cmd{tick(m.spinning())}
		// The disk is read once a second, on the slow ticks.
		if !m.spinning() || m.ticks%8 == 0 {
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
	// A deletion is stopped first, and what was deleted is told. The second time it ends at
	// once, as a disk may not answer.
	if k == "ctrl+c" && (m.mode != modeDelete || m.del.stopping) {
		m.end()
		return m, tea.Quit
	}
	// The shell has the terminal until fg. A deletion goes on where it is seen.
	if k == "ctrl+z" && m.mode != modeDelete && resumable() {
		// The word was for what is there now, and not for whenever it is seen again.
		m.del.typed = ""
		return m, m.suspend()
	}
	// Nobody sees what a key would do on a screen that is too small to show it.
	if m.tooSmall() && k != "q" && k != "esc" && k != "ctrl+c" {
		return m, nil
	}
	switch m.mode {
	case modeReview:
		return m.reviewKey(k)
	case modeDelete:
		return m.deleteKey(k)
	case modeDeleted:
		return m.deletedKey(k)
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
			case "home", "g":
				m.helpOff = 0
			case "end", "G":
				m.helpScroll(len(m.helpLines()))
			// From the folders, n is the screen it is there.
			case "n":
				if m.helpFrom != modeNow {
					m.mode = modeMain
					return m.key(k)
				}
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
		if r, ok := m.selected(); ok && r.files {
			m.openFiles()
		} else if ok && !r.file {
			m.stack = append(m.stack, r.id)
		}
	case "left", "backspace", "h":
		if m.inFiles {
			m.inFiles = false
		} else if len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
		}
	case "d":
		m.toggle()
	case "c":
		// The folder can be gone since the marks were made.
		if len(m.marks) > 0 && !m.readOnly && m.res != nil {
			// The command changes m, so it is made before m is returned.
			cmd := m.review()
			return m, cmd
		}
	case "s":
		// Nothing is sorted on a screen with an error.
		if m.res == nil {
			return m, nil
		}
		m.order = (m.order + 1) % 3
		// The rows that were selected are others now, in every folder.
		clear(m.sel)
		clear(m.off)
		// Each folder above keeps the one opened from it selected, wherever
		// the new order puts it, and the open one the row of its files.
		if m.inFiles {
			m.openFiles()
		}
		for i, id := range m.stack[:len(m.stack)-1] {
			for j, r := range m.rowsOf(id) {
				if !r.files && r.id == m.stack[i+1] {
					m.sel[place{id, false}] = j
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
			cmd := m.measure(false)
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

// way is the names of the folders open, from the top, and the selected row.
func (m model) way() (open []string, last row) {
	if m.res == nil || len(m.stack) == 0 {
		return nil, row{}
	}
	for _, id := range m.stack[1:] {
		open = append(open, string(m.res.Tree.Name(id)))
	}
	last, _ = m.selected()
	return open, last
}

// follow opens the folders of a way again in a new tree, as far as they are still there,
// and selects the row that was selected.
func (m *model) follow(open []string, last row) {
	// find selects a folder by its name in the one that is open.
	find := func(name string) (row, bool) {
		rows := m.rows()
		at := slices.IndexFunc(rows, func(r row) bool { return !r.files && r.name == name })
		if at < 0 {
			return row{}, false
		}
		m.sel[m.at()] = at
		return rows[at], true
	}
	for _, name := range open {
		r, ok := find(name)
		if !ok {
			return
		}
		m.stack = append(m.stack, r.id)
	}
	switch i := m.filesRow(); {
	case last.files && i >= 0:
		m.sel[m.at()] = i
	case !last.files && !last.file:
		find(last.name)
	}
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

// place is a table: the folders in a folder, or the files right in it.
type place struct {
	dir   tree.ID
	files bool
}

// at is the table open.
func (m model) at() place { return place{m.dir(), m.inFiles} }

// openFiles opens the files right in the open folder, and selects their row in it, for the
// way back.
func (m *model) openFiles() {
	if i := m.filesRow(); i >= 0 {
		m.sel[place{m.dir(), false}], m.inFiles = i, true
	}
}

// filesRow is where the row of the files is in the open folder, or -1.
func (m model) filesRow() int {
	return slices.IndexFunc(m.rowsOf(m.dir()), func(r row) bool { return r.files })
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
	at := m.at()
	sel := min(max(m.sel[at]+n, 0), max(count-1, 0))
	m.sel[at] = sel
	off, h := m.off[at], m.tableRows()
	switch {
	case sel < off:
		off = sel
	case sel >= off+h:
		off = sel - h + 1
	}
	m.off[at] = max(off, 0)
}

// row is one line of the table: a folder, or the files directly in the open
// folder. Where those are open, it is one of them, and id the folder that has it.
type row struct {
	id    tree.ID
	files bool
	file  bool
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
	// listed are the rows of those files, in one order.
	listed map[tree.ID]listing
}

// listing is the rows of the files of a folder.
type listing struct {
	order sortBy
	rows  []row
}

// rowsKey is one folder in one order.
type rowsKey struct {
	dir   tree.ID
	order sortBy
}

// rows are the open folder's folders, in the order asked for, and its files as one row, or
// those files where they are open.
func (m model) rows() []row {
	if m.inFiles {
		return m.fileRows(m.dir())
	}
	return m.rowsOf(m.dir())
}

// fileRows are the files right in a folder, or none until they were read.
func (m model) fileRows(dir tree.ID) []row {
	if m.res == nil || m.cache == nil {
		return nil
	}
	// Another scan has other folders under the same IDs.
	m.rowsOf(dir)
	got := m.cache.files[dir]
	if got == nil {
		return nil
	}
	if l, ok := m.cache.listed[dir]; ok && l.order == m.order {
		return l.rows
	}
	list := make([]row, 0, len(got.list))
	at := m.folderPath(dir)
	for _, f := range got.list {
		if len(m.gone) > 0 && m.isGone(scan.Join(at, f.Name)) {
			continue
		}
		r := row{id: dir, file: true, name: f.Name, grew: make([]tree.Growth, len(periods))}
		r.sizes = tree.Sizes{Disk: ledger.Exactly(f.Disk), Apparent: ledger.Exactly(f.Length), Freed: ledger.Exactly(f.Disk), Inodes: ledger.Exactly(1)}
		// Its length without blocks, as the scan counts it.
		if m.res.Tree.CountsHoles() {
			r.sizes.Holes = ledger.Exactly(max(f.Length-f.Disk, 0))
		}
		// With another name somewhere the space stays.
		if f.Links > 1 {
			r.sizes.Freed = ledger.Exactly(0)
		}
		for i, p := range periods {
			since := m.started.Add(-p)
			switch {
			case f.Born.After(since):
				r.grew[i].New = ledger.Exactly(f.Disk)
			case f.Written.After(since):
				r.grew[i].Written = ledger.Exactly(f.Disk)
			}
		}
		list = append(list, r)
	}
	m.inOrder(list)
	m.cache.listed[dir] = listing{m.order, list}
	return list
}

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
		*c = rowCache{m.res, map[rowsKey][]row{}, map[tree.ID][]grownRow{}, map[tree.ID][]tree.ID{}, map[tree.ID]*filesMsg{}, map[tree.ID]listing{}}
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
	at := ""
	if len(m.gone) > 0 {
		at = m.folderPath(dir)
	}
	for i := range n {
		id := first + tree.ID(i)
		// Deleted since the scan.
		if at != "" && m.isGone(scan.Join(at, string(t.Name(id)))) {
			continue
		}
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
	m.inOrder(list)
	return list
}

// inOrder sorts rows in the order asked for.
func (m model) inOrder(list []row) {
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
	return rows[min(m.sel[m.at()], len(rows)-1)], true
}

// rate is how fast the disk filled in the last ten seconds, in bytes a second, and
// whether that is known.
func (m model) rate() (float64, bool) { return m.rateOver(10 * time.Second) }

// steady is the lowest rate in the thirds of the last ten seconds. What was written once is in
// one of them, or on the edge of two, so that it is 0 then.
func (m model) steady() float64 {
	last := m.samples[max(len(m.samples)-11, 0):]
	n := len(last) - 1
	if n < 3 {
		return 0
	}
	var rates [3]float64
	for i := range rates {
		a, b := last[n*i/3], last[n*(i+1)/3]
		if secs := b.at.Sub(a.at).Seconds(); secs > 0 {
			rates[i] = float64(b.used-a.used) / secs
		}
	}
	return max(slices.Min(rates[:]), 0)
}

// grewBefore reports whether the disk filled in the minute before the last ten seconds as well.
func (m model) grewBefore() bool {
	last := m.samples[len(m.samples)-1].at
	from, to := m.samples[0], m.samples[0]
	for _, s := range m.samples {
		switch ago := last.Sub(s.at); {
		case ago >= time.Minute:
			from, to = s, s
		case ago >= 10*time.Second:
			to = s
		}
	}
	return to.used > from.used
}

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
