package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/SaumoPal97/flagferry/internal/manifest"
	"github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/promote"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

func newExportCmd(opts *options) *cobra.Command {
	var env, output string
	cmd := &cobra.Command{
		Use:   "export --env <env> [feature...]",
		Short: "Save flags from an environment to a YAML file",
		Long: `Writes the full configuration of flags in one environment — values, A/B weights
and segment overrides, by name — to a YAML manifest you can commit to Git and
apply anywhere with 'flagferry import'.`,
		Example: `  flagferry export --env Development -o flags.yaml
  flagferry export --env Production new_checkout > new_checkout.yaml`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if env == "" {
				return errors.New("--env is required: which environment should be exported?")
			}
			w, err := opts.loadOnly(cmd.Context(), cmd.ErrOrStderr(), env)
			if err != nil {
				return err
			}
			features, err := resolveFeatures(w, args)
			if err != nil {
				return err
			}
			e := w.Envs[0]
			var flags []*model.Flag
			for _, f := range features {
				flags = append(flags, w.Flag(e, f))
				if exp, ok := w.Experiment(e, f); ok {
					fmt.Fprintf(cmd.ErrOrStderr(), "Note: %s is in the experiment %q in %s, so the file holds the experiment's split, not the flag's own.\n", f, exp.Name, e.Name)
				}
			}
			data, err := manifest.Marshal(manifest.FromFlags(w.Catalog.Project.Name, e.Name, flags, time.Now()))
			if err != nil {
				return err
			}
			if output == "" || output == "-" {
				_, err = cmd.OutOrStdout().Write(data)
				return err
			}
			if err := os.WriteFile(output, data, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Exported %s from %s to %s\n", plural(len(flags), "flag"), e.Name, output)
			return nil
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "environment to export (required)")
	cmd.Flags().StringVarP(&output, "output", "o", "", "file to write (default: stdout)")
	return cmd
}

func newImportCmd(opts *options) *cobra.Command {
	var (
		env string
		wo  writeOpts
	)
	cmd := &cobra.Command{
		Use:   "import <file> --env <env> [feature...]",
		Short: "Apply a YAML manifest to an environment",
		Long: `Makes the flags listed in a manifest serve exactly what the file says in the
target environment. Features, segments and variants are matched by name, so a
manifest exported from one project can be applied to another project that has
the same names. Flags not in the file are left alone.

Also restores the backups that promote/import save before writing.`,
		Example: `  flagferry import flags.yaml --env Staging
  flagferry import flags.yaml --env Production --dry-run
  flagferry import ~/.flagferry/backups/20261128-101500-demo-shop-production.yaml --env Production`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if env == "" {
				return errors.New("--env is required: which environment should receive the flags?")
			}
			plans, w, err := planFromFile(cmd, opts, args[0], env, args[1:])
			if err != nil {
				return err
			}
			return applyPlans(cmd, w, plans, w.Envs[0], wo)
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "target environment (required)")
	wo.register(cmd)
	return cmd
}

func newCheckCmd(opts *options) *cobra.Command {
	var env string
	cmd := &cobra.Command{
		Use:   "check <file> --env <env>",
		Short: "Fail if an environment has drifted from a YAML manifest (for CI)",
		Long: `Compares an environment with a manifest and exits with status 1 if any listed
flag differs. Use it in CI to make sure what's in Git is what's live.`,
		Example: `  flagferry check flags/production.yaml --env Production`,
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if env == "" {
				return errors.New("--env is required: which environment should be checked?")
			}
			plans, w, err := planFromFile(cmd, opts, args[0], env, args[1:])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			p := styles(out)
			writes, failures, held := printPlans(out, p, plans)
			fmt.Fprintln(out)
			if held > 0 {
				fmt.Fprintln(out, p.dim.Render(fmt.Sprintf("Not checked: %s in a running experiment, so Flagsmith manages its split for now.", plural(held, "flag"))))
			}
			switch {
			case failures > 0:
				return &exitError{code: ExitError, msg: fmt.Sprintf("%s in %s can't be compared", plural(failures, "flag"), args[0])}
			case writes > 0:
				return drift(p.warn.Render(fmt.Sprintf("⚠ %s in %s from %s.", differ(writes), w.Envs[0].Name, args[0])))
			}
			fmt.Fprintln(out, p.good.Render(fmt.Sprintf("✓ %s matches %s.", w.Envs[0].Name, args[0])))
			return nil
		},
	}
	cmd.Flags().StringVar(&env, "env", "", "environment to check (required)")
	return cmd
}

// planFromFile reads a manifest and plans applying it to env.
func planFromFile(cmd *cobra.Command, opts *options, path, env string, only []string) ([]*promote.Plan, *workspace.Workspace, error) {
	data, err := readFile(cmd, path)
	if err != nil {
		return nil, nil, err
	}
	file, err := manifest.Parse(data)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	flags, err := file.ToFlags()
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	w, err := opts.loadOnly(cmd.Context(), cmd.ErrOrStderr(), env)
	if err != nil {
		return nil, nil, err
	}
	target := w.Envs[0]

	keep := map[string]bool{}
	for _, f := range only {
		keep[f] = true
	}
	var plans []*promote.Plan
	for _, f := range flags {
		if len(keep) > 0 && !keep[f.Feature] {
			continue
		}
		plans = append(plans, promote.To(w, f, filepath.Base(path), target))
	}
	if len(keep) > 0 && len(plans) != len(keep) {
		return nil, nil, fmt.Errorf("%s doesn't contain all of: %v", path, only)
	}
	return plans, w, nil
}

func readFile(cmd *cobra.Command, path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(cmd.InOrStdin())
	}
	return os.ReadFile(path)
}
