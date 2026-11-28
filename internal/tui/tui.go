// Package tui is flagferry's interactive view: a grid of flags × environments
// with the differences of the selected cell underneath, and promotion with
// preview, backup and verification.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	fm "github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/promote"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// Options configure the interactive view.
type Options struct {
	// Open connects and loads the project's catalog; the view loads flags.
	Open      func(ctx context.Context) (*workspace.Workspace, error)
	BackupDir string
}

// Run starts the interactive view and blocks until the user quits.
func Run(ctx context.Context, opts Options) error {
	b := &bridge{}
	m := newModel(ctx, opts, b)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(ctx))
	b.send = p.Send
	final, err := p.Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return err
	}
	if fm, ok := final.(model); ok && fm.fatal != nil {
		return fm.fatal
	}
	return nil
}

// bridge lets background work report progress to the running program.
type bridge struct{ send func(tea.Msg) }

type mode int

const (
	modeLoading mode = iota
	modeGrid
	modeConfirm
	modeApplying
	modeHelp
	modeEdit
)

type (
	loadedMsg   struct{ w *workspace.Workspace }
	progressMsg struct{ done, total int }
	errMsg      struct{ err error }
	appliedMsg  struct {
		results []promote.Result
		backup  string
		target  flagsmith.Environment
		err     error
	}
)

type model struct {
	ctx    context.Context
	opts   Options
	bridge *bridge

	w        *workspace.Workspace
	envs     []flagsmith.Environment
	src, dst int // source column, target column
	row      int // cursor in the visible feature list
	offset   int // first visible row
	marked   map[string]bool
	drifted  bool // show only drifted flags

	mode         mode
	plans        []*promote.Plan
	planScroll   int
	confirmTitle string // question in the confirmation box
	doneMsg      string // success message for a single-flag edit; empty for promotions
	input        textinput.Model

	status    string
	statusBad bool

	width, height int
	spin          spinner.Model
	done, total   int
	fatal         error
}

func newModel(ctx context.Context, opts Options, b *bridge) model {
	return model{
		ctx:    ctx,
		opts:   opts,
		bridge: b,
		marked: map[string]bool{},
		mode:   modeLoading,
		spin:   spinner.New(spinner.WithSpinner(spinner.Dot)),
		width:  100,
		height: 30,
	}
}

func (m model) Init() tea.Cmd { return tea.Batch(m.spin.Tick, m.load()) }

// load opens the workspace and fetches every flag, reporting progress.
func (m model) load() tea.Cmd {
	ctx, open, b := m.ctx, m.opts.Open, m.bridge
	return func() tea.Msg {
		w, err := open(ctx)
		if err != nil {
			return errMsg{err}
		}
		err = w.LoadFlags(ctx, func(done, total int) {
			if b.send != nil {
				b.send(progressMsg{done, total})
			}
		})
		if err != nil {
			return errMsg{err}
		}
		return loadedMsg{w}
	}
}

// ---------------------------------------------------------------------------
// Derived state
// ---------------------------------------------------------------------------

func (m model) srcEnv() flagsmith.Environment { return m.envs[m.src] }
func (m model) dstEnv() flagsmith.Environment { return m.envs[m.dst] }

// changes needed in env to match the source, for a feature.
func (m model) changes(env flagsmith.Environment, feature string) []diff.Change {
	return diff.Compare(m.w.Flag(env, feature), m.w.Flag(m.srcEnv(), feature))
}

// driftedAnywhere reports whether any environment differs from the source.
func (m model) driftedAnywhere(feature string) bool {
	for i, e := range m.envs {
		if i != m.src && len(m.changes(e, feature)) > 0 {
			return true
		}
	}
	return false
}

// features is the list of rows currently shown.
func (m model) features() []string {
	if m.w == nil {
		return nil
	}
	all := m.w.FeatureNames()
	if !m.drifted {
		return all
	}
	var out []string
	for _, f := range all {
		if m.driftedAnywhere(f) {
			out = append(out, f)
		}
	}
	return out
}

func (m model) current() (string, bool) {
	fs := m.features()
	if m.row < 0 || m.row >= len(fs) {
		return "", false
	}
	return fs[m.row], true
}

