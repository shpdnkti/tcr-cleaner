package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/planner"
)

func Cleanup(plan model.CleanupPlan, reportData planner.ReportData) string {
	var builder strings.Builder

	builder.WriteString("# Cleanup Report\n\n")
	builder.WriteString("## Summary\n\n")
	writeKeyValueTable(&builder, [][2]string{
		{"Plan ID", plan.PlanID},
		{"Environment", plan.Environment},
		{"Source Instance ID", plan.SourceInstanceID},
		{"Source Name", orNone(plan.SourceName)},
		{"Created At", plan.CreatedAt},
		{"Plan Expiration", plan.ExpiresAt},
		{"Cleanup Target", plan.CleanupTarget},
		{"Target Deletion", plan.TargetDeletion},
	})

	builder.WriteString("\n## Source Repositories\n\n")
	repositories := append([]model.SourceRepository(nil), plan.SourceRepositories...)
	sort.Slice(repositories, func(i, j int) bool {
		if repositories[i].SourceNamespace != repositories[j].SourceNamespace {
			return repositories[i].SourceNamespace < repositories[j].SourceNamespace
		}
		return repositories[i].SourceRepository < repositories[j].SourceRepository
	})
	if len(repositories) == 0 {
		builder.WriteString("- None\n")
	} else {
		for _, repo := range repositories {
			builder.WriteString("- " + repo.SourceNamespace + "/" + repo.SourceRepository + "\n")
		}
	}

	builder.WriteString("\n## Retention Summary\n\n")
	writeKeyValueTable(&builder, [][2]string{
		{"Total chart versions scanned", fmt.Sprintf("%d", plan.Summary.TotalChartVersions)},
		{"Delete chart versions", fmt.Sprintf("%d", plan.Summary.DeleteChartVersions)},
		{"Protected by whitelist", fmt.Sprintf("%d", plan.Summary.ProtectedByWhitelist)},
		{"Protected by recent days", fmt.Sprintf("%d", plan.Summary.ProtectedByRecentDays)},
		{"Protected by latest per chart", fmt.Sprintf("%d", plan.Summary.ProtectedByLatestPerChart)},
		{"Protected by missing timestamp", fmt.Sprintf("%d", plan.Summary.ProtectedByMissingTimestamp)},
	})

	builder.WriteString("\n## Deletions\n\n")
	actions := append([]model.PlanAction(nil), plan.Actions...)
	sort.Slice(actions, func(i, j int) bool {
		if actions[i].SourceNamespace != actions[j].SourceNamespace {
			return actions[i].SourceNamespace < actions[j].SourceNamespace
		}
		if actions[i].SourceRepository != actions[j].SourceRepository {
			return actions[i].SourceRepository < actions[j].SourceRepository
		}
		if actions[i].ChartName != actions[j].ChartName {
			return actions[i].ChartName < actions[j].ChartName
		}
		if actions[i].EffectiveTimestamp != actions[j].EffectiveTimestamp {
			return actions[i].EffectiveTimestamp > actions[j].EffectiveTimestamp
		}
		return actions[i].ChartVersion > actions[j].ChartVersion
	})
	if len(actions) == 0 {
		builder.WriteString("No chart versions scheduled for deletion.\n")
	} else {
		currentRepo := ""
		currentChart := ""
		for _, action := range actions {
			repoKey := action.SourceNamespace + "/" + action.SourceRepository
			if repoKey != currentRepo {
				if currentRepo != "" {
					builder.WriteString("\n")
				}
				builder.WriteString("### " + repoKey + "\n\n")
				currentRepo = repoKey
				currentChart = ""
			}
			if action.ChartName != currentChart {
				builder.WriteString("#### " + action.ChartName + "\n\n")
				builder.WriteString("| Source Namespace | Source Repository | Chart Name | Chart Version | Effective Timestamp | Effective Timestamp Source | Reason |\n")
				builder.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
				currentChart = action.ChartName
			}
			builder.WriteString(fmt.Sprintf(
				"| %s | %s | %s | %s | %s | %s | %s |\n",
				action.SourceNamespace,
				action.SourceRepository,
				action.ChartName,
				action.ChartVersion,
				orNone(action.EffectiveTimestamp),
				orNone(action.EffectiveTimestampSource),
				orNone(action.Reason),
			))
		}
	}

	builder.WriteString("\n## whitelisted_but_absent\n\n")
	absent := append([]model.SourceIdentity(nil), reportData.WhitelistedButAbsent...)
	sort.Slice(absent, func(i, j int) bool {
		return absent[i].Key() < absent[j].Key()
	})
	if len(absent) == 0 {
		builder.WriteString("- None\n")
	} else {
		for _, identity := range absent {
			builder.WriteString(fmt.Sprintf(
				"- %s/%s/%s:%s\n",
				identity.SourceNamespace,
				identity.SourceRepository,
				identity.ChartName,
				identity.ChartVersion,
			))
		}
	}

	builder.WriteString("\n## Notes\n\n")
	builder.WriteString("- Image deletion is deferred.\n")

	return builder.String()
}

func Apply(result model.ApplyResult) string {
	var builder strings.Builder

	builder.WriteString("# Apply Report\n\n")
	builder.WriteString("## Summary\n\n")
	writeKeyValueTable(&builder, [][2]string{
		{"Plan ID", result.PlanID},
		{"Environment", result.Environment},
		{"Deleted", fmt.Sprintf("%d", len(result.Deleted))},
		{"Skipped", fmt.Sprintf("%d", len(result.Skipped))},
		{"Failed", fmt.Sprintf("%d", len(result.Failed))},
	})

	writeApplySection(&builder, "Deleted", result.Deleted)
	writeApplySection(&builder, "Skipped", result.Skipped)
	writeApplySection(&builder, "Failed", result.Failed)

	return builder.String()
}

func writeApplySection(builder *strings.Builder, title string, entries []model.ApplyEntry) {
	builder.WriteString("\n## " + title + "\n\n")

	sorted := append([]model.ApplyEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].SourceNamespace != sorted[j].SourceNamespace {
			return sorted[i].SourceNamespace < sorted[j].SourceNamespace
		}
		if sorted[i].SourceRepository != sorted[j].SourceRepository {
			return sorted[i].SourceRepository < sorted[j].SourceRepository
		}
		if sorted[i].ChartName != sorted[j].ChartName {
			return sorted[i].ChartName < sorted[j].ChartName
		}
		return sorted[i].ChartVersion > sorted[j].ChartVersion
	})
	if len(sorted) == 0 {
		builder.WriteString("- None\n")
		return
	}

	builder.WriteString("| Source Namespace | Source Repository | Chart Name | Chart Version | Status | audit_id | Message |\n")
	builder.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, entry := range sorted {
		auditID := "null"
		if entry.AuditID != nil {
			auditID = *entry.AuditID
		}
		builder.WriteString(fmt.Sprintf(
			"| %s | %s | %s | %s | %s | %s | %s |\n",
			entry.SourceNamespace,
			entry.SourceRepository,
			entry.ChartName,
			entry.ChartVersion,
			orNone(entry.Status),
			auditID,
			orNone(entry.Message),
		))
	}
}

func writeKeyValueTable(builder *strings.Builder, rows [][2]string) {
	builder.WriteString("| Field | Value |\n")
	builder.WriteString("| --- | --- |\n")
	for _, row := range rows {
		builder.WriteString("| " + row[0] + " | " + orNone(row[1]) + " |\n")
	}
}

func orNone(value string) string {
	if value == "" {
		return "null"
	}
	return value
}
