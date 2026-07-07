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

	if cfg.Plan.ApplyRevalidatesWhitelist {
		if whitelist.SchemaVersion != 1 {
			return result, fmt.Errorf("whitelist schema_version must be 1, got %d", whitelist.SchemaVersion)
		}
		if whitelist.Environment != cfg.Environment {
			return result, fmt.Errorf("whitelist environment must match config environment %q, got %q", cfg.Environment, whitelist.Environment)
		}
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

		if cfg.Plan.ApplyRevalidatesWhitelist {
			if _, ok := protectedByWhitelist[id.Key()]; ok {
				result.Skipped = append(result.Skipped, model.ApplyEntry{
					SourceIdentity: id,
					Status:         "skipped_newly_whitelisted",
					Message:        "source chart version is now whitelisted",
				})
				continue
			}
		}

		if cfg.Plan.ApplyRevalidatesSourceChartExists {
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
