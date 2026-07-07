package planner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

var shanghai = time.FixedZone("CST", 8*60*60)

func TestBuildKeepsWhitelistedSourceChartVersionByFullIdentity(t *testing.T) {
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, shanghai)
	cfg := testConfig()

	charts := append(oldChartSeries("stable-charts", "bk-foo", 11, now, 200, true), oldChartSeries("preview-charts", "bk-foo", 11, now, 200, true)...)
	whitelistData := model.Whitelist{
		SchemaVersion: 1,
		Environment:   cfg.Environment,
		Entries: []model.WhitelistEntry{
			{
				SourceIdentity: sourceID("stable-charts", "bk-foo", "01"),
			},
			{
				SourceIdentity: sourceID("preview-charts", "bk-missing", "9.9.9"),
			},
		},
	}

	plan, debug, err := Build(context.Background(), cfg, whitelistData, charts, now)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}

	if hasDeleteAction(plan.Actions, sourceID("stable-charts", "bk-foo", "01")) {
		t.Fatalf("expected whitelisted stable-charts/bk-foo:01 to be kept")
	}
	if !hasDeleteAction(plan.Actions, sourceID("preview-charts", "bk-foo", "01")) {
		t.Fatalf("expected preview-charts/bk-foo:01 to be delete candidate")
	}
	if reason := keptReason(debug, sourceID("stable-charts", "bk-foo", "01")); reason != "whitelist" {
		t.Fatalf("kept reason = %q, want whitelist", reason)
	}
	if len(debug.WhitelistedButAbsent) != 1 || debug.WhitelistedButAbsent[0].Key() != sourceID("preview-charts", "bk-missing", "9.9.9").Key() {
		t.Fatalf("WhitelistedButAbsent = %#v", debug.WhitelistedButAbsent)
	}
}

func TestBuildUsesPushedAtThenCreatedAtAndKeepsMissingTimestamps(t *testing.T) {
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, shanghai)
	cfg := testConfig()

	var charts []model.ChartVersion
	for i := 12; i >= 3; i-- {
		charts = append(charts, chartVersion("stable-charts", "bk-app", twoDigits(i), timePtr(now.AddDate(0, 0, -(100+i))), timePtr(now.AddDate(0, 0, -(100+i)))))
	}
	charts = append(charts,
		chartVersion("stable-charts", "bk-app", "02", timePtr(now.AddDate(0, 0, -200)), timePtr(now.AddDate(0, 0, -50))),
		chartVersion("stable-charts", "bk-app", "01", nil, timePtr(now.AddDate(0, 0, -210))),
		chartVersion("stable-charts", "bk-app", "00", nil, nil),
	)

	plan, debug, err := Build(context.Background(), cfg, model.Whitelist{}, charts, now)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}

	action02 := findDeleteAction(t, plan.Actions, sourceID("stable-charts", "bk-app", "02"))
	if action02.EffectiveTimestampSource != "pushed_at" {
		t.Fatalf("02 source = %q, want pushed_at", action02.EffectiveTimestampSource)
	}
	if action02.EffectiveTimestamp != now.AddDate(0, 0, -200).Format(time.RFC3339) {
		t.Fatalf("02 effective timestamp = %q", action02.EffectiveTimestamp)
	}

	action01 := findDeleteAction(t, plan.Actions, sourceID("stable-charts", "bk-app", "01"))
	if action01.EffectiveTimestampSource != "created_at" {
		t.Fatalf("01 source = %q, want created_at", action01.EffectiveTimestampSource)
	}
	if action01.EffectiveTimestamp != now.AddDate(0, 0, -210).Format(time.RFC3339) {
		t.Fatalf("01 effective timestamp = %q", action01.EffectiveTimestamp)
	}

	if hasDeleteAction(plan.Actions, sourceID("stable-charts", "bk-app", "00")) {
		t.Fatalf("expected missing timestamp chart version to be kept")
	}
	if reason := keptReason(debug, sourceID("stable-charts", "bk-app", "00")); reason != "missing_timestamp" {
		t.Fatalf("missing timestamp kept reason = %q", reason)
	}
}

