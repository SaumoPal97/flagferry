package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/model"
)

type palette struct {
	r                              *lipgloss.Renderer
	bold, dim, good, bad, warn, hl lipgloss.Style
	add, remove, modify            lipgloss.Style
}

// styles returns colours for a writer, plain when it isn't a terminal or
// NO_COLOR is set.
func styles(w io.Writer) palette {
	r := lipgloss.NewRenderer(w)
	if !isTTY(w) || os.Getenv("NO_COLOR") != "" {
		r.SetColorProfile(termenv.Ascii)
	}
	return palette{
		r:      r,
		bold:   r.NewStyle().Bold(true),
		dim:    r.NewStyle().Faint(true),
		good:   r.NewStyle().Foreground(lipgloss.Color("2")),
		bad:    r.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		warn:   r.NewStyle().Foreground(lipgloss.Color("3")),
		hl:     r.NewStyle().Foreground(lipgloss.Color("6")).Bold(true),
		add:    r.NewStyle().Foreground(lipgloss.Color("2")),
		remove: r.NewStyle().Foreground(lipgloss.Color("1")),
		modify: r.NewStyle().Foreground(lipgloss.Color("3")),
	}
}

func (p palette) plain() palette {
	p.r.SetColorProfile(termenv.Ascii)
	return p
}

// printChanges writes a change list, one per line, indented.
func printChanges(w io.Writer, p palette, changes []diff.Change, indent string) {
	scopeWidth := 0
	for _, c := range changes {
		if n := len(label(c)); n > scopeWidth {
			scopeWidth = n
		}
	}
	for _, c := range changes {
		style := p.modify
		switch c.Op {
		case diff.Add:
			style = p.add
		case diff.Remove:
			style = p.remove
		}
		fmt.Fprintf(w, "%s%s %-*s  %s\n", indent, style.Render(c.Op.Symbol()), scopeWidth, label(c), describe(c, p))
	}
}

func label(c diff.Change) string {
	switch {
	case c.Op == diff.Reorder:
		return "segment order"
	case c.Op == diff.Add || c.Op == diff.Remove:
		return c.Scope()
	default:
		return c.Scope() + " · " + c.Field
	}
}

func describe(c diff.Change, p palette) string {
	switch c.Op {
	case diff.Add:
		return p.add.Render("add  " + c.To)
	case diff.Remove:
		return p.remove.Render("remove  (was " + c.From + ")")
	default:
		return p.dim.Render(c.From) + " → " + p.bold.Render(c.To)
	}
}

// cell is the compact one-line summary used in the environment grid.
func cell(f *model.Flag) string {
	if f == nil {
		return "?"
	}
	parts := []string{"OFF"}
	if f.Default.Enabled {
		parts[0] = "ON"
	}
	if f.Default.Value != nil && !(f.Default.Value.Type == model.TypeString && f.Default.Value.Raw == "") {
		parts = append(parts, truncate(model.Format(f.Default.Value), 18))
	}
	if len(f.Default.Variants) > 0 {
		parts = append(parts, "A/B")
	}
	if n := len(f.Overrides); n > 0 {
		parts = append(parts, fmt.Sprintf("+%d seg", n))
	}
	return strings.Join(parts, " ")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// differ is "1 flag differs" / "3 flags differ".
func differ(n int) string {
	if n == 1 {
		return "1 flag differs"
	}
	return fmt.Sprintf("%d flags differ", n)
}
