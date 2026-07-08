package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/apply"
	"github.com/shpdnkti/tcr-cleaner/internal/artifact"
	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/jsonfile"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/planner"
	"github.com/shpdnkti/tcr-cleaner/internal/report"
	"github.com/shpdnkti/tcr-cleaner/internal/tcr"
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

type planDependencies struct {
	loadConfig  func(path string) (config.Config, error)
	newStore    func(cfg config.Config) (anyStore, error)
	newClient   func(cfg config.Config) (tcr.Client, error)
	build       func(ctx context.Context, cfg config.Config, whitelist model.Whitelist, charts []model.ChartVersion, now time.Time) (model.CleanupPlan, planner.DebugKept, error)
	writeJSON   func(path string, value any) error
	writeReport func(path string, plan model.CleanupPlan, debug planner.DebugKept) error
	now         func() time.Time
}

var planDeps = planDependencies{
	loadConfig: config.Load,
	newStore: func(config.Config) (anyStore, error) {
		return nil, errors.New("whitelist store adapter is not configured yet")
	},
	newClient: func(config.Config) (tcr.Client, error) {
		return nil, errors.New("tcr client adapter is not configured yet")
	},
	build:       planner.Build,
	writeJSON:   jsonfile.Write,
	writeReport: writeCleanupReport,
	now:         time.Now,
}

type applyDependencies struct {
	loadConfig  func(path string) (config.Config, error)
	readPlan    func(path string) (model.CleanupPlan, error)
	newStore    func(cfg config.Config) (anyStore, error)
	newClient   func(cfg config.Config) (tcr.Client, error)
	run         func(ctx context.Context, cfg config.Config, plan model.CleanupPlan, confirmPlanID string, whitelist model.Whitelist, tcrClient tcr.Client, now time.Time) (model.ApplyResult, error)
	writeJSON   func(path string, value any) error
	writeReport func(path string, result model.ApplyResult) error
	now         func() time.Time
}

var applyDeps = applyDependencies{
	loadConfig: config.Load,
	readPlan: func(path string) (model.CleanupPlan, error) {
		var plan model.CleanupPlan
		if err := jsonfile.Read(path, &plan); err != nil {
			return model.CleanupPlan{}, err
		}
		return plan, nil
	},
	newStore: func(config.Config) (anyStore, error) {
		return nil, errors.New("whitelist store adapter is not configured yet")
	},
	newClient: func(config.Config) (tcr.Client, error) {
		return nil, errors.New("tcr client adapter is not configured yet")
	},
	run:         apply.Run,
	writeJSON:   jsonfile.Write,
	writeReport: writeApplyReport,
	now:         time.Now,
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

func overridePlanDeps(deps planDependencies) func() {
	previous := planDeps
	planDeps = deps
	return func() {
		planDeps = previous
	}
}

func overrideApplyDeps(deps applyDependencies) func() {
	previous := applyDeps
	applyDeps = deps
	return func() {
		applyDeps = previous
	}
}

func Run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	return runWithVersionInfo(ctx, args, stdout, stderr, defaultVersionInfo)
}

