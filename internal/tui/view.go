package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	fm "github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/promote"
)

var (
	cAccent = lipgloss.Color("6")
	cWarn   = lipgloss.Color("3")
	cGood   = lipgloss.Color("2")
	cBad    = lipgloss.Color("1")
	cMark   = lipgloss.Color("5")
	cSelBg  = lipgloss.AdaptiveColor{Light: "254", Dark: "236"}

	sTitle   = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sBold    = lipgloss.NewStyle().Bold(true)
	sDim     = lipgloss.NewStyle().Faint(true)
	sAccent  = lipgloss.NewStyle().Foreground(cAccent)
	sWarn    = lipgloss.NewStyle().Foreground(cWarn)
	sGood    = lipgloss.NewStyle().Foreground(cGood)
	sBad     = lipgloss.NewStyle().Foreground(cBad)
	sMark    = lipgloss.NewStyle().Foreground(cMark).Bold(true)
	sKey     = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sHeadSel = lipgloss.NewStyle().Bold(true).Reverse(true)
	sBox     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cWarn).Padding(0, 1)
)

const fixedLines = 7 // title, rule, grid header, rule, rule, keys, status

// gridRows is how many flag rows fit, leaving room for the detail pane.
func (m model) gridRows() int {
	avail := m.height - fixedLines
	rows := max(3, avail*3/5)
	return max(1, min(len(m.features()), rows))
}

func (m model) View() string {
	switch {
	case m.mode == modeLoading && m.w == nil:
		return m.viewLoading()
	case m.mode == modeHelp:
		return m.viewHelp()
	}

	var b strings.Builder
	line := func(s string) { b.WriteString(lipgloss.NewStyle().MaxWidth(m.width).Render(s) + "\n") }
	rule := sDim.Render(strings.Repeat("─", max(0, m.width)))

	// Title.
	left := sTitle.Render("flagferry") + "  " + sBold.Render(m.w.Catalog.Project.Name) + sDim.Render("  "+m.w.Client.BaseURL())
	var right string
	if len(m.envs) > 1 {
		d := m.driftCount()
		if d == 0 {
			right = sGood.Render(fmt.Sprintf("✓ all %d flags match %s", len(m.w.FeatureNames()), m.srcEnv().Name))
		} else {
			right = sWarn.Render(fmt.Sprintf("⚠ %s from %s", fm.DriftSummary(d, len(m.w.FeatureNames())), m.srcEnv().Name))
		}
	}
	gap := max(2, m.width-lipgloss.Width(left)-lipgloss.Width(right))
	line(left + strings.Repeat(" ", gap) + right)
	line(rule)

	// Grid.
	for _, l := range m.gridLines() {
		line(l)
	}
	line(rule)

	// Bottom pane.
	paneHeight := m.height - fixedLines - m.gridRows() - 1
	var pane []string
	switch m.mode {
	case modeConfirm:
		pane = m.confirmLines(paneHeight)
	case modeEdit:
		pane = m.editLines()
	case modeApplying:
		pane = []string{"", "  " + m.spin.View() + " Writing to " + m.dstEnv().Name + " and verifying…"}
	case modeLoading:
		pane = []string{"", "  " + m.spin.View() + fmt.Sprintf(" Reloading… %d/%d", m.done, m.total)}
	default:
		pane = m.detailLines()
	}
	for i := 0; i < max(0, paneHeight); i++ {
		if i < len(pane) {
			line(pane[i])
		} else {
			line("")
		}
	}

	line(rule)
	line(m.keysLine())
	st := sDim.Render(m.status)
	if m.statusBad {
		st = sBad.Render(m.status)
	} else if strings.HasPrefix(m.status, "✓") {
		st = sGood.Render(m.status)
	}
	b.WriteString(lipgloss.NewStyle().MaxWidth(m.width).Render(st))
	return b.String()
}

func (m model) viewLoading() string {
	msg := m.spin.View() + " Connecting to Flagsmith…"
	if m.total > 0 {
		msg = m.spin.View() + fmt.Sprintf(" Loading flags… %d/%d", m.done, m.total)
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
		sTitle.Render("flagferry")+"\n\n"+msg+"\n\n"+sDim.Render("q to quit"))
}

// columns returns the feature column width and per-environment width.
func (m model) columns() (int, int) {
	featW := 8
	for _, f := range m.w.FeatureNames() {
		featW = max(featW, lipgloss.Width(f))
	}
	featW = min(featW, 32) + 4 // cursor + mark
	envW := 14
	if n := len(m.envs); n > 0 {
		envW = max(14, min(32, (m.width-featW)/n-2))
	}
	return featW, envW
}

