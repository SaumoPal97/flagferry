package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/manifest"
	"github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/promote"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// writeOpts are the flags shared by every command that changes flags.
type writeOpts struct {
	dryRun    bool
	yes       bool
	noBackup  bool
	backupDir string
}

func (o *writeOpts) register(cmd *cobra.Command) {
	f := cmd.Flags()
	f.BoolVar(&o.dryRun, "dry-run", false, "show what would change, change nothing")
	f.BoolVarP(&o.yes, "yes", "y", false, "apply without asking (needed when not running in a terminal)")
	f.BoolVar(&o.noBackup, "no-backup", false, "don't save the target's previous state before writing")
	f.StringVar(&o.backupDir, "backup-dir", defaultBackupDir(), "where to save previous states for undo")
}

func defaultBackupDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".flagferry", "backups")
	}
	return ".flagferry-backups"
}

// printPlans shows what each plan would do and returns how many will write.
func printPlans(out io.Writer, p palette, plans []*promote.Plan) (writes, failures int) {
	for _, pl := range plans {
		switch {
		case pl.Err != nil:
			failures++
			fmt.Fprintf(out, "%s %s  %s\n", p.bad.Render("✗"), p.bold.Render(pl.Feature), p.bad.Render(pl.Err.Error()))
		case pl.NoOp():
			fmt.Fprintf(out, "%s %s  %s\n", p.good.Render("✓"), pl.Feature, p.dim.Render("already matches "+pl.Source))
		default:
			writes++
			fmt.Fprintf(out, "%s %s  %s\n", p.warn.Render("●"), p.bold.Render(pl.Feature),
				p.dim.Render(fmt.Sprintf("%s → %s, %s", pl.Source, pl.Target.Name, plural(len(pl.Changes), "change"))))
			printChanges(out, p, pl.Changes, "    ")
		}
	}
	return writes, failures
}

// applyPlans previews, confirms, backs up, applies and verifies.
func applyPlans(cmd *cobra.Command, w *workspace.Workspace, plans []*promote.Plan, target flagsmith.Environment, o writeOpts) error {
	out := cmd.OutOrStdout()
	p := styles(out)

	writes, failures := printPlans(out, p, plans)
	fmt.Fprintln(out)
	if writes == 0 {
		if failures > 0 {
			return &exitError{code: ExitError, msg: fmt.Sprintf("%s could not be planned", plural(failures, "flag"))}
		}
		fmt.Fprintln(out, p.good.Render("✓ Nothing to do — "+target.Name+" already matches."))
		return nil
	}
	if o.dryRun {
		fmt.Fprintln(out, p.dim.Render(fmt.Sprintf("Dry run: %s would change in %s. Nothing was written.", plural(writes, "flag"), target.Name)))
		return nil
	}

	if !o.yes {
		ok, err := confirm(cmd, fmt.Sprintf("Apply %s to %s?", plural(writes, "flag"), p.bold.Render(target.Name)))
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(out, "Cancelled. Nothing was written.")
			return nil
		}
	}

	if !o.noBackup {
		path, err := writeBackup(w, plans, target, o.backupDir)
		if err != nil {
			return fmt.Errorf("saving backup before writing (use --no-backup to skip): %w", err)
		}
		fmt.Fprintf(out, "%s %s\n", p.dim.Render("Backup of the previous state:"), path)
		defer fmt.Fprintf(out, "%s flagferry import %s --env %q\n", p.dim.Render("Undo with:"), path, target.Name)
	}

	results := promote.Apply(cmd.Context(), w, plans)
	var failed int
	for _, r := range results {
		pl := r.Plan
		switch {
		case pl.NoOp():
			continue
		case r.Err != nil && errors.Is(r.Err, promote.ErrStale):
			failed++
			fmt.Fprintf(out, "%s %s  %s\n", p.bad.Render("✗"), pl.Feature, p.bad.Render("skipped: "+r.Err.Error()))
		case r.Err != nil:
			failed++
			fmt.Fprintf(out, "%s %s  %s\n", p.bad.Render("✗"), pl.Feature, p.bad.Render(r.Err.Error()))
		case !r.Verified:
			failed++
			fmt.Fprintf(out, "%s %s  %s\n", p.bad.Render("✗"), pl.Feature, p.bad.Render("written, but the read-back still differs:"))
			printChanges(out, p, r.Remaining, "    ")
		default:
			fmt.Fprintf(out, "%s %s  %s\n", p.good.Render("✓"), pl.Feature, p.dim.Render("updated in "+target.Name+" and verified"))
		}
	}
	if failed > 0 || failures > 0 {
		return &exitError{code: ExitError, msg: fmt.Sprintf("%s failed", plural(failed+failures, "flag"))}
	}
	return nil
}

func confirm(cmd *cobra.Command, question string) (bool, error) {
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !isTTY(in) {
		return false, errors.New("not running in a terminal: re-run with --yes to apply, or --dry-run to preview")
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s [y/N] ", question)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// writeBackup saves the current target state of every flag about to change
// as a manifest that `flagferry import` can restore.
func writeBackup(w *workspace.Workspace, plans []*promote.Plan, target flagsmith.Environment, dir string) (string, error) {
	var flags []*model.Flag
	for _, pl := range plans {
		if pl.Err == nil && !pl.NoOp() && pl.Current != nil {
			flags = append(flags, pl.Current)
		}
	}
	now := time.Now()
	data, err := manifest.Marshal(manifest.FromFlags(w.Catalog.Project.Name, target.Name, flags, now))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s-%s.yaml", now.Format("20060102-150405"), slug(w.Catalog.Project.Name), slug(target.Name))
	path := filepath.Join(dir, name)
	return path, os.WriteFile(path, data, 0o644)
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// loadOnly loads the workspace for the given environments only.
func (o *options) loadOnly(ctx context.Context, stderr io.Writer, envs ...string) (*workspace.Workspace, error) {
	saved := o.envs
	o.envs = envs
	defer func() { o.envs = saved }()
	return o.load(ctx, stderr)
}