func TestBuildKeepsLatestTenByTimestampThenChartVersion(t *testing.T) {
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, shanghai)
	cfg := testConfig()

	charts := equalTimestampSeries("stable-charts", "bk-foo", 12, now.AddDate(0, 0, -200))
	plan, _, err := Build(context.Background(), cfg, model.Whitelist{}, charts, now)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}

	if !hasDeleteAction(plan.Actions, sourceID("stable-charts", "bk-foo", "01")) {
		t.Fatalf("expected version 01 to fall outside latest 10")
	}
	if !hasDeleteAction(plan.Actions, sourceID("stable-charts", "bk-foo", "02")) {
		t.Fatalf("expected version 02 to fall outside latest 10")
	}
	if hasDeleteAction(plan.Actions, sourceID("stable-charts", "bk-foo", "03")) {
		t.Fatalf("expected version 03 to stay inside latest 10")
	}
}

func TestBuildCalculatesRepositoryDeleteLimitPerRepository(t *testing.T) {
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, shanghai)
	cfg := testConfig()
	cfg.Safety.MaxDeletePerRepository.MaxCount = 1
	cfg.Safety.MaxDeletePerRepository.MaxPercent = 100

	charts := append(oldChartSeries("stable-charts", "bk-foo", 11, now, 200, true), oldChartSeries("preview-charts", "bk-foo", 11, now, 200, true)...)
	plan, _, err := Build(context.Background(), cfg, model.Whitelist{}, charts, now)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}

	if len(plan.Summary.DeleteLimitsByRepository) != 2 {
		t.Fatalf("DeleteLimitsByRepository length = %d", len(plan.Summary.DeleteLimitsByRepository))
	}
	for _, check := range plan.Summary.DeleteLimitsByRepository {
		if !check.Passed || check.DeleteChartVersions != 1 {
			t.Fatalf("unexpected repository check %#v", check)
		}
	}
}

func TestBuildCalculatesChartDeleteLimitPerRepositoryAndChart(t *testing.T) {
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, shanghai)
	cfg := testConfig()
	cfg.Safety.MaxDeletePerChart.MaxCount = 1
	cfg.Safety.MaxDeletePerChart.MaxPercent = 100

	charts := append(oldChartSeries("stable-charts", "bk-foo", 11, now, 200, true), oldChartSeries("preview-charts", "bk-foo", 11, now, 200, true)...)
	plan, _, err := Build(context.Background(), cfg, model.Whitelist{}, charts, now)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}

	if len(plan.Summary.DeleteLimitsByChart) != 2 {
		t.Fatalf("DeleteLimitsByChart length = %d", len(plan.Summary.DeleteLimitsByChart))
	}
	for _, check := range plan.Summary.DeleteLimitsByChart {
		if !check.Passed || check.DeleteChartVersions != 1 {
			t.Fatalf("unexpected chart check %#v", check)
		}
	}
}

