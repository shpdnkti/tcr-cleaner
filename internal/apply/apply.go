package apply

import (
	"context"
	"fmt"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/tcr"
)

func Run(ctx context.Context, cfg config.Config, plan model.CleanupPlan, confirmPlanID string, whitelist model.Whitelist, tcrClient tcr.Client, now time.Time) (model.ApplyResult, error) {
	result := model.ApplyResult{
		SchemaVersion: 1,
		Environment:   cfg.Environment,
		PlanID:        plan.PlanID,
	}

	if plan.SchemaVersion != 1 {
		return result, fmt.Errorf("plan schema_version must be 1, got %d", plan.SchemaVersion)
	}
	if plan.PlanID == "" {
		return result, fmt.Errorf("plan id is required")
	}
	if plan.Environment == "" {
		return result, fmt.Errorf("plan environment is required")
	}
	if plan.Environment != cfg.Environment {
		return result, fmt.Errorf("plan environment must match config environment %q, got %q", cfg.Environment, plan.Environment)
	}
	if plan.SourceInstanceID == "" {
		return result, fmt.Errorf("plan source_instance_id is required")
	}
	if plan.SourceInstanceID != cfg.Registry.SourceInstanceID {
		return result, fmt.Errorf("plan source_instance_id must match config source_instance_id %q, got %q", cfg.Registry.SourceInstanceID, plan.SourceInstanceID)
	}
	if confirmPlanID == "" {
		return result, fmt.Errorf("confirm plan id is required")
	}
	if confirmPlanID != plan.PlanID {
		return result, fmt.Errorf("confirm plan id %q does not match plan id %q", confirmPlanID, plan.PlanID)
	}

	expiresAt, err := time.Parse(time.RFC3339, plan.ExpiresAt)
	if err != nil {
		return result, fmt.Errorf("parse plan expires_at: %w", err)
	}
	if now.After(expiresAt) {
		return result, fmt.Errorf("plan expired at %s", plan.ExpiresAt)
	}

	if err := validatePlanForApply(cfg, plan); err != nil {
		return result, err
	}

	if whitelist.SchemaVersion != 1 {
		return result, fmt.Errorf("whitelist schema_version must be 1, got %d", whitelist.SchemaVersion)
	}
	if whitelist.Environment != cfg.Environment {
		return result, fmt.Errorf("whitelist environment must match config environment %q, got %q", cfg.Environment, whitelist.Environment)
	}

	protectedByWhitelist := map[string]struct{}{}
	for _, entry := range whitelist.Entries {
		protectedByWhitelist[entry.Key()] = struct{}{}
	}

	for _, action := range plan.Actions {
		if err := validateAction(cfg, action); err != nil {
			return result, err
		}

		id := action.SourceIdentity

		if _, ok := protectedByWhitelist[id.Key()]; ok {
			result.Skipped = append(result.Skipped, model.ApplyEntry{
				SourceIdentity: id,
				Status:         "skipped_newly_whitelisted",
				Message:        "source chart version is now whitelisted",
			})
			continue
		}

		exists, existsErr := tcrClient.Exists(ctx, id)
		if existsErr != nil {
			result.Skipped = append(result.Skipped, model.ApplyEntry{
				SourceIdentity: id,
				Status:         "skipped_unverifiable",
				Message:        fmt.Sprintf("source chart version existence could not be verified: %v", existsErr),
			})
			continue
		}
		if !exists {
			result.Skipped = append(result.Skipped, model.ApplyEntry{
				SourceIdentity: id,
				Status:         "skipped_already_absent",
				Message:        "source chart version no longer exists",
			})
			continue
		}

		deleteResult, deleteErr := tcrClient.Delete(ctx, id)
		if deleteErr != nil {
			result.Failed = append(result.Failed, model.ApplyEntry{
				SourceIdentity: id,
				Status:         "failed_delete",
				Message:        deleteErr.Error(),
			})
			return result, fmt.Errorf("delete source chart version %s/%s/%s:%s: %w", id.SourceNamespace, id.SourceRepository, id.ChartName, id.ChartVersion, deleteErr)
		}

		result.Deleted = append(result.Deleted, model.ApplyEntry{
			SourceIdentity: id,
			Status:         "deleted",
			AuditID:        deleteResult.AuditID,
		})
	}

	return result, nil
}

