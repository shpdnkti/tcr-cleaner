package planner

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

type DebugKept struct {
	Kept []DebugKeptEntry `json:"kept"`
	ReportData
}

type DebugKeptEntry struct {
	model.SourceIdentity
	Reason                   string `json:"reason"`
	EffectiveTimestamp       string `json:"effective_timestamp,omitempty"`
	EffectiveTimestampSource string `json:"effective_timestamp_source,omitempty"`
}

type ReportData struct {
	WhitelistedButAbsent []model.SourceIdentity `json:"whitelisted_but_absent"`
}

type evaluatedChart struct {
	chart                       model.ChartVersion
	effectiveTimestamp          time.Time
	effectiveTimestampValue     string
	effectiveTimestampSource    string
	hasTimestamp                bool
	protectedByWhitelist        bool
	protectedByRecentDays       bool
	protectedByLatestPerChart   bool
	protectedByMissingTimestamp bool
}

func Build(ctx context.Context, cfg config.Config, whitelist model.Whitelist, charts []model.ChartVersion, now time.Time) (model.CleanupPlan, DebugKept, error) {
	_ = ctx

	if whitelist.SchemaVersion != 1 {
		return model.CleanupPlan{}, DebugKept{}, fmt.Errorf("whitelist schema_version must be 1, got %d", whitelist.SchemaVersion)
	}
	if whitelist.Environment != cfg.Environment {
		return model.CleanupPlan{}, DebugKept{}, fmt.Errorf("whitelist environment must match config environment %q, got %q", cfg.Environment, whitelist.Environment)
	}

	repositoryScope := make(map[string]config.SourceRepository, len(cfg.SourceRepositories))
	for _, repo := range cfg.SourceRepositories {
		repositoryScope[repoKey(repo.SourceNamespace, repo.SourceRepository)] = repo
	}

	protectedByWhitelist := map[string]struct{}{}
	relevantWhitelist := make(map[string]model.SourceIdentity)
	for _, entry := range whitelist.Entries {
		if entry.SourceInstanceID != cfg.Registry.SourceInstanceID {
			continue
		}
		if !cfg.AllowsRepository(entry.SourceNamespace, entry.SourceRepository) {
			continue
		}
		protectedByWhitelist[entry.Key()] = struct{}{}
		relevantWhitelist[entry.Key()] = entry.SourceIdentity
	}

	scanned := make([]*evaluatedChart, 0, len(charts))
	grouped := map[string][]*evaluatedChart{}
	seenChartKeys := map[string]struct{}{}
	repositoryCounts := map[string]int{}

	for _, chart := range charts {
		if chart.SourceInstanceID != cfg.Registry.SourceInstanceID {
			continue
		}
		if !cfg.AllowsRepository(chart.SourceNamespace, chart.SourceRepository) {
			continue
		}

		entry := &evaluatedChart{chart: chart}
		switch {
		case chart.PushedAt != nil:
			entry.hasTimestamp = true
			entry.effectiveTimestamp = chart.PushedAt.UTC()
			entry.effectiveTimestampValue = chart.PushedAt.Format(time.RFC3339)
			entry.effectiveTimestampSource = "pushed_at"
		case chart.CreatedAt != nil:
			entry.hasTimestamp = true
			entry.effectiveTimestamp = chart.CreatedAt.UTC()
			entry.effectiveTimestampValue = chart.CreatedAt.Format(time.RFC3339)
			entry.effectiveTimestampSource = "created_at"
		default:
			entry.protectedByMissingTimestamp = true
		}

		if _, ok := protectedByWhitelist[chart.Key()]; ok {
			entry.protectedByWhitelist = true
		}
		scanned = append(scanned, entry)
		seenChartKeys[chart.Key()] = struct{}{}
		repositoryCounts[repoKey(chart.SourceNamespace, chart.SourceRepository)]++
		grouped[groupKey(chart.SourceNamespace, chart.SourceRepository, chart.ChartName)] = append(grouped[groupKey(chart.SourceNamespace, chart.SourceRepository, chart.ChartName)], entry)
	}

	if cfg.Retention.MinLatestPerChart > 0 {
		for _, group := range grouped {
			withTimestamp := make([]*evaluatedChart, 0, len(group))
			for _, entry := range group {
				if entry.hasTimestamp {
					withTimestamp = append(withTimestamp, entry)
				}
			}
			sort.Slice(withTimestamp, func(i, j int) bool {
				if !withTimestamp[i].effectiveTimestamp.Equal(withTimestamp[j].effectiveTimestamp) {
					return withTimestamp[i].effectiveTimestamp.After(withTimestamp[j].effectiveTimestamp)
				}
				return withTimestamp[i].chart.ChartVersion > withTimestamp[j].chart.ChartVersion
			})
			limit := cfg.Retention.MinLatestPerChart
			if limit > len(withTimestamp) {
				limit = len(withTimestamp)
			}
			for i := 0; i < limit; i++ {
				withTimestamp[i].protectedByLatestPerChart = true
			}
		}
	}

	cutoff := now.AddDate(0, 0, -cfg.Retention.RecentDays)
	debug := DebugKept{}
	chartDeletes := map[string]int{}
	repositoryDeletes := map[string]int{}
	deleteReason := fmt.Sprintf(
		"older_than_%d_days_and_not_latest_%d_and_not_whitelisted",
		cfg.Retention.RecentDays,
		cfg.Retention.MinLatestPerChart,
	)

	plan := model.CleanupPlan{
		SchemaVersion:    1,
		PlanID:           now.Format("20060102-150405") + "-" + cfg.Registry.SourceInstanceID,
		Environment:      cfg.Environment,
		CreatedAt:        now.Format(time.RFC3339),
		ExpiresAt:        now.Add(time.Duration(cfg.Plan.ExpiresAfterHours) * time.Hour).Format(time.RFC3339),
		SourceInstanceID: cfg.Registry.SourceInstanceID,
		SourceName:       cfg.Registry.SourceName,
		CleanupTarget:    "source_chart_versions",
		TargetDeletion:   "delete_event_synchronization",
		ImageCleanup:     "deferred",
	}
	plan.SourceRepositories = make([]model.SourceRepository, 0, len(cfg.SourceRepositories))
	for _, repo := range cfg.SourceRepositories {
		plan.SourceRepositories = append(plan.SourceRepositories, model.SourceRepository{
			SourceNamespace:  repo.SourceNamespace,
			SourceRepository: repo.SourceRepository,
		})
	}
	plan.Summary.TotalChartVersions = len(scanned)

	for _, entry := range scanned {
		if entry.hasTimestamp && !entry.effectiveTimestamp.Before(cutoff) {
			entry.protectedByRecentDays = true
		}

		reason := ""
		switch {
		case entry.protectedByWhitelist:
			reason = "whitelist"
			plan.Summary.ProtectedByWhitelist++
		case entry.protectedByRecentDays:
			reason = "recent_days"
			plan.Summary.ProtectedByRecentDays++
		case entry.protectedByLatestPerChart:
			reason = "latest_per_chart"
			plan.Summary.ProtectedByLatestPerChart++
		case entry.protectedByMissingTimestamp:
			reason = "missing_timestamp"
			plan.Summary.ProtectedByMissingTimestamp++
		default:
			plan.Actions = append(plan.Actions, model.PlanAction{
				Action:                   "delete_chart_version",
				SourceIdentity:           entry.chart.SourceIdentity,
				EffectiveTimestamp:       entry.effectiveTimestampValue,
				EffectiveTimestampSource: entry.effectiveTimestampSource,
				Reason:                   deleteReason,
				ImageCleanup:             "deferred",
			})
			plan.Summary.DeleteChartVersions++
			repositoryDeletes[repoKey(entry.chart.SourceNamespace, entry.chart.SourceRepository)]++
			chartDeletes[groupKey(entry.chart.SourceNamespace, entry.chart.SourceRepository, entry.chart.ChartName)]++
			continue
		}

		debug.Kept = append(debug.Kept, DebugKeptEntry{
			SourceIdentity:           entry.chart.SourceIdentity,
			Reason:                   reason,
			EffectiveTimestamp:       entry.effectiveTimestampValue,
			EffectiveTimestampSource: entry.effectiveTimestampSource,
		})
	}

	for key, identity := range relevantWhitelist {
		if _, ok := seenChartKeys[key]; !ok {
			debug.WhitelistedButAbsent = append(debug.WhitelistedButAbsent, identity)
		}
	}

	sort.Slice(plan.Actions, func(i, j int) bool {
		if plan.Actions[i].SourceNamespace != plan.Actions[j].SourceNamespace {
			return plan.Actions[i].SourceNamespace < plan.Actions[j].SourceNamespace
		}
		if plan.Actions[i].SourceRepository != plan.Actions[j].SourceRepository {
			return plan.Actions[i].SourceRepository < plan.Actions[j].SourceRepository
		}
		if plan.Actions[i].ChartName != plan.Actions[j].ChartName {
			return plan.Actions[i].ChartName < plan.Actions[j].ChartName
		}
		if plan.Actions[i].EffectiveTimestamp != plan.Actions[j].EffectiveTimestamp {
			return plan.Actions[i].EffectiveTimestamp > plan.Actions[j].EffectiveTimestamp
		}
		return plan.Actions[i].ChartVersion > plan.Actions[j].ChartVersion
	})

	sort.Slice(debug.Kept, func(i, j int) bool {
		if debug.Kept[i].SourceNamespace != debug.Kept[j].SourceNamespace {
			return debug.Kept[i].SourceNamespace < debug.Kept[j].SourceNamespace
		}
		if debug.Kept[i].SourceRepository != debug.Kept[j].SourceRepository {
			return debug.Kept[i].SourceRepository < debug.Kept[j].SourceRepository
		}
		if debug.Kept[i].ChartName != debug.Kept[j].ChartName {
			return debug.Kept[i].ChartName < debug.Kept[j].ChartName
		}
		if debug.Kept[i].EffectiveTimestamp != debug.Kept[j].EffectiveTimestamp {
			return debug.Kept[i].EffectiveTimestamp > debug.Kept[j].EffectiveTimestamp
		}
		return debug.Kept[i].ChartVersion > debug.Kept[j].ChartVersion
	})
	sort.Slice(debug.WhitelistedButAbsent, func(i, j int) bool {
		return debug.WhitelistedButAbsent[i].Key() < debug.WhitelistedButAbsent[j].Key()
	})

	repositoryChecks := make([]model.RepositoryLimitCheck, 0, len(cfg.SourceRepositories))
	for _, repo := range cfg.SourceRepositories {
		repoKeyValue := repoKey(repo.SourceNamespace, repo.SourceRepository)
		check := model.RepositoryLimitCheck{
			SourceNamespace:      repo.SourceNamespace,
			SourceRepository:     repo.SourceRepository,
			ScannedChartVersions: repositoryCounts[repoKeyValue],
			DeleteChartVersions:  repositoryDeletes[repoKeyValue],
			MaxCount:             cfg.Safety.MaxDeletePerRepository.MaxCount,
			MaxPercent:           cfg.Safety.MaxDeletePerRepository.MaxPercent,
		}
		check.Passed = withinDeleteLimit(check.DeleteChartVersions, check.ScannedChartVersions, check.MaxCount, check.MaxPercent)
		repositoryChecks = append(repositoryChecks, check)
	}
	plan.Summary.DeleteLimitsByRepository = repositoryChecks

	chartChecks := make([]model.ChartLimitCheck, 0, len(grouped))
	groupKeys := make([]string, 0, len(grouped))
	for key := range grouped {
		groupKeys = append(groupKeys, key)
	}
	sort.Strings(groupKeys)
	for _, key := range groupKeys {
		group := grouped[key]
		check := model.ChartLimitCheck{
			SourceNamespace:      group[0].chart.SourceNamespace,
			SourceRepository:     group[0].chart.SourceRepository,
			ChartName:            group[0].chart.ChartName,
			ScannedChartVersions: len(group),
			DeleteChartVersions:  chartDeletes[key],
			MaxCount:             cfg.Safety.MaxDeletePerChart.MaxCount,
			MaxPercent:           cfg.Safety.MaxDeletePerChart.MaxPercent,
		}
		check.Passed = withinDeleteLimit(check.DeleteChartVersions, check.ScannedChartVersions, check.MaxCount, check.MaxPercent)
		chartChecks = append(chartChecks, check)
	}
	plan.Summary.DeleteLimitsByChart = chartChecks

	for _, check := range repositoryChecks {
		if !check.Passed {
			return plan, debug, fmt.Errorf("repository delete limit exceeded for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
	}
	for _, check := range chartChecks {
		if !check.Passed {
			return plan, debug, fmt.Errorf("chart delete limit exceeded for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
	}

	return plan, debug, nil
}

func repoKey(namespace, repository string) string {
	return namespace + "|" + repository
}

func groupKey(namespace, repository, chart string) string {
	return namespace + "|" + repository + "|" + chart
}

func withinDeleteLimit(deleteCount, scannedCount, maxCount, maxPercent int) bool {
	if deleteCount > maxCount {
		return false
	}
	if scannedCount == 0 {
		return true
	}
	return deleteCount*100 <= scannedCount*maxPercent
}