func (m model) driftCount() int {
	n := 0
	for _, f := range m.w.FeatureNames() {
		if m.driftedAnywhere(f) {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 && msg.Height > 0 { // some pseudo-terminals report 0×0
			m.width, m.height = msg.Width, msg.Height
		}
		return m.clamp(), nil

	case spinner.TickMsg:
		if m.mode != modeLoading && m.mode != modeApplying {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case progressMsg:
		m.done, m.total = msg.done, msg.total
		return m, nil

	case errMsg:
		if m.w == nil { // nothing to show: exit with the error
			m.fatal = msg.err
			return m, tea.Quit
		}
		m.mode = modeGrid
		m.setStatus(msg.err.Error(), true)
		return m, nil

	case loadedMsg:
		return m.loaded(msg.w), nil

	case appliedMsg:
		return m.applied(msg), nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case modeGrid:
			return m.gridKey(msg)
		case modeConfirm:
			return m.confirmKey(msg)
		case modeEdit:
			return m.editKey(msg)
		case modeHelp:
			m.mode = modeGrid
			return m, nil
		case modeLoading:
			if msg.String() == "q" {
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

func (m model) loaded(w *workspace.Workspace) model {
	prevSrc, prevDst := "", ""
	if m.w != nil {
		prevSrc, prevDst = m.srcEnv().APIKey, m.dstEnv().APIKey
	}
	m.w, m.envs, m.mode = w, w.Envs, modeGrid
	m.src, m.dst = 0, min(1, len(m.envs)-1)
	for i, e := range m.envs { // keep the user's columns across reloads
		if e.APIKey == prevSrc {
			m.src = i
		}
		if e.APIKey == prevDst {
			m.dst = i
		}
	}
	if len(m.envs) < 2 {
		m.setStatus("This project has a single environment — nothing to compare.", true)
	} else if m.status == "" {
		m.setStatus(fmt.Sprintf("Loaded %d flags × %d environments. Press ? for help.", len(w.FeatureNames()), len(m.envs)), false)
	}
	return m.clamp()
}

func (m model) gridKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.features())
	switch k.String() {
	case "q", "esc":
		return m, tea.Quit
	case "?":
		m.mode = modeHelp
	case "up", "k":
		m.row--
	case "down", "j":
		m.row++
	case "pgup":
		m.row -= m.gridRows()
	case "pgdown":
		m.row += m.gridRows()
	case "home", "g":
		m.row = 0
	case "end", "G":
		m.row = n - 1
	case "left", "h":
		m.dst = m.stepColumn(-1)
	case "right", "l", "tab":
		m.dst = m.stepColumn(+1)
	case "s":
		if len(m.envs) > 1 {
			m.src = m.dst
			m.dst = m.stepColumn(+1)
			m.marked = map[string]bool{}
			m.setStatus("Source is now "+m.srcEnv().Name+". Cells show what differs from it.", false)
		}
	case " ", "space", "m":
		if f, ok := m.current(); ok {
			m.marked[f] = !m.marked[f]
			if !m.marked[f] {
				delete(m.marked, f)
			}
			m.row++
		}
	case "a":
		m = m.markDrifted()
	case "f":
		m.drifted = !m.drifted
		m.row = 0
	case "r":
		m.mode, m.done, m.total = modeLoading, 0, 0
		m.setStatus("Reloading…", false)
		return m, tea.Batch(m.spin.Tick, m.load())
	case "p", "enter":
		return m.openConfirm(), nil
	case "t":
		return m.openToggle(), nil
	case "e":
		return m.openEdit(), nil
	}
	return m.clamp(), nil
}

// stepColumn moves the target column, skipping the source column.
func (m model) stepColumn(dir int) int {
	n := len(m.envs)
	if n < 2 {
		return m.dst
	}
	next := m.dst
	for {
		next = (next + dir + n) % n
		if next != m.src {
			return next
		}
	}
}

func (m model) markDrifted() model {
	var drifted []string
	for _, f := range m.w.FeatureNames() {
		if len(m.changes(m.dstEnv(), f)) > 0 {
			drifted = append(drifted, f)
		}
	}
	allMarked := len(drifted) > 0
	for _, f := range drifted {
		allMarked = allMarked && m.marked[f]
	}
	m.marked = map[string]bool{}
	if !allMarked {
		for _, f := range drifted {
			m.marked[f] = true
		}
		m.setStatus(fmt.Sprintf("Marked %d flags that differ in %s. Press p to promote them.", len(drifted), m.dstEnv().Name), false)
	} else {
		m.setStatus("Cleared marks.", false)
	}
	return m
}

func (m model) openConfirm() model {
	if len(m.envs) < 2 {
		return m
	}
	var features []string
	for _, f := range m.w.FeatureNames() {
		if m.marked[f] {
			features = append(features, f)
		}
	}
	if len(features) == 0 {
		f, ok := m.current()
		if !ok {
			return m
		}
		features = []string{f}
	}
	var plans []*promote.Plan
	writes, held := 0, 0
	for _, f := range features {
		p := promote.Between(m.w, f, m.srcEnv(), m.dstEnv())
		switch {
		case p.Held():
			held++
		case !p.NoOp():
			writes++
		}
		plans = append(plans, p)
	}
	if writes == 0 && held == 0 {
		m.setStatus(fmt.Sprintf("✓ Already in sync: %s matches %s.", m.dstEnv().Name, m.srcEnv().Name), false)
		return m
	}
	if len(plans) == 1 && plans[0].Err != nil {
		m.setStatus("✗ "+plans[0].Err.Error()+".", true)
		return m
	}
	if writes == 0 {
		m.setStatus(fmt.Sprintf("⚗ Nothing to promote: %d flag(s) held back while an experiment runs on them.", held), true)
		return m
	}
	m.plans, m.planScroll, m.mode = plans, 0, modeConfirm
	m.confirmTitle = fmt.Sprintf("Promote %d flag(s) from %s to %s?", writes, m.srcEnv().Name, m.dstEnv().Name)
	m.doneMsg = ""
	return m
}

// openToggle asks to turn the current flag on or off in the target environment.
func (m model) openToggle() model {
	f, ok := m.current()
	if !ok || len(m.envs) < 2 {
		return m
	}
	dst := m.dstEnv()
	cur := m.w.Flag(dst, f)
	if cur == nil {
		m.setStatus(fmt.Sprintf("%s is not loaded for %s; press r to reload.", f, dst.Name), true)
		return m
	}
	if p := promote.To(m.w, cur, "your edit", dst); p.Err != nil {
		m.setStatus("✗ "+p.Err.Error()+".", true)
		return m
	}
	desired := *cur
	desired.Default.Enabled = !cur.Default.Enabled
	state := "off"
	if desired.Default.Enabled {
		state = "on"
	}
	return m.confirmEdit(promote.To(m.w, &desired, "your edit", dst),
		fmt.Sprintf("Turn %s %s in %s?", f, state, dst.Name),
		fmt.Sprintf("Turned %s %s in %s", f, state, dst.Name))
}

// openEdit starts editing the current flag's value in the target environment.
func (m model) openEdit() model {
	f, ok := m.current()
	if !ok || len(m.envs) < 2 {
		return m
	}
	cur := m.w.Flag(m.dstEnv(), f)
	if cur == nil {
		m.setStatus(fmt.Sprintf("%s is not loaded for %s; press r to reload.", f, m.dstEnv().Name), true)
		return m
	}
	if p := promote.To(m.w, cur, "your edit", m.dstEnv()); p.Err != nil {
		m.setStatus("✗ "+p.Err.Error()+".", true)
		return m
	}
	in := textinput.New()
	in.Prompt = "> "
	in.CharLimit = 2000
	in.Width = max(20, m.width-8)
	in.Cursor.SetMode(cursor.CursorStatic)
	if v := cur.Default.Value; v != nil {
		in.SetValue(v.Raw)
	}
	in.Focus()
	m.input, m.mode = in, modeEdit
	return m
}

func (m model) editKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEsc:
		m.mode = modeGrid
		m.setStatus("Edit cancelled. Nothing was written.", false)
		return m, nil
	case tea.KeyEnter:
		return m.submitEdit(), nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	return m, cmd
}

// submitEdit previews setting the typed value, or says there is nothing to do.
func (m model) submitEdit() model {
	f, _ := m.current()
	dst := m.dstEnv()
	cur := m.w.Flag(dst, f)
	desired := *cur
	desired.Default.Value = fm.ParseValue(m.input.Value(), cur.Default.Value)
	shown := fm.Format(desired.Default.Value)
	plan := promote.To(m.w, &desired, "your edit", dst)
	if plan.NoOp() {
		m.mode = modeGrid
		m.setStatus(fmt.Sprintf("✓ Nothing to change: %s already serves %s in %s.", f, shown, dst.Name), false)
		return m
	}
	return m.confirmEdit(plan,
		fmt.Sprintf("Set %s to %s in %s?", f, shown, dst.Name),
		fmt.Sprintf("Set %s to %s in %s", f, shown, dst.Name))
}

// confirmEdit shows the preview of a single-flag edit in the target environment.
func (m model) confirmEdit(p *promote.Plan, title, done string) model {
	m.plans, m.planScroll, m.mode = []*promote.Plan{p}, 0, modeConfirm
	m.confirmTitle, m.doneMsg = title, done
	return m
}

func (m model) confirmKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "y", "Y":
		m.mode = modeApplying
		m.setStatus("Promoting…", false)
		return m, tea.Batch(m.spin.Tick, m.apply())
	case "n", "N", "esc", "q":
		m.mode, m.plans = modeGrid, nil
		m.setStatus("Cancelled. Nothing was written.", false)
	case "up", "k":
		m.planScroll = max(0, m.planScroll-1)
	case "down", "j":
		m.planScroll++
	}
	return m, nil
}