func validatePlanForApply(cfg config.Config, plan model.CleanupPlan) error {
	if plan.CleanupTarget != "source_chart_versions" {
		return fmt.Errorf("plan cleanup_target must be %q, got %q", "source_chart_versions", plan.CleanupTarget)
	}
	if plan.TargetDeletion != "delete_event_synchronization" {
		return fmt.Errorf("plan target_deletion must be %q, got %q", "delete_event_synchronization", plan.TargetDeletion)
	}
	if plan.ImageCleanup != "deferred" {
		return fmt.Errorf("plan image_cleanup must be %q, got %q", "deferred", plan.ImageCleanup)
	}
	if plan.Summary.DeleteChartVersions != len(plan.Actions) {
		return fmt.Errorf("plan summary delete_chart_versions must equal action count %d, got %d", len(plan.Actions), plan.Summary.DeleteChartVersions)
	}

	protectedTotal := plan.Summary.ProtectedByWhitelist +
		plan.Summary.ProtectedByRecentDays +
		plan.Summary.ProtectedByLatestPerChart +
		plan.Summary.ProtectedByMissingTimestamp
	if protectedTotal+plan.Summary.DeleteChartVersions != plan.Summary.TotalChartVersions {
		return fmt.Errorf("plan summary counts are inconsistent with total_chart_versions")
	}

	repoDeletes := map[string]int{}
	chartDeletes := map[string]int{}
	for _, action := range plan.Actions {
		if err := validateAction(cfg, action); err != nil {
			return err
		}
		if action.ImageCleanup != "deferred" {
			return fmt.Errorf("plan action image_cleanup must be %q for %s", "deferred", action.SourceIdentity.Key())
		}
		repoDeletes[repoKey(action.SourceNamespace, action.SourceRepository)]++
		chartDeletes[chartKey(action.SourceNamespace, action.SourceRepository, action.ChartName)]++
	}

	repoSummary, totalRepoScanned, totalRepoDeleted, err := validateRepositorySummary(cfg, plan.Summary.DeleteLimitsByRepository, repoDeletes)
	if err != nil {
		return err
	}
	if totalRepoScanned != plan.Summary.TotalChartVersions {
		return fmt.Errorf("plan summary repository scanned count must equal total_chart_versions %d, got %d", plan.Summary.TotalChartVersions, totalRepoScanned)
	}
	if totalRepoDeleted != plan.Summary.DeleteChartVersions {
		return fmt.Errorf("plan summary repository delete count must equal delete_chart_versions %d, got %d", plan.Summary.DeleteChartVersions, totalRepoDeleted)
	}

	totalChartDeleted, err := validateChartSummary(cfg, plan.Summary.DeleteLimitsByChart, chartDeletes, repoSummary)
	if err != nil {
		return err
	}
	if totalChartDeleted != plan.Summary.DeleteChartVersions {
		return fmt.Errorf("plan summary chart delete count must equal delete_chart_versions %d, got %d", plan.Summary.DeleteChartVersions, totalChartDeleted)
	}

	return nil
}

