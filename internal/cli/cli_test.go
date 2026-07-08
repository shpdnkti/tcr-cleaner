package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/planner"
	"github.com/shpdnkti/tcr-cleaner/internal/tcr"
	"github.com/shpdnkti/tcr-cleaner/internal/whitelist"
)

func TestRunWhitelistAddSingleEntry(t *testing.T) {
	cfg := config.Config{
		Environment: "tcr-abc123",
		Registry: config.Registry{
			SourceInstanceID: "tcr-abc123",
		},
	}

	var gotRequest whitelist.AddRequest
	var gotResultPath string

	restore := overrideWhitelistAddDeps(whitelistAddDependencies{
		loadConfig: func(path string) (config.Config, error) {
			if path != "config/tcr-abc123.yaml" {
				t.Fatalf("config path = %q", path)
			}
			return cfg, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return whitelistStoreStub{
				latest: model.Whitelist{
					SchemaVersion: 1,
					Environment:   "tcr-abc123",
				},
			}, nil
		},
		newChecker: func(config.Config) (whitelist.SourcePresenceChecker, error) {
			return noopChecker{}, nil
		},
		add: func(_ context.Context, _ config.Config, _ anyStore, _ whitelist.SourcePresenceChecker, request whitelist.AddRequest) (whitelist.Result, error) {
			gotRequest = request
			return whitelist.Result{
				SchemaVersion: 1,
				Environment:   "tcr-abc123",
			}, nil
		},
		writeJSON: func(path string, value any) error {
			gotResultPath = path
			if result, ok := value.(whitelist.Result); !ok || result.SchemaVersion != 1 {
				t.Fatalf("unexpected result payload %#v", value)
			}
			return nil
		},
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"whitelist", "add",
		"--config", "config/tcr-abc123.yaml",
		"--namespace", "blueking",
		"--repository", "stable-charts",
		"--chart", "bk-foo",
		"--version", "1.2.3",
		"--source", "release-ci",
		"--commit", "abc123",
		"--result", "whitelist-add-result.json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run code = %d, stderr = %q", code, stderr.String())
	}
	if got, want := gotResultPath, "whitelist-add-result.json"; got != want {
		t.Fatalf("result path = %q, want %q", got, want)
	}
	wantRequest := whitelist.AddRequest{
		Source: "release-ci",
		Commit: "abc123",
		Entries: []whitelist.EntryRequest{{
			SourceNamespace:  "blueking",
			SourceRepository: "stable-charts",
			ChartName:        "bk-foo",
			ChartVersion:     "1.2.3",
		}},
	}
	if !reflect.DeepEqual(gotRequest, wantRequest) {
		t.Fatalf("request = %#v, want %#v", gotRequest, wantRequest)
	}
}

