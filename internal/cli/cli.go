package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/shpdnkti/tcr-cleaner/internal/artifact"
	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/jsonfile"
	"github.com/shpdnkti/tcr-cleaner/internal/version"
	"github.com/shpdnkti/tcr-cleaner/internal/whitelist"
)

var defaultVersionInfo = version.Info{
	Version:   "dev",
	Commit:    "unknown",
	BuildTime: "unknown",
}

type anyStore = artifact.Store

type whitelistAddDependencies struct {
	loadConfig func(path string) (config.Config, error)
	newStore   func(cfg config.Config) (anyStore, error)
	newChecker func(cfg config.Config) (whitelist.SourcePresenceChecker, error)
	add        func(ctx context.Context, cfg config.Config, store anyStore, checker whitelist.SourcePresenceChecker, request whitelist.AddRequest) (whitelist.Result, error)
	writeJSON  func(path string, value any) error
}

var whitelistAddDeps = whitelistAddDependencies{
	loadConfig: config.Load,
	newStore: func(config.Config) (anyStore, error) {
		return nil, errors.New("whitelist store adapter is not configured yet")
	},
	newChecker: func(config.Config) (whitelist.SourcePresenceChecker, error) {
		return nil, errors.New("source presence checker adapter is not configured yet")
	},
	add:       whitelist.Add,
	writeJSON: jsonfile.Write,
}

func SetVersionInfo(info version.Info) {
	defaultVersionInfo = info
}

func overrideWhitelistAddDeps(deps whitelistAddDependencies) func() {
	previous := whitelistAddDeps
	whitelistAddDeps = deps
	return func() {
		whitelistAddDeps = previous
	}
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
	case "whitelist":
		return runWhitelist(ctx, args[1:], stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func runWhitelist(ctx context.Context, args []string, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: tcr-cleaner whitelist add")
		return 2
	}
	switch args[0] {
	case "add":
		return runWhitelistAdd(ctx, args[1:], stderr)
	default:
		fmt.Fprintf(stderr, "unknown whitelist command %q\n", args[0])
		return 2
	}
}

func runWhitelistAdd(ctx context.Context, args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("whitelist add", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var configPath string
	var namespace string
	var repository string
	var chart string
	var versionValue string
	var source string
	var resultPath string
	var entriesPath string
	var commit string
	var operator string
	var reason string
	var ticketURL string
	var allowAbsent bool

	flags.StringVar(&configPath, "config", "", "config path")
	flags.StringVar(&namespace, "namespace", "", "source namespace")
	flags.StringVar(&repository, "repository", "", "source repository")
	flags.StringVar(&chart, "chart", "", "chart name")
	flags.StringVar(&versionValue, "version", "", "chart version")
	flags.StringVar(&source, "source", "", "registration source")
	flags.StringVar(&resultPath, "result", "", "result output path")
	flags.StringVar(&entriesPath, "entries", "", "batch entries json path")
	flags.StringVar(&commit, "commit", "", "source commit")
	flags.StringVar(&operator, "operator", "", "operator")
	flags.StringVar(&reason, "reason", "", "reason")
	flags.StringVar(&ticketURL, "ticket-url", "", "ticket url")
	flags.BoolVar(&allowAbsent, "allow-absent", false, "allow manual backfill without source presence")

	if err := flags.Parse(args); err != nil {
		return 2
	}
	if configPath == "" || source == "" || resultPath == "" {
		fmt.Fprintln(stderr, "--config, --source, and --result are required")
		return 2
	}

	var entries []whitelist.EntryRequest
	if entriesPath != "" {
		if namespace != "" || repository != "" || chart != "" || versionValue != "" {
			fmt.Fprintln(stderr, "use either --entries or single-entry flags")
			return 2
		}
		data, err := os.ReadFile(entriesPath)
		if err != nil {
			fmt.Fprintf(stderr, "read entries: %v\n", err)
			return 1
		}
		parsedEntries, err := whitelist.ParseBatchEntries(data)
		if err != nil {
			fmt.Fprintf(stderr, "parse entries: %v\n", err)
			return 1
		}
		entries = parsedEntries
	} else {
		if namespace == "" || repository == "" || chart == "" || versionValue == "" {
			fmt.Fprintln(stderr, "--namespace, --repository, --chart, and --version are required for single-entry mode")
			return 2
		}
		entries = []whitelist.EntryRequest{{
			SourceNamespace:  namespace,
			SourceRepository: repository,
			ChartName:        chart,
			ChartVersion:     versionValue,
			AllowAbsent:      allowAbsent,
		}}
	}

	cfg, err := whitelistAddDeps.loadConfig(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	store, err := whitelistAddDeps.newStore(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "build whitelist store: %v\n", err)
		return 1
	}
	checker, err := whitelistAddDeps.newChecker(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "build source presence checker: %v\n", err)
		return 1
	}

	result, err := whitelistAddDeps.add(ctx, cfg, store, checker, whitelist.AddRequest{
		Source:    source,
		Commit:    commit,
		Operator:  operator,
		Reason:    reason,
		TicketURL: ticketURL,
		Entries:   entries,
	})
	if err != nil {
		fmt.Fprintf(stderr, "whitelist add: %v\n", err)
		return 1
	}
	if err := whitelistAddDeps.writeJSON(resultPath, result); err != nil {
		fmt.Fprintf(stderr, "write result: %v\n", err)
		return 1
	}
	return 0
}