func TestBuildFailsWholePlanWhenDeleteLimitsAreExceeded(t *testing.T) {
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, shanghai)

	t.Run("repository limit", func(t *testing.T) {
		cfg := testConfig()
		cfg.Safety.MaxDeletePerRepository.MaxCount = 0
		cfg.Safety.MaxDeletePerRepository.MaxPercent = 100

		_, _, err := Build(context.Background(), cfg, model.Whitelist{}, oldChartSeries("stable-charts", "bk-foo", 11, now, 200, true), now)
		if err == nil || !strings.Contains(err.Error(), "repository delete limit exceeded") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("chart limit", func(t *testing.T) {
		cfg := testConfig()
		cfg.Safety.MaxDeletePerRepository.MaxCount = 100
		cfg.Safety.MaxDeletePerRepository.MaxPercent = 100
		cfg.Safety.MaxDeletePerChart.MaxCount = 0
		cfg.Safety.MaxDeletePerChart.MaxPercent = 100

		_, _, err := Build(context.Background(), cfg, model.Whitelist{}, oldChartSeries("stable-charts", "bk-foo", 11, now, 200, true), now)
		if err == nil || !strings.Contains(err.Error(), "chart delete limit exceeded") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestBuildReturnsNoOpPlanWhenNothingCanBeDeleted(t *testing.T) {
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, shanghai)
	cfg := testConfig()

	charts := []model.ChartVersion{
		chartVersion("stable-charts", "bk-foo", "01", timePtr(now.AddDate(0, 0, -5)), nil),
		chartVersion("preview-charts", "bk-bar", "01", timePtr(now.AddDate(0, 0, -6)), nil),
	}

	plan, _, err := Build(context.Background(), cfg, model.Whitelist{}, charts, now)
	if err != nil {
		t.Fatalf("Build returned error: %v", err)
	}
	if got := plan.Summary.DeleteChartVersions; got != 0 {
		t.Fatalf("DeleteChartVersions = %d, want 0", got)
	}
	if len(plan.Actions) != 0 {
		t.Fatalf("Actions = %#v, want none", plan.Actions)
	}
}

func testConfig() config.Config {
	return config.Config{
		SchemaVersion: 1,
		Environment:   "tcr-abc123",
		Registry: config.Registry{
			SourceName:       "tcr-gz",
			SourceInstanceID: "tcr-abc123",
		},
		SourceRepositories: []config.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
			{SourceNamespace: "blueking", SourceRepository: "preview-charts"},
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
}

func oldChartSeries(repository, chart string, count int, now time.Time, ageDays int, withCreated bool) []model.ChartVersion {
	versions := make([]model.ChartVersion, 0, count)
	for i := count; i >= 1; i-- {
		pushed := timePtr(now.AddDate(0, 0, -(ageDays + count - i)))
		var created *time.Time
		if withCreated {
			created = timePtr(now.AddDate(0, 0, -(ageDays + count - i + 1)))
		}
		versions = append(versions, chartVersion(repository, chart, twoDigits(i), pushed, created))
	}
	return versions
}

func equalTimestampSeries(repository, chart string, count int, pushedAt time.Time) []model.ChartVersion {
	versions := make([]model.ChartVersion, 0, count)
	for i := count; i >= 1; i-- {
		versions = append(versions, chartVersion(repository, chart, twoDigits(i), timePtr(pushedAt), timePtr(pushedAt)))
	}
	return versions
}

func chartVersion(repository, chart, version string, pushedAt, createdAt *time.Time) model.ChartVersion {
	return model.ChartVersion{
		SourceIdentity: sourceID(repository, chart, version),
		PushedAt:       pushedAt,
		CreatedAt:      createdAt,
	}
}

func sourceID(repository, chart, version string) model.SourceIdentity {
	return model.SourceIdentity{
		SourceInstanceID: "tcr-abc123",
		SourceNamespace:  "blueking",
		SourceRepository: repository,
		ChartName:        chart,
		ChartVersion:     version,
	}
}

func timePtr(value time.Time) *time.Time {
	return &value
}

func twoDigits(value int) string {
	if value < 10 {
		return "0" + string(rune('0'+value))
	}
	return string(rune('0'+value/10)) + string(rune('0'+value%10))
}

func hasDeleteAction(actions []model.PlanAction, id model.SourceIdentity) bool {
	for _, action := range actions {
		if action.Key() == id.Key() {
			return true
		}
	}
	return false
}

func findDeleteAction(t *testing.T, actions []model.PlanAction, id model.SourceIdentity) model.PlanAction {
	t.Helper()
	for _, action := range actions {
		if action.Key() == id.Key() {
			return action
		}
	}
	t.Fatalf("action for %s not found", id.Key())
	return model.PlanAction{}
}

func keptReason(debug DebugKept, id model.SourceIdentity) string {
	for _, entry := range debug.Kept {
		if entry.Key() == id.Key() {
			return entry.Reason
		}
	}
	return ""
}