func validateRepositorySummary(cfg config.Config, checks []model.RepositoryLimitCheck, repoDeletes map[string]int) (map[string]model.RepositoryLimitCheck, int, int, error) {
	summaryByRepo := make(map[string]model.RepositoryLimitCheck, len(checks))
	totalScanned := 0
	totalDeleted := 0

	for _, check := range checks {
		if !check.Passed {
			return nil, 0, 0, fmt.Errorf("plan summary repository limit check failed for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
		if check.MaxCount != cfg.Safety.MaxDeletePerRepository.MaxCount || check.MaxPercent != cfg.Safety.MaxDeletePerRepository.MaxPercent {
			return nil, 0, 0, fmt.Errorf("plan summary repository limit thresholds do not match config for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
		if check.DeleteChartVersions > check.ScannedChartVersions {
			return nil, 0, 0, fmt.Errorf("plan summary repository delete count exceeds scanned count for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
		key := repoKey(check.SourceNamespace, check.SourceRepository)
		if _, exists := summaryByRepo[key]; exists {
			return nil, 0, 0, fmt.Errorf("duplicate repository limit summary for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
		if check.DeleteChartVersions != repoDeletes[key] {
			return nil, 0, 0, fmt.Errorf("plan summary repository delete count mismatch for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
		if !withinDeleteLimit(check.DeleteChartVersions, check.ScannedChartVersions, check.MaxCount, check.MaxPercent) {
			return nil, 0, 0, fmt.Errorf("repository delete limit exceeded for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
		summaryByRepo[key] = check
		totalScanned += check.ScannedChartVersions
		totalDeleted += check.DeleteChartVersions
	}

	for _, repo := range cfg.SourceRepositories {
		key := repoKey(repo.SourceNamespace, repo.SourceRepository)
		check, ok := summaryByRepo[key]
		if !ok {
			return nil, 0, 0, fmt.Errorf("plan summary missing repository limit check for %s/%s", repo.SourceNamespace, repo.SourceRepository)
		}
		if check.DeleteChartVersions != repoDeletes[key] {
			return nil, 0, 0, fmt.Errorf("plan summary repository delete count mismatch for %s/%s", repo.SourceNamespace, repo.SourceRepository)
		}
	}

	for key, deleteCount := range repoDeletes {
		check, ok := summaryByRepo[key]
		if !ok {
			return nil, 0, 0, fmt.Errorf("plan summary missing repository limit check for %s", key)
		}
		if check.DeleteChartVersions != deleteCount {
			return nil, 0, 0, fmt.Errorf("plan summary repository delete count mismatch for %s/%s", check.SourceNamespace, check.SourceRepository)
		}
	}

	return summaryByRepo, totalScanned, totalDeleted, nil
}

func validateChartSummary(cfg config.Config, checks []model.ChartLimitCheck, chartDeletes map[string]int, repoSummary map[string]model.RepositoryLimitCheck) (int, error) {
	seenCharts := make(map[string]model.ChartLimitCheck, len(checks))
	repoChartScanned := map[string]int{}
	repoChartDeleted := map[string]int{}
	totalDeleted := 0

	for _, check := range checks {
		if !check.Passed {
			return 0, fmt.Errorf("plan summary chart limit check failed for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
		if check.MaxCount != cfg.Safety.MaxDeletePerChart.MaxCount || check.MaxPercent != cfg.Safety.MaxDeletePerChart.MaxPercent {
			return 0, fmt.Errorf("plan summary chart limit thresholds do not match config for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
		if check.DeleteChartVersions > check.ScannedChartVersions {
			return 0, fmt.Errorf("plan summary chart delete count exceeds scanned count for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
		key := chartKey(check.SourceNamespace, check.SourceRepository, check.ChartName)
		if _, exists := seenCharts[key]; exists {
			return 0, fmt.Errorf("duplicate chart limit summary for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
		if check.DeleteChartVersions != chartDeletes[key] {
			return 0, fmt.Errorf("plan summary chart delete count mismatch for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
		if !withinDeleteLimit(check.DeleteChartVersions, check.ScannedChartVersions, check.MaxCount, check.MaxPercent) {
			return 0, fmt.Errorf("chart delete limit exceeded for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
		seenCharts[key] = check
		repoKeyValue := repoKey(check.SourceNamespace, check.SourceRepository)
		repoChartScanned[repoKeyValue] += check.ScannedChartVersions
		repoChartDeleted[repoKeyValue] += check.DeleteChartVersions
		totalDeleted += check.DeleteChartVersions
	}

	for key, deleteCount := range chartDeletes {
		check, ok := seenCharts[key]
		if !ok {
			return 0, fmt.Errorf("plan summary missing chart limit check for %s", key)
		}
		if check.DeleteChartVersions != deleteCount {
			return 0, fmt.Errorf("plan summary chart delete count mismatch for %s/%s/%s", check.SourceNamespace, check.SourceRepository, check.ChartName)
		}
	}

	for key, repoCheck := range repoSummary {
		if repoChartScanned[key] != repoCheck.ScannedChartVersions {
			return 0, fmt.Errorf("plan summary chart scanned count does not match repository summary for %s/%s", repoCheck.SourceNamespace, repoCheck.SourceRepository)
		}
		if repoChartDeleted[key] != repoCheck.DeleteChartVersions {
			return 0, fmt.Errorf("plan summary chart delete count does not match repository summary for %s/%s", repoCheck.SourceNamespace, repoCheck.SourceRepository)
		}
	}

	return totalDeleted, nil
}

func validateAction(cfg config.Config, action model.PlanAction) error {
	if action.Action != "delete_chart_version" {
		return fmt.Errorf("unsupported plan action %q", action.Action)
	}
	if action.SourceInstanceID == "" || action.SourceNamespace == "" || action.SourceRepository == "" || action.ChartName == "" || action.ChartVersion == "" {
		return fmt.Errorf("action source identity fields are required")
	}
	if action.SourceInstanceID != cfg.Registry.SourceInstanceID {
		return fmt.Errorf("action source_instance_id must match config source_instance_id %q, got %q", cfg.Registry.SourceInstanceID, action.SourceInstanceID)
	}
	if !cfg.AllowsRepository(action.SourceNamespace, action.SourceRepository) {
		return fmt.Errorf("action source repository is outside configured cleanup scope: %s/%s", action.SourceNamespace, action.SourceRepository)
	}
	return nil
}

func repoKey(namespace, repository string) string {
	return namespace + "|" + repository
}

func chartKey(namespace, repository, chart string) string {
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