func (m model) apply() tea.Cmd {
	ctx, w, plans, target, dir := m.ctx, m.w, m.plans, m.dstEnv(), m.opts.BackupDir
	return func() tea.Msg {
		backup := ""
		if dir != "" {
			var err error
			backup, err = promote.SaveBackup(w.Catalog.Project.Name, target, plans, dir, time.Now())
			if err != nil {
				return appliedMsg{target: target, err: fmt.Errorf("could not save a backup, nothing was written: %w", err)}
			}
		}
		return appliedMsg{results: promote.Apply(ctx, w, plans), backup: backup, target: target}
	}
}

func (m model) applied(msg appliedMsg) model {
	m.mode, m.plans = modeGrid, nil
	if msg.err != nil {
		m.setStatus("✗ "+msg.err.Error(), true)
		return m
	}
	ok, failed := 0, 0
	var firstErr string
	var held []string
	for _, r := range msg.results {
		switch {
		case r.Plan.NoOp():
		case r.Err != nil && promote.HeldBack(r.Err):
			held = append(held, r.Plan.Feature)
		case r.Err != nil || !r.Verified:
			failed++
			if firstErr == "" {
				firstErr = r.Plan.Feature + ": "
				if r.Err != nil {
					firstErr += r.Err.Error()
				} else {
					firstErr += "read-back still differs"
				}
			}
		default:
			ok++
			delete(m.marked, r.Plan.Feature)
		}
	}
	undo := ""
	if msg.backup != "" {
		undo = fmt.Sprintf("  Undo: flagferry import %s --env %q", msg.backup, msg.target.Name)
	}
	if failed > 0 {
		m.setStatus(fmt.Sprintf("✗ %d failed (%s). %d promoted.%s", failed, firstErr, ok, undo), true)
	} else {
		done := fmt.Sprintf("Promoted %d flag(s) to %s", ok, msg.target.Name)
		if m.doneMsg != "" {
			done = m.doneMsg
		}
		note := ""
		if len(held) > 0 {
			note = fmt.Sprintf(" ⚗ Held back, in an experiment: %s.", strings.Join(held, ", "))
		}
		m.setStatus(fmt.Sprintf("✓ %s and verified.%s%s", done, note, undo), false)
	}
	return m.clamp()
}

func (m *model) setStatus(s string, bad bool) { m.status, m.statusBad = s, bad }

// clamp keeps the cursor and scroll offset in range.
func (m model) clamp() model {
	n := len(m.features())
	if m.row >= n {
		m.row = n - 1
	}
	if m.row < 0 {
		m.row = 0
	}
	rows := m.gridRows()
	if m.row < m.offset {
		m.offset = m.row
	}
	if m.row >= m.offset+rows {
		m.offset = m.row - rows + 1
	}
	if m.offset > max(0, n-rows) {
		m.offset = max(0, n-rows)
	}
	return m
}
