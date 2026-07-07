package report

import (
	"strings"
	"testing"

	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/planner"
)

func TestCleanupIncludesMarkdownSectionsAndDeterministicGrouping(t *testing.T) {
	plan := model.CleanupPlan{
		SchemaVersion:    1,
		PlanID:           "20260707-100000-tcr-abc123",
		Environment:      "tcr-abc123",
		CreatedAt:        "2026-07-07T10:00:00+08:00",
		ExpiresAt:        "2026-07-08T10:00:00+08:00",
		SourceInstanceID: "tcr-abc123",
		SourceName:       "tcr-gz",
		SourceRepositories: []model.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
			{SourceNamespace: "blueking", SourceRepository: "zero-delete-charts"},
			{SourceNamespace: "bk-devops", SourceRepository: "preview-charts"},
		},
		CleanupTarget:  "source_chart_versions",
		TargetDeletion: "delete_event_synchronization",
		ImageCleanup:   "deferred",
		Summary: model.PlanSummary{
			TotalChartVersions:          19,
			DeleteChartVersions:         4,
			ProtectedByWhitelist:        3,
			ProtectedByRecentDays:       8,
			ProtectedByLatestPerChart:   2,
			ProtectedByMissingTimestamp: 2,
		},
		Actions: []model.PlanAction{
			{
				Action: "delete_chart_version",
				SourceIdentity: model.SourceIdentity{
					SourceInstanceID: "tcr-abc123",
					SourceNamespace:  "blueking",
					SourceRepository: "stable-charts",
					ChartName:        "bk-app",
					ChartVersion:     "0.9.0",
				},
				EffectiveTimestamp:       "2026-01-02T09:00:00+08:00",
				EffectiveTimestampSource: "created_at",
				Reason:                   "older_than_90_days_and_not_latest_10_and_not_whitelisted",
				ImageCleanup:             "deferred",
			},
			{
				Action: "delete_chart_version",
				SourceIdentity: model.SourceIdentity{
					SourceInstanceID: "tcr-abc123",
					SourceNamespace:  "bk-devops",
					SourceRepository: "preview-charts",
					ChartName:        "bk-app",
					ChartVersion:     "1.0.1",
				},
				EffectiveTimestamp:       "2026-01-03T09:00:00+08:00",
				EffectiveTimestampSource: "pushed_at",
				Reason:                   "older_than_90_days_and_not_latest_10_and_not_whitelisted",
				ImageCleanup:             "deferred",
			},
			{
				Action: "delete_chart_version",
				SourceIdentity: model.SourceIdentity{
					SourceInstanceID: "tcr-abc123",
					SourceNamespace:  "blueking",
					SourceRepository: "stable-charts",
					ChartName:        "bk-app",
					ChartVersion:     "1.0.0",
				},
				EffectiveTimestamp:       "2026-01-04T09:00:00+08:00",
				EffectiveTimestampSource: "pushed_at",
				Reason:                   "older_than_90_days_and_not_latest_10_and_not_whitelisted",
				ImageCleanup:             "deferred",
			},
			{
				Action: "delete_chart_version",
				SourceIdentity: model.SourceIdentity{
					SourceInstanceID: "tcr-abc123",
					SourceNamespace:  "blueking",
					SourceRepository: "stable-charts",
					ChartName:        "bk-foo",
					ChartVersion:     "2.0.0",
				},
				EffectiveTimestamp:       "2026-01-01T09:00:00+08:00",
				EffectiveTimestampSource: "pushed_at",
				Reason:                   "older_than_90_days_and_not_latest_10_and_not_whitelisted",
				ImageCleanup:             "deferred",
			},
		},
	}
	reportData := planner.ReportData{
		WhitelistedButAbsent: []model.SourceIdentity{{
			SourceInstanceID: "tcr-abc123",
			SourceNamespace:  "blueking",
			SourceRepository: "stable-charts",
			ChartName:        "bk-missing",
			ChartVersion:     "9.9.9",
		}},
	}

	got := Cleanup(plan, reportData)

	for _, want := range []string{
		"# Cleanup Report",
		"20260707-100000-tcr-abc123",
		"tcr-abc123",
		"tcr-gz",
		"blueking/stable-charts",
		"blueking/zero-delete-charts",
		"bk-devops/preview-charts",
		"2026-01-04T09:00:00+08:00",
		"pushed_at",
		"created_at",
		"Protected by whitelist",
		"Protected by recent days",
		"Protected by latest per chart",
		"Protected by missing timestamp",
		"whitelisted_but_absent",
		"2026-07-08T10:00:00+08:00",
		"Image deletion is deferred.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("cleanup report missing %q\nreport:\n%s", want, got)
		}
	}

	repoPreview := strings.Index(got, "### bk-devops/preview-charts")
	repoStable := strings.Index(got, "### blueking/stable-charts")
	chartApp := strings.LastIndex(got, "#### bk-app")
	chartFoo := strings.Index(got, "#### bk-foo")
	rowAppNewer := strings.Index(got, "| blueking | stable-charts | bk-app | 1.0.0 |")
	rowAppOlder := strings.Index(got, "| blueking | stable-charts | bk-app | 0.9.0 |")
	rowFoo := strings.Index(got, "| blueking | stable-charts | bk-foo | 2.0.0 |")

	if repoStable == -1 || chartApp == -1 || chartFoo == -1 || repoPreview == -1 || rowAppNewer == -1 || rowAppOlder == -1 || rowFoo == -1 {
		t.Fatalf("cleanup report is missing expected grouping markers\nreport:\n%s", got)
	}
	if !(repoPreview < repoStable && repoStable < chartApp && chartApp < rowAppNewer && rowAppNewer < rowAppOlder && rowAppOlder < chartFoo && chartFoo < rowFoo) {
		t.Fatalf("cleanup report grouping order is not deterministic\nreport:\n%s", got)
	}
}

