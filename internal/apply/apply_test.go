package apply

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/tcr"
)

func TestRunRejectsMissingConfirmPlanID(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()

	_, err := Run(context.Background(), cfg, plan, "", model.Whitelist{}, &fakeClient{}, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "confirm plan id is required") {
		t.Fatalf("Run error = %v", err)
	}
}

func TestRunRejectsMismatchedConfirmPlanID(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()

	_, err := Run(context.Background(), cfg, plan, "wrong-plan-id", model.Whitelist{}, &fakeClient{}, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "confirm plan id") {
		t.Fatalf("Run error = %v", err)
	}
}

func TestRunRejectsExpiredPlan(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, model.Whitelist{}, &fakeClient{}, parseRFC3339(t, "2026-07-08T10:00:01+08:00"))
	if err == nil || !strings.Contains(err.Error(), "plan expired") {
		t.Fatalf("Run error = %v", err)
	}
}

func TestRunRejectsUnsupportedPlanSchema(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()
	plan.SchemaVersion = 2

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, model.Whitelist{}, &fakeClient{}, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "schema_version must be 1") {
		t.Fatalf("Run error = %v", err)
	}
}

func TestRunRejectsMissingPlanEnvironment(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()
	plan.Environment = ""

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, model.Whitelist{}, &fakeClient{}, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "plan environment is required") {
		t.Fatalf("Run error = %v", err)
	}
}

func TestRunRejectsMissingPlanSourceInstanceID(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()
	plan.SourceInstanceID = ""

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, model.Whitelist{}, &fakeClient{}, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "plan source_instance_id is required") {
		t.Fatalf("Run error = %v", err)
	}
}

func TestRunRejectsMissingPlanID(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()
	plan.PlanID = ""

	_, err := Run(context.Background(), cfg, plan, "20260707-100000-tcr-abc123", model.Whitelist{}, &fakeClient{}, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "plan id is required") {
		t.Fatalf("Run error = %v", err)
	}
}

func TestRunSkipsNewlyWhitelistedAction(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	latestWhitelist := model.Whitelist{
		SchemaVersion: 1,
		Environment:   cfg.Environment,
		Entries: []model.WhitelistEntry{{
			SourceIdentity: plan.Actions[0].SourceIdentity,
		}},
	}
	client := &fakeClient{}

	got, err := Run(context.Background(), cfg, plan, plan.PlanID, latestWhitelist, client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 {
		t.Fatalf("exists calls = %#v, want none", client.existsCalls)
	}
	if len(client.deleteCalls) != 0 {
		t.Fatalf("delete calls = %#v, want none", client.deleteCalls)
	}
	wantSkipped := []model.ApplyEntry{{
		SourceIdentity: plan.Actions[0].SourceIdentity,
		Status:         "skipped_newly_whitelisted",
		AuditID:        nil,
		Message:        "source chart version is now whitelisted",
	}}
	if !reflect.DeepEqual(got.Skipped, wantSkipped) {
		t.Fatalf("Skipped = %#v, want %#v", got.Skipped, wantSkipped)
	}
}

func TestRunSkipsAlreadyAbsentSourceChartVersion(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	client := &fakeClient{
		exists: map[string]bool{
			plan.Actions[0].Key(): false,
		},
	}

	got, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.deleteCalls) != 0 {
		t.Fatalf("delete calls = %#v, want none", client.deleteCalls)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Status != "skipped_already_absent" {
		t.Fatalf("Skipped = %#v", got.Skipped)
	}
}

func TestRunSkipsUnverifiableSourceIdentity(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	client := &fakeClient{
		existsErrs: map[string]error{
			plan.Actions[0].Key(): errors.New("timeout"),
		},
	}

	got, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.deleteCalls) != 0 {
		t.Fatalf("delete calls = %#v, want none", client.deleteCalls)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Status != "skipped_unverifiable" || !strings.Contains(got.Skipped[0].Message, "timeout") {
		t.Fatalf("Skipped = %#v", got.Skipped)
	}
}

func TestRunStopsAfterFirstDeleteFailure(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(
		planAction("stable-charts", "bk-app", "1.0.0"),
		planAction("stable-charts", "bk-app", "0.9.0"),
		planAction("stable-charts", "bk-foo", "2.0.0"),
	)
	firstAuditID := "audit-1"
	client := &fakeClient{
		exists: map[string]bool{
			plan.Actions[0].Key(): true,
			plan.Actions[1].Key(): true,
			plan.Actions[2].Key(): true,
		},
		deleteResults: map[string]tcr.DeleteResult{
			plan.Actions[0].Key(): {AuditID: &firstAuditID},
		},
		deleteErrs: map[string]error{
			plan.Actions[1].Key(): errors.New("permission denied"),
		},
	}

	got, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "delete source chart version") {
		t.Fatalf("Run error = %v", err)
	}
	if got.Deleted == nil || len(got.Deleted) != 1 || got.Deleted[0].AuditID == nil || *got.Deleted[0].AuditID != firstAuditID {
		t.Fatalf("Deleted = %#v", got.Deleted)
	}
	if len(got.Failed) != 1 || got.Failed[0].Status != "failed_delete" || !strings.Contains(got.Failed[0].Message, "permission denied") {
		t.Fatalf("Failed = %#v", got.Failed)
	}
	if len(client.deleteCalls) != 2 {
		t.Fatalf("delete calls = %#v, want 2", client.deleteCalls)
	}
	if len(client.existsCalls) != 2 {
		t.Fatalf("exists calls = %#v, want 2", client.existsCalls)
	}
}

