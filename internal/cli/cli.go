package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/shpdnkti/tcr-cleaner/internal/version"
)

var defaultVersionInfo = version.Info{
	Version:   "dev",
	Commit:    "unknown",
	BuildTime: "unknown",
}

func SetVersionInfo(info version.Info) {
	defaultVersionInfo = info
}

func Run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	return runWithVersionInfo(ctx, args, stdout, stderr, defaultVersionInfo)
}

func runWithVersionInfo(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer, info version.Info) int {
	_ = ctx
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: tcr-cleaner <version|whitelist|plan|apply>")
		return 2
	}
	switch args[0] {
	case "version":
		if err := version.Write(stdout, info); err != nil {
			fmt.Fprintf(stderr, "write version: %v\n", err)
			return 1
		}
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}