func TestApplyIncludesAuditIDsAndNullsAcrossSections(t *testing.T) {
	auditID := "audit-123"
	result := model.ApplyResult{
		SchemaVersion: 1,
		Environment:   "tcr-abc123",
		PlanID:        "20260707-100000-tcr-abc123",
		Deleted: []model.ApplyEntry{{
			SourceIdentity: model.SourceIdentity{
				SourceInstanceID: "tcr-abc123",
				SourceNamespace:  "blueking",
				SourceRepository: "stable-charts",
				ChartName:        "bk-app",
				ChartVersion:     "1.0.0",
			},
			Status:  "deleted",
			AuditID: &auditID,
		}},
		Skipped: []model.ApplyEntry{{
			SourceIdentity: model.SourceIdentity{
				SourceInstanceID: "tcr-abc123",
				SourceNamespace:  "blueking",
				SourceRepository: "stable-charts",
				ChartName:        "bk-foo",
				ChartVersion:     "2.0.0",
			},
			Status:  "skipped",
			AuditID: nil,
			Message: "source chart version no longer exists",
		}},
		Failed: []model.ApplyEntry{{
			SourceIdentity: model.SourceIdentity{
				SourceInstanceID: "tcr-abc123",
				SourceNamespace:  "bk-devops",
				SourceRepository: "preview-charts",
				ChartName:        "bk-bar",
				ChartVersion:     "3.0.0",
			},
			Status:  "failed",
			AuditID: nil,
			Message: "delete request failed",
		}},
	}

	got := Apply(result)

	for _, want := range []string{
		"# Apply Report",
		"## Deleted",
		"## Skipped",
		"## Failed",
		"audit-123",
		"| blueking | stable-charts | bk-app | 1.0.0 | deleted | audit-123 |",
		"| blueking | stable-charts | bk-foo | 2.0.0 | skipped | null | source chart version no longer exists |",
		"| bk-devops | preview-charts | bk-bar | 3.0.0 | failed | null | delete request failed |",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("apply report missing %q\nreport:\n%s", want, got)
		}
	}
}