func TestRunRejectsActionWithWrongSourceInstanceIDWithoutClientCalls(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	plan.Actions[0].SourceInstanceID = "tcr-other"
	client := &fakeClient{}

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "action source_instance_id must match") {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 || len(client.deleteCalls) != 0 {
		t.Fatalf("exists calls = %#v, delete calls = %#v, want none", client.existsCalls, client.deleteCalls)
	}
}

func TestRunRejectsActionOutsideConfiguredRepositoryWithoutClientCalls(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("other-charts", "bk-app", "1.0.0"))
	client := &fakeClient{}

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "action source repository is outside configured cleanup scope") {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 || len(client.deleteCalls) != 0 {
		t.Fatalf("exists calls = %#v, delete calls = %#v, want none", client.existsCalls, client.deleteCalls)
	}
}

func TestRunRejectsActionWithUnsupportedActionStringWithoutClientCalls(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	plan.Actions[0].Action = "keep_chart_version"
	client := &fakeClient{}

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "unsupported plan action") {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 || len(client.deleteCalls) != 0 {
		t.Fatalf("exists calls = %#v, delete calls = %#v, want none", client.existsCalls, client.deleteCalls)
	}
}

func TestRunRejectsActionWithMissingIdentityFieldWithoutClientCalls(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	plan.Actions[0].ChartVersion = ""
	client := &fakeClient{}

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "action source identity fields are required") {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 || len(client.deleteCalls) != 0 {
		t.Fatalf("exists calls = %#v, delete calls = %#v, want none", client.existsCalls, client.deleteCalls)
	}
}

func TestRunRejectsPlanWhoseDeleteCountExceedsRepositoryLimitWithoutClientCalls(t *testing.T) {
	cfg := validConfig()
	cfg.Safety.MaxDeletePerRepository.MaxCount = 1
	plan := validPlan(
		planAction("stable-charts", "bk-app", "1.0.0"),
		planAction("stable-charts", "bk-foo", "2.0.0"),
	)
	plan.Summary.DeleteLimitsByRepository[0].MaxCount = 1
	client := &fakeClient{}

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "repository delete limit exceeded") {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 || len(client.deleteCalls) != 0 {
		t.Fatalf("exists calls = %#v, delete calls = %#v, want none", client.existsCalls, client.deleteCalls)
	}
}