func runWithVersionInfo(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer, info version.Info) int {
	_ = ctx
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: tcr-cleaner <version|validate-config|whitelist|plan|apply>")
		return 2
	}
	switch args[0] {
	case "version":
		if err := version.Write(stdout, info); err != nil {
			fmt.Fprintf(stderr, "write version: %v\n", err)
			return 1
		}
		return 0
	case "validate-config":
		return runValidateConfig(args[1:], stdout, stderr)
	case "whitelist":
		return runWhitelist(ctx, args[1:], stderr)
	case "plan":
		return runPlan(ctx, args[1:], stderr)
	case "apply":
		return runApply(ctx, args[1:], stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func runValidateConfig(args []string, stdout io.Writer, stderr io.Writer) int {
	flags := flag.NewFlagSet("validate-config", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var configPath string
	flags.StringVar(&configPath, "config", "", "config path")

	if err := flags.Parse(args); err != nil {
		return 2
	}
	if configPath == "" {
		fmt.Fprintln(stderr, "--config is required")
		return 2
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "config valid for %s\n", cfg.Environment)
	return 0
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

func runPlan(ctx context.Context, args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("plan", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var configPath string
	var outputPath string
	var reportPath string
	var debugKeptOutput string

	flags.StringVar(&configPath, "config", "", "config path")
	flags.StringVar(&outputPath, "output", "", "cleanup plan output path")
	flags.StringVar(&reportPath, "report", "", "cleanup report path")
	flags.StringVar(&debugKeptOutput, "debug-kept-output", "", "debug kept output path")

	if err := flags.Parse(args); err != nil {
		return 2
	}
	if configPath == "" || outputPath == "" || reportPath == "" {
		fmt.Fprintln(stderr, "--config, --output, and --report are required")
		return 2
	}

	cfg, err := planDeps.loadConfig(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	store, err := planDeps.newStore(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "build whitelist store: %v\n", err)
		return 1
	}
	whitelistData, err := store.GetLatest(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "fetch whitelist: %v\n", err)
		return 1
	}
	client, err := planDeps.newClient(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "build tcr client: %v\n", err)
		return 1
	}

	charts := make([]model.ChartVersion, 0)
	for _, repo := range cfg.SourceRepositories {
		repoCharts, listErr := client.ListChartVersions(ctx, repo.SourceNamespace, repo.SourceRepository)
		if listErr != nil {
			fmt.Fprintf(stderr, "list chart versions for %s/%s: %v\n", repo.SourceNamespace, repo.SourceRepository, listErr)
			return 1
		}
		charts = append(charts, repoCharts...)
	}

	plan, debug, err := planDeps.build(ctx, cfg, whitelistData, charts, planDeps.now())
	if err != nil {
		fmt.Fprintf(stderr, "build plan: %v\n", err)
		return 1
	}
	if err := planDeps.writeJSON(outputPath, plan); err != nil {
		fmt.Fprintf(stderr, "write cleanup plan: %v\n", err)
		return 1
	}
	if debugKeptOutput != "" {
		if err := planDeps.writeJSON(debugKeptOutput, debug); err != nil {
			fmt.Fprintf(stderr, "write debug kept output: %v\n", err)
			return 1
		}
	}
	if err := planDeps.writeReport(reportPath, plan, debug); err != nil {
		fmt.Fprintf(stderr, "write cleanup report: %v\n", err)
		return 1
	}
	return 0
}

func writeCleanupReport(path string, plan model.CleanupPlan, debug planner.DebugKept) error {
	data := []byte(report.Cleanup(plan, planner.ReportData{
		WhitelistedButAbsent: debug.WhitelistedButAbsent,
	}))
	return os.WriteFile(path, data, 0600)
}

func runApply(ctx context.Context, args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("apply", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var configPath string
	var planPath string
	var confirmPlanID string
	var reportPath string
	var resultPath string

	flags.StringVar(&configPath, "config", "", "config path")
	flags.StringVar(&planPath, "plan", "", "cleanup plan path")
	flags.StringVar(&confirmPlanID, "confirm-plan-id", "", "plan id confirmation")
	flags.StringVar(&reportPath, "report", "", "apply report path")
	flags.StringVar(&resultPath, "result", "", "apply result output path")

	if err := flags.Parse(args); err != nil {
		return 2
	}
	if configPath == "" || planPath == "" || confirmPlanID == "" || reportPath == "" || resultPath == "" {
		fmt.Fprintln(stderr, "--config, --plan, --confirm-plan-id, --report, and --result are required")
		return 2
	}

	cfg, err := applyDeps.loadConfig(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "load config: %v\n", err)
		return 2
	}
	plan, err := applyDeps.readPlan(planPath)
	if err != nil {
		fmt.Fprintf(stderr, "read cleanup plan: %v\n", err)
		return 1
	}
	store, err := applyDeps.newStore(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "build whitelist store: %v\n", err)
		return 1
	}
	whitelistData, err := store.GetLatest(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "fetch whitelist: %v\n", err)
		return 1
	}
	client, err := applyDeps.newClient(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "build tcr client: %v\n", err)
		return 1
	}

	result, runErr := applyDeps.run(ctx, cfg, plan, confirmPlanID, whitelistData, client, applyDeps.now())
	if err := applyDeps.writeJSON(resultPath, result); err != nil {
		fmt.Fprintf(stderr, "write apply result: %v\n", err)
		return 1
	}
	if err := applyDeps.writeReport(reportPath, result); err != nil {
		fmt.Fprintf(stderr, "write apply report: %v\n", err)
		return 1
	}
	if runErr != nil {
		fmt.Fprintf(stderr, "apply cleanup plan: %v\n", runErr)
		return 1
	}
	return 0
}

func writeApplyReport(path string, result model.ApplyResult) error {
	data := []byte(report.Apply(result))
	return os.WriteFile(path, data, 0600)
}
