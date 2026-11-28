package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

func newDiffCmd(opts *options) *cobra.Command {
	var (
		from, to    string
		onlyDrift   bool
		asJSON      bool
		failOnDrift bool
	)
	cmd := &cobra.Command{
		Use:   "diff [feature...]",
		Short: "Show which flags differ between environments",
		Long: `Without arguments, prints a grid of every flag in every environment and marks
the cells that differ from the source environment (the first one, or --from).

With feature names, or with --to, prints exactly what differs, change by change.`,
		Example: `  flagferry diff
  flagferry diff new_checkout
  flagferry diff --from Staging --to Production
  flagferry diff --fail-on-drift --envs Staging,Production   # CI: exit 1 on drift`,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := opts.load(cmd.Context(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			features, err := resolveFeatures(w, args)
			if err != nil {
				return err
			}
			ref := w.Envs[0]
			if from != "" {
				if ref, err = w.Env(from); err != nil {
					return err
				}
			}
			targets := otherEnvs(w.Envs, ref)
			if to != "" {
				t, err := w.Env(to)
				if err != nil {
					return err
				}
				targets = []flagsmith.Environment{t}
			}
			if len(targets) == 0 {
				return fmt.Errorf("need at least two environments to compare")
			}

			report := buildReport(w, features, ref, targets)
			out := cmd.OutOrStdout()
			switch {
			case asJSON:
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				if err := enc.Encode(report); err != nil {
					return err
				}
			case len(args) > 0 || to != "":
				printDetail(out, styles(out), report)
			default:
				printGrid(out, styles(out), w, report, onlyDrift)
			}

			if failOnDrift && report.Drifted > 0 {
				return drift(fmt.Sprintf("drift: %s from %s", differ(report.Drifted), ref.Name))
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&from, "from", "", "source environment to compare against (default: first environment)")
	f.StringVar(&to, "to", "", "compare the source with only this environment")
	f.BoolVar(&onlyDrift, "only-drift", false, "grid: hide flags that are in sync")
	f.BoolVar(&asJSON, "json", false, "machine-readable output")
	f.BoolVar(&failOnDrift, "fail-on-drift", false, "exit with status 1 if any flag differs (for CI)")
	return cmd
}

func otherEnvs(envs []flagsmith.Environment, ref flagsmith.Environment) []flagsmith.Environment {
	var out []flagsmith.Environment
	for _, e := range envs {
		if e.APIKey != ref.APIKey {
			out = append(out, e)
		}
	}
	return out
}

// report is the result of comparing a source environment with targets.
type report struct {
	Project      string       `json:"project"`
	Source       string       `json:"source"`
	Environments []string     `json:"environments"`
	Drifted      int          `json:"drifted"`
	Flags        []flagReport `json:"flags"`
}

type flagReport struct {
	Feature string         `json:"feature"`
	InSync  bool           `json:"in_sync"`
	Targets []targetReport `json:"targets"`
	// SourceExperiment names the experiment running on the flag in the source.
	SourceExperiment string `json:"source_experiment,omitempty"`
}

type targetReport struct {
	Environment string        `json:"environment"`
	Changes     []diff.Change `json:"-"`
	ChangesJSON []changeJSON  `json:"changes"`
	// Experiment names the experiment running on the flag in this environment.
	Experiment string `json:"experiment,omitempty"`
}

type changeJSON struct {
	Op      string `json:"op"`
	Segment string `json:"segment,omitempty"`
	Field   string `json:"field"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
}

var opNames = map[diff.Op]string{diff.Modify: "modify", diff.Add: "add", diff.Remove: "remove", diff.Reorder: "reorder"}

func buildReport(w *workspace.Workspace, features []string, ref flagsmith.Environment, targets []flagsmith.Environment) report {
	r := report{Project: w.Catalog.Project.Name, Source: ref.Name}
	for _, e := range targets {
		r.Environments = append(r.Environments, e.Name)
	}
	for _, name := range features {
		fr := flagReport{Feature: name, InSync: true, SourceExperiment: experimentName(w, ref, name)}
		source := w.Flag(ref, name)
		for _, t := range targets {
			// Changes needed in the target to match the source.
			cs := diff.Compare(w.Flag(t, name), source)
			tr := targetReport{Environment: t.Name, Changes: cs, ChangesJSON: []changeJSON{}, Experiment: experimentName(w, t, name)}
			for _, c := range cs {
				tr.ChangesJSON = append(tr.ChangesJSON, changeJSON{Op: opNames[c.Op], Segment: c.Segment, Field: c.Field, From: c.From, To: c.To})
			}
			if len(cs) > 0 {
				fr.InSync = false
			}
			fr.Targets = append(fr.Targets, tr)
		}
		if !fr.InSync {
			r.Drifted++
		}
		r.Flags = append(r.Flags, fr)
	}
	return r
}

func experimentName(w *workspace.Workspace, env flagsmith.Environment, feature string) string {
	e, _ := w.Experiment(env, feature)
	return e.Name
}

// experimentMark tags a grid cell whose flag is in an experiment.
const experimentMark = "  ⚗ experiment"

func printGrid(out io.Writer, p palette, w *workspace.Workspace, r report, onlyDrift bool) {
	envs := append([]flagsmith.Environment{mustEnv(w, r.Source)}, func() (es []flagsmith.Environment) {
		for _, n := range r.Environments {
			es = append(es, mustEnv(w, n))
		}
		return
	}()...)

	headers := []string{"", "FLAG"}
	for i, e := range envs {
		h := strings.ToUpper(e.Name)
		if i == 0 {
			h += " (source)"
		}
		headers = append(headers, h)
	}

	type row struct {
		cells  []string
		styles []lipgloss.Style
	}
	var rows []row
	experiments := false
	for _, fr := range r.Flags {
		if onlyDrift && fr.InSync {
			continue
		}
		rw := row{}
		if fr.InSync {
			rw.cells = append(rw.cells, "✓", fr.Feature)
			rw.styles = append(rw.styles, p.good, p.dim)
		} else {
			rw.cells = append(rw.cells, "⚠", fr.Feature)
			rw.styles = append(rw.styles, p.warn, p.bold)
		}
		text := cell(w.Flag(envs[0], fr.Feature))
		if fr.SourceExperiment != "" {
			text += experimentMark
			experiments = true
		}
		rw.cells = append(rw.cells, text)
		rw.styles = append(rw.styles, p.hl)
		for i, t := range fr.Targets {
			text := cell(w.Flag(envs[i+1], fr.Feature))
			style := p.dim
			if len(t.Changes) > 0 {
				text += fmt.Sprintf("  ≠%d", len(t.Changes))
				style = p.warn
			}
			if t.Experiment != "" {
				text += experimentMark
				experiments = true
			}
			rw.cells = append(rw.cells, text)
			rw.styles = append(rw.styles, style)
		}
		rows = append(rows, rw)
	}

	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = lipgloss.Width(h)
	}
	for _, rw := range rows {
		for i, c := range rw.cells {
			widths[i] = max(widths[i], lipgloss.Width(c))
		}
	}
	pad := func(s string, n int) string { return s + strings.Repeat(" ", max(0, n-lipgloss.Width(s))) }

	fmt.Fprintf(out, "%s  %s\n\n", p.bold.Render(r.Project), p.dim.Render("compared with "+r.Source))
	var hdr []string
	for i, h := range headers {
		hdr = append(hdr, p.dim.Render(pad(h, widths[i])))
	}
	fmt.Fprintln(out, strings.TrimRight(strings.Join(hdr, "  "), " "))
	for _, rw := range rows {
		var line []string
		for i, c := range rw.cells {
			line = append(line, rw.styles[i].Render(pad(c, widths[i])))
		}
		fmt.Fprintln(out, strings.TrimRight(strings.Join(line, "  "), " "))
	}
	fmt.Fprintln(out)
	printSummary(out, p, r)
	if r.Drifted > 0 {
		fmt.Fprintln(out, p.dim.Render("  ≠n = n differences. See them: flagferry diff <flag>   Fix them: flagferry promote <flag> --to <env>"))
	}
	if experiments {
		fmt.Fprintln(out, p.dim.Render("  ⚗ = an experiment is running on the flag there. flagferry won't promote it until the experiment ends."))
	}
}

func printDetail(out io.Writer, p palette, r report) {
	for _, fr := range r.Flags {
		if fr.InSync {
			fmt.Fprintf(out, "%s %s %s\n", p.good.Render("✓"), p.bold.Render(fr.Feature), p.dim.Render("in sync"))
			continue
		}
		fmt.Fprintf(out, "%s %s\n", p.warn.Render("⚠"), p.bold.Render(fr.Feature))
		if fr.SourceExperiment != "" {
			fmt.Fprintf(out, "  %s\n", p.dim.Render(fmt.Sprintf("⚗ %s is running the experiment %q on this flag.", r.Source, fr.SourceExperiment)))
		}
		for _, t := range fr.Targets {
			if t.Experiment != "" {
				fmt.Fprintf(out, "  %s\n", p.dim.Render(fmt.Sprintf("⚗ %s is running the experiment %q on this flag.", t.Environment, t.Experiment)))
			}
			if len(t.Changes) == 0 {
				fmt.Fprintf(out, "  %s → %s  %s\n", r.Source, t.Environment, p.good.Render("in sync"))
				continue
			}
			fmt.Fprintf(out, "  %s → %s  %s\n", r.Source, p.bold.Render(t.Environment), p.dim.Render(plural(len(t.Changes), "change")))
			printChanges(out, p, t.Changes, "    ")
		}
		fmt.Fprintln(out)
	}
	printSummary(out, p, r)
}

func printSummary(out io.Writer, p palette, r report) {
	if r.Drifted == 0 {
		msg := fmt.Sprintf("✓ All %d flags match %s.", len(r.Flags), r.Source)
		if len(r.Flags) == 1 {
			msg = fmt.Sprintf("✓ %s matches %s.", r.Flags[0].Feature, r.Source)
		}
		fmt.Fprintln(out, p.good.Render(msg))
		return
	}
	fmt.Fprintln(out, p.warn.Render(fmt.Sprintf("⚠ %s from %s.", model.DriftSummary(r.Drifted, len(r.Flags)), r.Source)))
}

func mustEnv(w *workspace.Workspace, name string) flagsmith.Environment {
	e, _ := w.Env(name)
	return e
}
