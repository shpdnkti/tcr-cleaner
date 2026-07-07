package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/shpdnkti/tcr-cleaner/internal/version"
)

type Deps struct {
	Version version.Info
}

func Run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer, deps Deps) int {
	_ = ctx
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: tcr-cleaner <version|whitelist|plan|apply>")
		return 2
	}
	switch args[0] {
	case "version":
		if err := version.Write(stdout, deps.Version); err != nil {
			fmt.Fprintf(stderr, "write version: %v\n", err)
			return 1
		}
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}
