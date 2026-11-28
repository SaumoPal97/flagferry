package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/promote"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

func newPromoteCmd(opts *options) *cobra.Command {
	var (
		from, to string
		all      bool
		wo       writeOpts
	)
	cmd := &cobra.Command{
		Use:   "promote [feature...] --to <env>",
		Short: "Copy flags' full configuration from one environment to another",
		Long: `Makes each flag in the target environment serve exactly what it serves in the
source environment: on/off, value, A/B weights and every segment override
(added, updated, removed and re-ordered).

Shows a preview and asks before writing. Each flag is written in one atomic
request, refused if someone changed the target since the preview, and read back
to verify. The target's previous state is saved so you can undo.

--from defaults to the environment just before --to (Development → Staging →
Production, in creation order).`,
		Example: `  flagferry promote new_checkout --to Staging
  flagferry promote new_checkout recommendations_v2 --from Staging --to Production
  flagferry promote --all --to Production --dry-run
  flagferry promote --all --from Staging --to Production --yes   # CI`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if to == "" {
				return errors.New("--to is required: which environment should receive the flags?")
			}
			if len(args) == 0 && !all {
				return errors.New("name the flags to promote, or pass --all to promote every flag that differs")
			}
			w, err := opts.open(cmd.Context())
			if err != nil {
				return err
			}
			target, err := w.Env(to)
			if err != nil {
				return err
			}
			source, err := pickSource(w, from, target)
			if err != nil {
				return err
			}
			if err := w.SelectEnvs([]string{source.APIKey, target.APIKey}); err != nil {
				return err
			}
			if err := loadFlags(cmd, w); err != nil {
				return err
			}
			features, err := resolveFeatures(w, args)
			if err != nil {
				return err
			}

			var plans []*promote.Plan
			for _, f := range features {
				if all && len(args) == 0 && diff.Equal(w.Flag(target, f), w.Flag(source, f)) {
					continue // --all: only the flags that differ
				}
				plans = append(plans, promote.Between(w, f, source, target))
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s %s → %s\n\n", styles(out).bold.Render(w.Catalog.Project.Name), source.Name, styles(out).bold.Render(target.Name))
			if len(plans) == 0 {
				fmt.Fprintln(out, styles(out).good.Render("✓ Every flag in "+target.Name+" already matches "+source.Name+"."))
				return nil
			}
			return applyPlans(cmd, w, plans, target, wo)
		},
	}
	f := cmd.Flags()
	f.StringVar(&from, "from", "", "source environment (default: the one before --to)")
	f.StringVar(&to, "to", "", "target environment (required)")
	f.BoolVar(&all, "all", false, "promote every flag that differs")
	wo.register(cmd)
	return cmd
}

// pickSource returns --from, or the environment created just before target.
func pickSource(w *workspace.Workspace, from string, target flagsmith.Environment) (flagsmith.Environment, error) {
	if from != "" {
		return w.Env(from)
	}
	var prev *flagsmith.Environment
	for _, e := range w.Envs {
		if e.APIKey == target.APIKey {
			if prev == nil {
				return flagsmith.Environment{}, fmt.Errorf("%s is the first environment; pass --from to say where flags come from", target.Name)
			}
			return *prev, nil
		}
		e := e
		prev = &e
	}
	return flagsmith.Environment{}, fmt.Errorf("pass --from: %s is not in the selected environments", target.Name)
}

func loadFlags(cmd *cobra.Command, w *workspace.Workspace) error {
	return loadWithProgress(cmd.Context(), w, cmd.ErrOrStderr())
}
