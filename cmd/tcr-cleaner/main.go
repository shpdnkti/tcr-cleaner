package main

import (
	"context"
	"os"

	"github.com/shpdnkti/tcr-cleaner/internal/cli"
	"github.com/shpdnkti/tcr-cleaner/internal/version"
)

var (
	versionValue = "dev"
	commitValue  = "unknown"
	buildTime    = "unknown"
)

func main() {
	code := cli.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, cli.Deps{
		Version: version.Info{
			Version:   versionValue,
			Commit:    commitValue,
			BuildTime: buildTime,
		},
	})
	os.Exit(code)
}