func TestRunValidateConfigLoadsConfigWithoutProviderAdapters(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := Run(context.Background(), []string{
		"validate-config",
		"--config", "../../config/tcr-abc123.yaml",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run code = %d, stderr = %q", code, stderr.String())
	}
	if got := stdout.String(); !strings.Contains(got, "config valid for tcr-abc123") {
		t.Fatalf("stdout = %q", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunValidateConfigRejectsInvalidConfig(t *testing.T) {
	path := t.TempDir() + "/invalid.yaml"
	if err := os.WriteFile(path, []byte("config_schema_version: 2\n"), 0600); err != nil {
		t.Fatalf("write invalid config: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := Run(context.Background(), []string{
		"validate-config",
		"--config", path,
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("Run code = %d, want 1", code)
	}
	if got := stderr.String(); !strings.Contains(got, "config_schema_version must be 1") {
		t.Fatalf("stderr = %q", got)
	}
}

func TestRunWhitelistAddRejectsAllowAbsentOutsideManualBackfill(t *testing.T) {
	cfg := config.Config{
		Environment: "tcr-abc123",
		Registry: config.Registry{
			SourceInstanceID: "tcr-abc123",
		},
		SourceRepositories: []config.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
		},
		WhitelistStore: config.WhitelistStore{
			HistoryPrefix: "whitelist/tcr-abc123/history/",
		},
	}

	restore := overrideWhitelistAddDeps(whitelistAddDependencies{
		loadConfig: func(string) (config.Config, error) {
			return cfg, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return noopStore{}, nil
		},
		newChecker: func(config.Config) (whitelist.SourcePresenceChecker, error) {
			return noopChecker{}, nil
		},
		add:       whitelist.Add,
		writeJSON: func(string, any) error { return nil },
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"whitelist", "add",
		"--config", "config/tcr-abc123.yaml",
		"--namespace", "blueking",
		"--repository", "stable-charts",
		"--chart", "bk-foo",
		"--version", "1.2.3",
		"--source", "release-ci",
		"--allow-absent",
		"--result", "whitelist-add-result.json",
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("Run code = %d, want 1, stderr = %q", code, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "allow_absent is only supported for manual-backfill") {
		t.Fatalf("stderr = %q", got)
	}
}

func TestRunPlanBuildsCleanupPlanWithInjectedAdapters(t *testing.T) {
	cfg := config.Config{
		Environment: "tcr-abc123",
		Registry: config.Registry{
			SourceName:       "tcr-gz",
			SourceInstanceID: "tcr-abc123",
		},
		SourceRepositories: []config.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
		},
		Retention: config.Retention{
			RecentDays:        90,
			MinLatestPerChart: 10,
		},
		Safety: config.Safety{
			MaxDeletePerRepository: config.DeleteLimit{
				MaxCount:   200,
				MaxPercent: 20,
			},
			MaxDeletePerChart: config.DeleteLimit{
				MaxCount:   10,
				MaxPercent: 30,
			},
		},
		Plan: config.Plan{
			ExpiresAfterHours: 24,
		},
	}
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))

	var wrotePlan model.CleanupPlan
	var wroteDebug planner.DebugKept
	var gotReportPath string

	restore := overridePlanDeps(planDependencies{
		loadConfig: func(path string) (config.Config, error) {
			if path != "config/tcr-abc123.yaml" {
				t.Fatalf("config path = %q", path)
			}
			return cfg, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return whitelistStoreStub{
				latest: model.Whitelist{
					SchemaVersion: 1,
					Environment:   "tcr-abc123",
				},
			}, nil
		},
		newClient: func(config.Config) (tcr.Client, error) {
			return fakePlanClient{
				charts: map[string][]model.ChartVersion{
					"blueking/stable-charts": oldPlanChartSeries("stable-charts", "bk-foo", 11, now, 200),
				},
			}, nil
		},
		build: planner.Build,
		writeJSON: func(path string, value any) error {
			switch path {
			case "cleanup-plan.json":
				planValue, ok := value.(model.CleanupPlan)
				if !ok {
					t.Fatalf("unexpected plan payload %#v", value)
				}
				wrotePlan = planValue
			case "kept.json":
				debugValue, ok := value.(planner.DebugKept)
				if !ok {
					t.Fatalf("unexpected debug payload %#v", value)
				}
				wroteDebug = debugValue
			default:
				t.Fatalf("unexpected write path %q", path)
			}
			return nil
		},
		writeReport: func(path string, plan model.CleanupPlan, debug planner.DebugKept) error {
			gotReportPath = path
			if plan.PlanID == "" {
				t.Fatalf("plan id should not be empty")
			}
			if len(debug.Kept) == 0 {
				t.Fatalf("debug kept entries should not be empty")
			}
			return nil
		},
		now: func() time.Time { return now },
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"plan",
		"--config", "config/tcr-abc123.yaml",
		"--output", "cleanup-plan.json",
		"--report", "cleanup-report.md",
		"--debug-kept-output", "kept.json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run code = %d, stderr = %q", code, stderr.String())
	}
	if gotReportPath != "cleanup-report.md" {
		t.Fatalf("report path = %q", gotReportPath)
	}
	if wrotePlan.SchemaVersion != 1 {
		t.Fatalf("plan schema version = %d", wrotePlan.SchemaVersion)
	}
	if wrotePlan.PlanID != "20260707-100000-tcr-abc123" {
		t.Fatalf("plan id = %q", wrotePlan.PlanID)
	}
	if len(wrotePlan.Actions) != 1 {
		t.Fatalf("delete actions = %#v", wrotePlan.Actions)
	}
	if len(wroteDebug.Kept) != 10 {
		t.Fatalf("kept entries = %d", len(wroteDebug.Kept))
	}
}

func TestRunPlanReportIncludesPlannerDetails(t *testing.T) {
	reportPath := t.TempDir() + "/cleanup-report.md"
	outputPath := t.TempDir() + "/cleanup-plan.json"
	originalPlanDeps := planDeps

	restore := overridePlanDeps(planDependencies{
		loadConfig: func(string) (config.Config, error) {
			return config.Config{
				Environment: "tcr-abc123",
				Registry: config.Registry{
					SourceName:       "tcr-gz",
					SourceInstanceID: "tcr-abc123",
				},
				SourceRepositories: []config.SourceRepository{
					{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
				},
			}, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return noopStore{}, nil
		},
		newClient: func(config.Config) (tcr.Client, error) {
			return fakePlanClient{}, nil
		},
		build: func(context.Context, config.Config, model.Whitelist, []model.ChartVersion, time.Time) (model.CleanupPlan, planner.DebugKept, error) {
			return model.CleanupPlan{
					SchemaVersion:    1,
					PlanID:           "20260707-100000-tcr-abc123",
					Environment:      "tcr-abc123",
					CreatedAt:        "2026-07-07T10:00:00+08:00",
					ExpiresAt:        "2026-07-08T10:00:00+08:00",
					SourceInstanceID: "tcr-abc123",
					SourceName:       "tcr-gz",
					SourceRepositories: []model.SourceRepository{
						{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
					},
					ImageCleanup: "deferred",
					Summary: model.PlanSummary{
						TotalChartVersions:  11,
						DeleteChartVersions: 1,
						DeleteLimitsByRepository: []model.RepositoryLimitCheck{{
							SourceNamespace:      "blueking",
							SourceRepository:     "stable-charts",
							ScannedChartVersions: 11,
							DeleteChartVersions:  1,
							MaxCount:             200,
							MaxPercent:           20,
							Passed:               true,
						}},
						DeleteLimitsByChart: []model.ChartLimitCheck{{
							SourceNamespace:      "blueking",
							SourceRepository:     "stable-charts",
							ChartName:            "bk-foo",
							ScannedChartVersions: 11,
							DeleteChartVersions:  1,
							MaxCount:             10,
							MaxPercent:           30,
							Passed:               true,
						}},
					},
					Actions: []model.PlanAction{{
						Action: "delete_chart_version",
						SourceIdentity: model.SourceIdentity{
							SourceInstanceID: "tcr-abc123",
							SourceNamespace:  "blueking",
							SourceRepository: "stable-charts",
							ChartName:        "bk-foo",
							ChartVersion:     "1.2.3",
						},
						EffectiveTimestamp:       "2026-02-01T12:00:00+08:00",
						EffectiveTimestampSource: "pushed_at",
						Reason:                   "older_than_90_days_and_not_latest_10_and_not_whitelisted",
						ImageCleanup:             "deferred",
					}},
				}, planner.DebugKept{
					ReportData: planner.ReportData{
						WhitelistedButAbsent: []model.SourceIdentity{{
							SourceInstanceID: "tcr-abc123",
							SourceNamespace:  "blueking",
							SourceRepository: "stable-charts",
							ChartName:        "bk-missing",
							ChartVersion:     "9.9.9",
						}},
					},
				}, nil
		},
		writeJSON:   originalPlanDeps.writeJSON,
		writeReport: originalPlanDeps.writeReport,
		now: func() time.Time {
			return time.Date(2026, 7, 7, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))
		},
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"plan",
		"--config", "config/tcr-abc123.yaml",
		"--output", outputPath,
		"--report", reportPath,
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run code = %d, stderr = %q", code, stderr.String())
	}

	reportBytes, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	report := string(reportBytes)
	for _, want := range []string{
		"# Cleanup Report",
		"20260707-100000-tcr-abc123",
		"tcr-gz",
		"blueking/stable-charts",
		"## Deletions",
		"#### bk-foo",
		"| blueking | stable-charts | bk-foo | 1.2.3 |",
		"2026-02-01T12:00:00+08:00",
		"pushed_at",
		"older_than_90_days_and_not_latest_10_and_not_whitelisted",
		"whitelisted_but_absent",
		"bk-missing",
		"Plan Expiration",
		"2026-07-08T10:00:00+08:00",
		"Image deletion is deferred.",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("report missing %q\nreport:\n%s", want, report)
		}
	}
}

func TestRunApplyRequiresConfirmPlanID(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := Run(context.Background(), []string{
		"apply",
		"--config", "config/tcr-abc123.yaml",
		"--plan", "cleanup-plan.json",
		"--report", "cleanup-apply-report.md",
		"--result", "cleanup-apply-result.json",
	}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("Run code = %d, want 2, stderr = %q", code, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "--config, --plan, --confirm-plan-id, --report, and --result are required") {
		t.Fatalf("stderr = %q", got)
	}
}

func TestRunApplyWritesResultAndReport(t *testing.T) {
	cfg := config.Config{
		Environment: "tcr-abc123",
		Registry: config.Registry{
			SourceInstanceID: "tcr-abc123",
		},
	}
	plan := model.CleanupPlan{
		SchemaVersion:    1,
		PlanID:           "20260707-100000-tcr-abc123",
		Environment:      "tcr-abc123",
		ExpiresAt:        "2026-07-08T10:00:00+08:00",
		SourceInstanceID: "tcr-abc123",
	}
	result := model.ApplyResult{
		SchemaVersion: 1,
		Environment:   "tcr-abc123",
		PlanID:        plan.PlanID,
		Deleted: []model.ApplyEntry{{
			SourceIdentity: model.SourceIdentity{
				SourceInstanceID: "tcr-abc123",
				SourceNamespace:  "blueking",
				SourceRepository: "stable-charts",
				ChartName:        "bk-app",
				ChartVersion:     "1.0.0",
			},
			Status: "deleted",
		}},
	}

	var wroteResult model.ApplyResult
	var gotReportPath string
	var reportValue model.ApplyResult
	var gotConfirmPlanID string
	var gotWhitelist model.Whitelist

	restore := overrideApplyDeps(applyDependencies{
		loadConfig: func(path string) (config.Config, error) {
			if path != "config/tcr-abc123.yaml" {
				t.Fatalf("config path = %q", path)
			}
			return cfg, nil
		},
		readPlan: func(path string) (model.CleanupPlan, error) {
			if path != "cleanup-plan.json" {
				t.Fatalf("plan path = %q", path)
			}
			return plan, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return whitelistStoreStub{
				latest: model.Whitelist{
					SchemaVersion: 1,
					Environment:   "tcr-abc123",
				},
			}, nil
		},
		newClient: func(config.Config) (tcr.Client, error) {
			return fakePlanClient{}, nil
		},
		run: func(_ context.Context, _ config.Config, gotPlan model.CleanupPlan, confirmPlanID string, whitelist model.Whitelist, _ tcr.Client, _ time.Time) (model.ApplyResult, error) {
			if !reflect.DeepEqual(gotPlan, plan) {
				t.Fatalf("plan = %#v, want %#v", gotPlan, plan)
			}
			gotConfirmPlanID = confirmPlanID
			gotWhitelist = whitelist
			return result, nil
		},
		writeJSON: func(path string, value any) error {
			if path != "cleanup-apply-result.json" {
				t.Fatalf("result path = %q", path)
			}
			got, ok := value.(model.ApplyResult)
			if !ok {
				t.Fatalf("unexpected value %#v", value)
			}
			wroteResult = got
			return nil
		},
		writeReport: func(path string, got model.ApplyResult) error {
			gotReportPath = path
			reportValue = got
			return nil
		},
		now: func() time.Time {
			return time.Date(2026, 7, 7, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))
		},
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"apply",
		"--config", "config/tcr-abc123.yaml",
		"--plan", "cleanup-plan.json",
		"--confirm-plan-id", plan.PlanID,
		"--report", "cleanup-apply-report.md",
		"--result", "cleanup-apply-result.json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run code = %d, stderr = %q", code, stderr.String())
	}
	if gotConfirmPlanID != plan.PlanID {
		t.Fatalf("confirm plan id = %q", gotConfirmPlanID)
	}
	if gotWhitelist.Environment != "tcr-abc123" {
		t.Fatalf("whitelist = %#v", gotWhitelist)
	}
	if !reflect.DeepEqual(wroteResult, result) {
		t.Fatalf("result = %#v, want %#v", wroteResult, result)
	}
	if gotReportPath != "cleanup-apply-report.md" {
		t.Fatalf("report path = %q", gotReportPath)
	}
	if !reflect.DeepEqual(reportValue, result) {
		t.Fatalf("report value = %#v, want %#v", reportValue, result)
	}
}

func TestRunApplyReturnsRuntimeFailureCode(t *testing.T) {
	partial := model.ApplyResult{
		SchemaVersion: 1,
		Environment:   "tcr-abc123",
		PlanID:        "20260707-100000-tcr-abc123",
		Failed: []model.ApplyEntry{{
			SourceIdentity: model.SourceIdentity{
				SourceInstanceID: "tcr-abc123",
				SourceNamespace:  "blueking",
				SourceRepository: "stable-charts",
				ChartName:        "bk-app",
				ChartVersion:     "1.0.0",
			},
			Status:  "failed_delete",
			Message: "boom",
		}},
	}
	var wroteResult model.ApplyResult
	var wroteReport model.ApplyResult

	restore := overrideApplyDeps(applyDependencies{
		loadConfig: func(string) (config.Config, error) {
			return config.Config{
				Environment: "tcr-abc123",
				Registry: config.Registry{
					SourceInstanceID: "tcr-abc123",
				},
			}, nil
		},
		readPlan: func(string) (model.CleanupPlan, error) {
			return model.CleanupPlan{
				SchemaVersion:    1,
				PlanID:           "20260707-100000-tcr-abc123",
				Environment:      "tcr-abc123",
				ExpiresAt:        "2026-07-08T10:00:00+08:00",
				SourceInstanceID: "tcr-abc123",
			}, nil
		},
		newStore: func(config.Config) (anyStore, error) {
			return whitelistStoreStub{
				latest: model.Whitelist{
					SchemaVersion: 1,
					Environment:   "tcr-abc123",
				},
			}, nil
		},
		newClient: func(config.Config) (tcr.Client, error) {
			return fakePlanClient{}, nil
		},
		run: func(context.Context, config.Config, model.CleanupPlan, string, model.Whitelist, tcr.Client, time.Time) (model.ApplyResult, error) {
			return partial, errors.New("boom")
		},
		writeJSON: func(_ string, value any) error {
			got, ok := value.(model.ApplyResult)
			if !ok {
				t.Fatalf("unexpected value %#v", value)
			}
			wroteResult = got
			return nil
		},
		writeReport: func(_ string, got model.ApplyResult) error {
			wroteReport = got
			return nil
		},
		now: time.Now,
	})
	defer restore()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"apply",
		"--config", "config/tcr-abc123.yaml",
		"--plan", "cleanup-plan.json",
		"--confirm-plan-id", "20260707-100000-tcr-abc123",
		"--report", "cleanup-apply-report.md",
		"--result", "cleanup-apply-result.json",
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("Run code = %d, want 1, stderr = %q", code, stderr.String())
	}
	if got := stderr.String(); !strings.Contains(got, "apply cleanup plan: boom") {
		t.Fatalf("stderr = %q", got)
	}
	if !reflect.DeepEqual(wroteResult, partial) {
		t.Fatalf("result = %#v, want %#v", wroteResult, partial)
	}
	if !reflect.DeepEqual(wroteReport, partial) {
		t.Fatalf("report = %#v, want %#v", wroteReport, partial)
	}
}

type noopStore struct{}

func (noopStore) GetLatest(context.Context) (model.Whitelist, error) {
	return model.Whitelist{}, nil
}

func (noopStore) PutHistory(context.Context, string, model.Whitelist) error {
	return nil
}

func (noopStore) PutLatest(context.Context, model.Whitelist) error {
	return nil
}

func (noopStore) VerifyLatestContains(context.Context, []model.SourceIdentity) error {
	return nil
}

type whitelistStoreStub struct {
	latest model.Whitelist
}

func (s whitelistStoreStub) GetLatest(context.Context) (model.Whitelist, error) {
	return s.latest, nil
}

func (whitelistStoreStub) PutHistory(context.Context, string, model.Whitelist) error {
	return nil
}

func (whitelistStoreStub) PutLatest(context.Context, model.Whitelist) error {
	return nil
}

func (whitelistStoreStub) VerifyLatestContains(context.Context, []model.SourceIdentity) error {
	return nil
}

type noopChecker struct{}

func (noopChecker) Exists(context.Context, model.SourceIdentity) (bool, error) {
	return true, nil
}

type fakePlanClient struct {
	charts map[string][]model.ChartVersion
}

func (f fakePlanClient) ListChartVersions(_ context.Context, namespace string, repository string) ([]model.ChartVersion, error) {
	return f.charts[namespace+"/"+repository], nil
}

func (fakePlanClient) Exists(context.Context, model.SourceIdentity) (bool, error) {
	return true, nil
}

func (fakePlanClient) Delete(context.Context, model.SourceIdentity) (tcr.DeleteResult, error) {
	return tcr.DeleteResult{}, nil
}

func oldPlanChartSeries(repository, chart string, count int, now time.Time, ageDays int) []model.ChartVersion {
	versions := make([]model.ChartVersion, 0, count)
	for i := count; i >= 1; i-- {
		pushedAt := now.AddDate(0, 0, -(ageDays + count - i))
		versions = append(versions, model.ChartVersion{
			SourceIdentity: model.SourceIdentity{
				SourceInstanceID: "tcr-abc123",
				SourceNamespace:  "blueking",
				SourceRepository: repository,
				ChartName:        chart,
				ChartVersion:     twoDigitVersion(i),
			},
			PushedAt: &pushedAt,
		})
	}
	return versions
}

func twoDigitVersion(value int) string {
	if value < 10 {
		return "0" + string(rune('0'+value))
	}
	return string(rune('0'+value/10)) + string(rune('0'+value%10))
}
