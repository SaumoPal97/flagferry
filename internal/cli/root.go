// Package cli wires flagferry's commands together.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitDrift = 1 // differences found (with --fail-on-drift)
	ExitError = 2
)

// ExitError carries a specific process exit code.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// Drift returns the error used when --fail-on-drift finds differences.
func drift(msg string) error { return &exitError{code: ExitDrift, msg: msg} }

// version is set at build time with -ldflags "-X .../cli.version=v1.2.3".
var version = "dev"

type options struct {
	apiURL  string
	apiKey  string
	project string
	envs    []string
	noColor bool
}

// Execute runs the CLI and returns the process exit code.
func Execute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	root := newRoot(stdout, stderr) //nolint:contextcheck // cobra hands ctx to commands via ExecuteContext
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	var ee *exitError
	if errors.As(err, &ee) {
		if ee.msg != "" {
			fmt.Fprintln(stderr, ee.msg)
		}
		return ee.code
	}
	fmt.Fprintln(stderr, styles(stderr).bad.Render("error:"), err)
	return ExitError
}

func newRoot(stdout, stderr io.Writer) *cobra.Command {
	opts := &options{}
	root := &cobra.Command{
		Use:   "flagferry",
		Short: "Diff and promote Flagsmith flags between environments",
		Long: `flagferry compares feature flags across the environments of a Flagsmith
project and copies a flag's full configuration — value, on/off, A/B weights
and segment overrides — from one environment to another.

Run without a command to open the interactive view.

Configuration (flags or environment variables, same names as the official CLI):
  --api-url   FLAGSMITH_API_URL   default http://localhost:8000
  --api-key   FLAGSMITH_API_KEY   an organisation Admin API key`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PersistentPreRun: func(*cobra.Command, []string) {
			if opts.noColor {
				os.Setenv("NO_COLOR", "1")
			}
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !isTTY(stdout) {
				return cmd.Help()
			}
			return runUI(cmd.Context(), opts)
		},
	}
	root.SetOut(stdout)
	root.SetErr(stderr)

	pf := root.PersistentFlags()
	// Defaults are resolved from the environment at run time (see resolve), never
	// shown as flag defaults: --help must not print the API key.
	pf.StringVar(&opts.apiURL, "api-url", "", "Flagsmith URL (env FLAGSMITH_API_URL, default "+flagsmith.DefaultBaseURL+")")
	pf.StringVar(&opts.apiKey, "api-key", "", "organisation Admin API key (env FLAGSMITH_API_KEY)")
	pf.StringVarP(&opts.project, "project", "p", "", "project name or id; optional if the key sees one project (env FLAGFERRY_PROJECT)")
	pf.StringSliceVarP(&opts.envs, "envs", "e", nil, "environments to show, in order (default: all, oldest first)")
	pf.BoolVar(&opts.noColor, "no-color", os.Getenv("NO_COLOR") != "", "disable colours")

	root.AddCommand(
		newDiffCmd(opts),
		newPromoteCmd(opts),
		newExportCmd(opts),
		newImportCmd(opts),
		newCheckCmd(opts),
		newUICmd(opts),
	)
	return root
}

// resolve fills unset options from environment variables.
func (o *options) resolve() {
	if o.apiURL == "" {
		o.apiURL = os.Getenv("FLAGSMITH_API_URL")
	}
	if o.apiKey == "" {
		o.apiKey = os.Getenv("FLAGSMITH_API_KEY")
	}
	if o.project == "" {
		o.project = os.Getenv("FLAGFERRY_PROJECT")
	}
}

// open connects and loads the project's catalog (not the flags).
func (o *options) open(ctx context.Context) (*workspace.Workspace, error) {
	o.resolve()
	client, err := flagsmith.New(o.apiURL, o.apiKey, flagsmith.WithUserAgent("flagferry/"+version))
	if err != nil {
		return nil, err
	}
	w, err := workspace.Open(ctx, client, o.project)
	if err != nil {
		return nil, err
	}
	if err := w.SelectEnvs(o.envs); err != nil {
		return nil, err
	}
	return w, nil
}

// load opens the workspace and fetches every flag, showing progress on a TTY.
func (o *options) load(ctx context.Context, stderr io.Writer) (*workspace.Workspace, error) {
	w, err := o.open(ctx)
	if err != nil {
		return nil, err
	}
	return w, loadWithProgress(ctx, w, stderr)
}

// loadWithProgress fetches every selected flag, with a counter on a TTY.
func loadWithProgress(ctx context.Context, w *workspace.Workspace, stderr io.Writer) error {
	tty := isTTY(stderr)
	err := w.LoadFlags(ctx, func(done, total int) {
		if tty {
			fmt.Fprintf(stderr, "\rLoading flags… %d/%d", done, total)
		}
	})
	if tty {
		fmt.Fprint(stderr, "\r\033[K")
	}
	return err
}

// resolveFeatures validates feature names against the project.
func resolveFeatures(w *workspace.Workspace, names []string) ([]string, error) {
	if len(names) == 0 {
		return w.FeatureNames(), nil
	}
	var unknown []string
	for _, n := range names {
		if _, ok := w.Catalog.Feature(n); !ok {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown feature(s) in project %q: %s", w.Catalog.Project.Name, strings.Join(unknown, ", "))
	}
	return names, nil
}

func isTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}