func TestRunRejectsPlanWithFailedSummaryLimitCheckWithoutClientCalls(t *testing.T) {
	cfg := validConfig()
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	plan.Summary.DeleteLimitsByRepository[0].Passed = false
	client := &fakeClient{}

	_, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err == nil || !strings.Contains(err.Error(), "plan summary repository limit check failed") {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 || len(client.deleteCalls) != 0 {
		t.Fatalf("exists calls = %#v, delete calls = %#v, want none", client.existsCalls, client.deleteCalls)
	}
}

func TestRunRevalidatesWhitelistEvenWhenConfigFlagsAreFalse(t *testing.T) {
	cfg := validConfig()
	cfg.Plan.ApplyRevalidatesWhitelist = false
	cfg.Plan.ApplyRevalidatesSourceChartExists = false
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	latestWhitelist := model.Whitelist{
		SchemaVersion: 1,
		Environment:   cfg.Environment,
		Entries: []model.WhitelistEntry{{
			SourceIdentity: plan.Actions[0].SourceIdentity,
		}},
	}
	client := &fakeClient{}

	got, err := Run(context.Background(), cfg, plan, plan.PlanID, latestWhitelist, client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 0 {
		t.Fatalf("exists calls = %#v, want none", client.existsCalls)
	}
	if len(client.deleteCalls) != 0 {
		t.Fatalf("delete calls = %#v, want none", client.deleteCalls)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Status != "skipped_newly_whitelisted" {
		t.Fatalf("Skipped = %#v", got.Skipped)
	}
}

func TestRunRevalidatesSourceExistenceEvenWhenConfigFlagsAreFalse(t *testing.T) {
	cfg := validConfig()
	cfg.Plan.ApplyRevalidatesWhitelist = false
	cfg.Plan.ApplyRevalidatesSourceChartExists = false
	plan := validPlan(planAction("stable-charts", "bk-app", "1.0.0"))
	client := &fakeClient{
		exists: map[string]bool{
			plan.Actions[0].Key(): false,
		},
	}

	got, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(client.existsCalls) != 1 {
		t.Fatalf("exists calls = %#v, want 1", client.existsCalls)
	}
	if len(client.deleteCalls) != 0 {
		t.Fatalf("delete calls = %#v, want none", client.deleteCalls)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Status != "skipped_already_absent" {
		t.Fatalf("Skipped = %#v", got.Skipped)
	}
}

func TestRunSucceedsForNoOpPlan(t *testing.T) {
	cfg := validConfig()
	plan := validPlan()
	client := &fakeClient{}

	got, err := Run(context.Background(), cfg, plan, plan.PlanID, emptyWhitelist(cfg.Environment), client, parseRFC3339(t, "2026-07-07T10:00:00+08:00"))
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if got.SchemaVersion != 1 || got.Environment != cfg.Environment || got.PlanID != plan.PlanID {
		t.Fatalf("ApplyResult = %#v", got)
	}
	if len(got.Deleted) != 0 || len(got.Skipped) != 0 || len(got.Failed) != 0 {
		t.Fatalf("ApplyResult = %#v", got)
	}
}

type fakeClient struct {
	exists        map[string]bool
	existsErrs    map[string]error
	deleteResults map[string]tcr.DeleteResult
	deleteErrs    map[string]error
	existsCalls   []model.SourceIdentity
	deleteCalls   []model.SourceIdentity
}

func (f *fakeClient) ListChartVersions(context.Context, string, string) ([]model.ChartVersion, error) {
	return nil, nil
}

func (f *fakeClient) Exists(_ context.Context, id model.SourceIdentity) (bool, error) {
	f.existsCalls = append(f.existsCalls, id)
	if err, ok := f.existsErrs[id.Key()]; ok {
		return false, err
	}
	if exists, ok := f.exists[id.Key()]; ok {
		return exists, nil
	}
	return true, nil
}

func (f *fakeClient) Delete(_ context.Context, id model.SourceIdentity) (tcr.DeleteResult, error) {
	f.deleteCalls = append(f.deleteCalls, id)
	if err, ok := f.deleteErrs[id.Key()]; ok {
		return tcr.DeleteResult{}, err
	}
	if result, ok := f.deleteResults[id.Key()]; ok {
		return result, nil
	}
	return tcr.DeleteResult{}, nil
}

func validConfig() config.Config {
	return config.Config{
		Environment: "tcr-abc123",
		Registry: config.Registry{
			SourceInstanceID: "tcr-abc123",
		},
		SourceRepositories: []config.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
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
			ApplyRevalidatesWhitelist:         true,
			ApplyRevalidatesSourceChartExists: true,
		},
	}
}

func validPlan(actions ...model.PlanAction) model.CleanupPlan {
	plan := model.CleanupPlan{
		SchemaVersion:    1,
		PlanID:           "20260707-100000-tcr-abc123",
		Environment:      "tcr-abc123",
		CreatedAt:        "2026-07-07T10:00:00+08:00",
		ExpiresAt:        "2026-07-08T10:00:00+08:00",
		SourceInstanceID: "tcr-abc123",
		SourceRepositories: []model.SourceRepository{
			{SourceNamespace: "blueking", SourceRepository: "stable-charts"},
		},
		CleanupTarget:  "source_chart_versions",
		TargetDeletion: "delete_event_synchronization",
		ImageCleanup:   "deferred",
		Actions:        actions,
	}
	plan.Summary.DeleteChartVersions = len(actions)
	repoCounts := map[string]int{}
	chartCounts := map[string]int{}
	for _, action := range actions {
		repoCounts[action.SourceNamespace+"|"+action.SourceRepository]++
		chartCounts[action.SourceNamespace+"|"+action.SourceRepository+"|"+action.ChartName]++
	}
	totalChartVersions := 0
	plan.Summary.DeleteLimitsByRepository = append(plan.Summary.DeleteLimitsByRepository, model.RepositoryLimitCheck{
		SourceNamespace:      "blueking",
		SourceRepository:     "stable-charts",
		ScannedChartVersions: repoCounts["blueking|stable-charts"] * 10,
		DeleteChartVersions:  repoCounts["blueking|stable-charts"],
		MaxCount:             200,
		MaxPercent:           20,
		Passed:               true,
	})
	totalChartVersions += repoCounts["blueking|stable-charts"] * 10
	delete(repoCounts, "blueking|stable-charts")
	for key, deleteCount := range repoCounts {
		parts := strings.Split(key, "|")
		plan.Summary.DeleteLimitsByRepository = append(plan.Summary.DeleteLimitsByRepository, model.RepositoryLimitCheck{
			SourceNamespace:      parts[0],
			SourceRepository:     parts[1],
			ScannedChartVersions: deleteCount * 10,
			DeleteChartVersions:  deleteCount,
			MaxCount:             200,
			MaxPercent:           20,
			Passed:               true,
		})
		totalChartVersions += deleteCount * 10
	}
	chartChecks := make([]model.ChartLimitCheck, 0, len(actions))
	for key, deleteCount := range chartCounts {
		parts := strings.Split(key, "|")
		chartChecks = append(chartChecks, model.ChartLimitCheck{
			SourceNamespace:      parts[0],
			SourceRepository:     parts[1],
			ChartName:            parts[2],
			ScannedChartVersions: deleteCount * 10,
			DeleteChartVersions:  deleteCount,
			MaxCount:             10,
			MaxPercent:           30,
			Passed:               true,
		})
	}
	plan.Summary.DeleteLimitsByChart = chartChecks
	plan.Summary.TotalChartVersions = totalChartVersions
	plan.Summary.ProtectedByRecentDays = totalChartVersions - len(actions)
	return plan
}

func emptyWhitelist(environment string) model.Whitelist {
	return model.Whitelist{
		SchemaVersion: 1,
		Environment:   environment,
	}
}

func planAction(repository, chart, version string) model.PlanAction {
	return model.PlanAction{
		Action: "delete_chart_version",
		SourceIdentity: model.SourceIdentity{
			SourceInstanceID: "tcr-abc123",
			SourceNamespace:  "blueking",
			SourceRepository: repository,
			ChartName:        chart,
			ChartVersion:     version,
		},
		Reason:       "older_than_90_days_and_not_latest_10_and_not_whitelisted",
		ImageCleanup: "deferred",
	}
}

func parseRFC3339(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("Parse(%q): %v", value, err)
	}
	return parsed
}
