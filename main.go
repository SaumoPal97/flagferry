// Command flagferry diffs and promotes Flagsmith feature flags between
// environments. See README.md.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/SaumoPal97/flagferry/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Execute(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