func pad(s string, w int) string {
	if lipgloss.Width(s) > w {
		r := []rune(s)
		for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
			r = r[:len(r)-1]
		}
		return string(r) + "…"
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

func (m model) gridLines() []string {
	featW, envW := m.columns()
	var out []string

	head := pad("", 4) + sDim.Render(pad("FLAG", featW-4))
	for i, e := range m.envs {
		name := strings.ToUpper(e.Name)
		switch i {
		case m.src:
			head += "  " + sAccent.Bold(true).Render(pad("★ "+name, envW))
		case m.dst:
			head += "  " + sHeadSel.Render(pad("▸ "+name, envW))
		default:
			head += "  " + sDim.Render(pad("  "+name, envW))
		}
	}
	out = append(out, head)

	fs := m.features()
	if len(fs) == 0 {
		out = append(out, sDim.Render("    (no flags differ — press f to show all)"))
		return out
	}
	end := min(len(fs), m.offset+m.gridRows())
	for r := m.offset; r < end; r++ {
		f := fs[r]
		selected := r == m.row
		cursor, mark := "  ", " "
		if selected {
			cursor = sAccent.Render("› ")
		}
		if m.marked[f] {
			mark = sMark.Render("●")
		}
		nameStyle := sDim
		if m.driftedAnywhere(f) {
			nameStyle = sBold
		}
		row := cursor + mark + " " + nameStyle.Render(pad(f, featW-4))
		for i, e := range m.envs {
			text := fm.Brief(m.w.Flag(e, f))
			var style lipgloss.Style
			_, inExperiment := m.w.Experiment(e, f)
			switch {
			case inExperiment:
				text = "⚗ " + text
				style = sMark
			case i == m.src:
				text = "  " + text
				style = sAccent
			case len(m.changes(e, f)) > 0:
				text = "≠ " + text
				style = sWarn
			default:
				text = "= " + text
				style = sDim
			}
			text = pad(text, envW)
			if selected && i == m.dst {
				style = style.Background(cSelBg).Bold(true)
			}
			row += "  " + style.Render(text)
		}
		out = append(out, row)
	}
	if extra := len(fs) - end; extra > 0 {
		out[len(out)-1] += sDim.Render(fmt.Sprintf("   ↓ %d more", extra))
	}
	return out
}

// detailLines explains the selected cell: what the target needs to match the source.
func (m model) detailLines() []string {
	f, ok := m.current()
	if !ok || len(m.envs) < 2 {
		return nil
	}
	src, dst := m.srcEnv(), m.dstEnv()
	cs := m.changes(dst, f)
	title := sBold.Render(f) + sDim.Render("   "+src.Name+" → "+dst.Name)
	if len(cs) == 0 {
		title += "   " + sGood.Render("✓ in sync")
	} else {
		title += "   " + sWarn.Render(fmt.Sprintf("%d difference(s)", len(cs)))
	}
	out := []string{title, ""}
	out = append(out, sAccent.Render(pad(src.Name, 12))+" "+describeFlag(m.w.Flag(src, f)))
	out = append(out, sDim.Render(pad(dst.Name, 12))+" "+describeFlag(m.w.Flag(dst, f)))
	for _, e := range []flagsmith.Environment{src, dst} {
		if exp, ok := m.w.Experiment(e, f); ok {
			out = append(out, "", sMark.Render(fmt.Sprintf("⚗ %s is running the experiment %q on this flag.", e.Name, exp.Name))+
				sDim.Render(" flagferry won't change it until the experiment ends."))
			return out
		}
	}
	if len(cs) > 0 {
		out = append(out, "", sDim.Render("To match, "+dst.Name+" needs:"))
		out = append(out, changeLines(cs, "  ")...)
		out = append(out, "", sDim.Render("p promote this flag · space mark it · a mark every flag that differs in "+dst.Name))
	} else {
		out = append(out, "")
	}
	out = append(out, sDim.Render("t turn it on/off · e edit its value, in "+dst.Name))
	return out
}

func describeFlag(f *fm.Flag) string {
	if f == nil {
		return "?"
	}
	s := f.Default.Summary()
	if len(f.Overrides) > 0 {
		s += sDim.Render("  segments: ") + strings.Join(f.Segments(), " › ")
	}
	return s
}

func changeLines(cs []diff.Change, indent string) []string {
	w := 0
	for _, c := range cs {
		w = max(w, lipgloss.Width(changeLabel(c)))
	}
	var out []string
	for _, c := range cs {
		sym := sWarn.Render(c.Op.Symbol())
		var desc string
		switch c.Op {
		case diff.Add:
			sym, desc = sGood.Render("+"), sGood.Render("add  "+c.To)
		case diff.Remove:
			sym, desc = sBad.Render("-"), sBad.Render("remove  (was "+c.From+")")
		default:
			desc = sDim.Render(c.From) + " → " + sBold.Render(c.To)
		}
		out = append(out, indent+sym+" "+pad(changeLabel(c), w)+"  "+desc)
	}
	return out
}

func changeLabel(c diff.Change) string {
	switch c.Op {
	case diff.Reorder:
		return "segment order"
	case diff.Add, diff.Remove:
		return c.Scope()
	default:
		return c.Scope() + " · " + c.Field
	}
}

func (m model) confirmLines(height int) []string {
	var body []string
	for _, p := range m.plans {
		switch {
		case p.Held():
			body = append(body, sMark.Render("⚗ ")+sBold.Render(p.Feature)+sDim.Render("  "+promote.HeldReason(p.Err)))
		case p.Err != nil:
			body = append(body, sBad.Render("✗ "+p.Feature+"  "+p.Err.Error()))
		case p.NoOp():
			body = append(body, sGood.Render("✓ ")+p.Feature+sDim.Render("  already matches"))
		default:
			body = append(body, sWarn.Render("● ")+sBold.Render(p.Feature)+sDim.Render(fmt.Sprintf("  %d change(s)", len(p.Changes))))
			body = append(body, changeLines(p.Changes, "    ")...)
		}
	}
	head := sWarn.Bold(true).Render(m.confirmTitle)
	foot := sKey.Render("y") + " apply   " + sKey.Render("n") + " cancel"
	if m.opts.BackupDir != "" {
		foot += sDim.Render("   (the current " + m.dstEnv().Name + " state is backed up first)")
	}

	room := max(1, height-4) // box border (2) + head + foot
	if len(body) > room {
		room = max(1, room-1) // keep a line for the scroll hint
	}
	scroll := min(m.planScroll, max(0, len(body)-room))
	visible := body[scroll:min(len(body), scroll+room)]
	if len(body) > room {
		visible = append(visible, sDim.Render(fmt.Sprintf("… ↑↓ to scroll (%d/%d)", scroll+len(visible), len(body))))
	}
	box := sBox.Width(max(20, m.width-4)).Render(strings.Join(append(append([]string{head}, visible...), foot), "\n"))
	return strings.Split(box, "\n")
}

func (m model) editLines() []string {
	f, _ := m.current()
	typ := "new values: whole numbers and true/false are typed, anything else is text"
	if v := m.w.Flag(m.dstEnv(), f).Default.Value; v != nil {
		switch v.Type {
		case fm.TypeInteger:
			typ = "whole numbers stay numbers"
		case fm.TypeBoolean:
			typ = "true/false stay booleans"
		default:
			typ = "the value stays text"
		}
	}
	return []string{
		sBold.Render("Set the value of " + f + " in " + m.dstEnv().Name),
		"",
		"  " + m.input.View(),
		"",
		sDim.Render("Enter previews the change before anything is written · " + typ + " · empty means no value"),
	}
}

func (m model) keysLine() string {
	k := func(key, what string) string { return sKey.Render(key) + " " + sDim.Render(what) }
	switch m.mode {
	case modeConfirm:
		return strings.Join([]string{k("y", "apply"), k("n/esc", "cancel"), k("↑↓", "scroll")}, "   ")
	case modeEdit:
		return strings.Join([]string{k("enter", "preview"), k("esc", "cancel")}, "   ")
	case modeApplying, modeLoading:
		return sDim.Render("working…")
	}
	return strings.Join([]string{
		k("↑↓", "flag"), k("←→", "target"), k("s", "source"), k("space", "mark"),
		k("a", "mark all"), k("p", "promote"), k("t", "toggle"), k("e", "edit"), k("f", "filter"), k("r", "reload"), k("?", "help"), k("q", "quit"),
	}, "  ")
}

func (m model) viewHelp() string {
	rows := [][2]string{
		{"↑ ↓  j k", "move between flags"},
		{"← →  h l", "choose the target environment (highlighted column)"},
		{"s", "make the target column the source (★): every cell is compared with it"},
		{"space", "mark / unmark the flag for a batch promotion"},
		{"a", "mark every flag that differs in the target (again to clear)"},
		{"p  enter", "promote marked flags (or the current one) from source to target"},
		{"t", "turn the current flag on or off in the target environment"},
		{"e", "edit the current flag's value in the target environment"},
		{"f", "show only flags that differ somewhere"},
		{"r", "reload everything from Flagsmith"},
		{"q  esc", "quit"},
	}
	var b strings.Builder
	b.WriteString(sTitle.Render("flagferry") + sDim.Render(" — keys") + "\n\n")
	for _, r := range rows {
		b.WriteString("  " + sKey.Render(pad(r[0], 10)) + "  " + r[1] + "\n")
	}
	b.WriteString("\n" + sDim.Render(`Cells: ★ source · "= …" same as source · "≠ …" differs (yellow).
"⚗ …" an experiment is running on the flag there: flagferry leaves it alone.
Promoting copies on/off, value, A/B weights and every segment override,
in one atomic write per flag, then reads it back to verify.
Before writing, the target's current state is saved to ~/.flagferry/backups
so "flagferry import <backup> --env <env>" can undo it.`) + "\n\n" + sDim.Render("press any key"))
	return lipgloss.NewStyle().Padding(1, 2).Render(b.String())
}
