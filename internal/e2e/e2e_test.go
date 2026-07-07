package e2e

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "unsafe"

	"github.com/shpdnkti/tcr-cleaner/internal/artifact"
	"github.com/shpdnkti/tcr-cleaner/internal/cli"
	"github.com/shpdnkti/tcr-cleaner/internal/config"
	"github.com/shpdnkti/tcr-cleaner/internal/model"
	"github.com/shpdnkti/tcr-cleaner/internal/planner"
	"github.com/shpdnkti/tcr-cleaner/internal/tcr"
)

type planDependencies struct {
	loadConfig  func(path string) (config.Config, error)
	newStore    func(cfg config.Config) (artifact.Store, error)
	newClient   func(cfg config.Config) (tcr.Client, error)
	build       func(ctx context.Context, cfg config.Config, whitelist model.Whitelist, charts []model.ChartVersion, now time.Time) (model.CleanupPlan, planner.DebugKept, error)
	writeJSON   func(path string, value any) error
	writeReport func(path string, plan model.CleanupPlan, debug planner.DebugKept) error
	now         func() time.Time
}

type applyDependencies struct {
	loadConfig  func(path string) (config.Config, error)
	readPlan    func(path string) (model.CleanupPlan, error)
	newStore    func(cfg config.Config) (artifact.Store, error)
	newClient   func(cfg config.Config) (tcr.Client, error)
	run         func(ctx context.Context, cfg config.Config, plan model.CleanupPlan, confirmPlanID string, whitelist model.Whitelist, tcrClient tcr.Client, now time.Time) (model.ApplyResult, error)
	writeJSON   func(path string, value any) error
	writeReport func(path string, result model.ApplyResult) error
	now         func() time.Time
}

//go:linkname cliPlanDeps github.com/shpdnkti/tcr-cleaner/internal/cli.planDeps
var cliPlanDeps planDependencies

//go:linkname cliApplyDeps github.com/shpdnkti/tcr-cleaner/internal/cli.applyDeps
var cliApplyDeps applyDependencies

type fixtureStore struct {
	whitelist model.Whitelist
}

func (s fixtureStore) GetLatest(context.Context) (model.Whitelist, error) {
	return s.whitelist, nil
}

func (fixtureStore) PutHistory(context.Context, string, model.Whitelist) error {
	return nil
}

func (fixtureStore) PutLatest(context.Context, model.Whitelist) error {
	return nil
}

func (fixtureStore) VerifyLatestContains(context.Context, []model.SourceIdentity) error {
	return nil
}

type fixtureClient struct {
	chartsByRepo map[string][]model.ChartVersion
	known        map[string]model.SourceIdentity
	deleteAudit  map[string]string
}

func (c *fixtureClient) ListChartVersions(_ context.Context, namespace string, repository string) ([]model.ChartVersion, error) {
	return append([]model.ChartVersion(nil), c.chartsByRepo[namespace+"/"+repository]...), nil
}

func (c *fixtureClient) Exists(_ context.Context, id model.SourceIdentity) (bool, error) {
	_, ok := c.known[id.Key()]
	return ok, nil
}

func (c *fixtureClient) Delete(_ context.Context, id model.SourceIdentity) (tcr.DeleteResult, error) {
	result := tcr.DeleteResult{}
	if auditID, ok := c.deleteAudit[id.Key()]; ok {
		result.AuditID = &auditID
	}
	delete(c.known, id.Key())
	return result, nil
}

type chartsFixture struct {
	Charts []chartFixture `json:"charts"`
}

type chartFixture struct {
	SourceInstanceID string  `json:"source_instance_id"`
	SourceNamespace  string  `json:"source_namespace"`
	SourceRepository string  `json:"source_repository"`
	ChartName        string  `json:"chart_name"`
	ChartVersion     string  `json:"chart_version"`
	PushedAt         *string `json:"pushed_at"`
	CreatedAt        *string `json:"created_at"`
}

func TestCLIPlanAndApplyFixtureFlow(t *testing.T) {
	root := repoRoot(t)
	fixtures := loadFixtures(t, root)
	now := time.Date(2026, 7, 7, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	configPath := filepath.Join(root, "config", "tcr-abc123.yaml")

	t.Run("plan", func(t *testing.T) {
		outputDir := t.TempDir()
		planPath := filepath.Join(outputDir, "cleanup-plan.json")
		reportPath := filepath.Join(outputDir, "cleanup-report.md")

		restore := overrideCLIPlanDeps(fixtures.whitelist, fixtures.chartsByRepo, now)
		defer restore()

		var stdout strings.Builder
		var stderr strings.Builder
		code := cli.Run(context.Background(), []string{
			"plan",
			"--config", configPath,
			"--output", planPath,
			"--report", reportPath,
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("cli.Run(plan) code = %d, stderr = %q", code, stderr.String())
		}

		var plan model.CleanupPlan
		readJSONFile(t, planPath, &plan)

		if plan.SchemaVersion != 1 {
			t.Fatalf("schema_version = %d, want 1", plan.SchemaVersion)
		}
		if !strings.Contains(plan.PlanID, "tcr-abc123") {
			t.Fatalf("plan_id = %q, want to contain tcr-abc123", plan.PlanID)
		}
		if len(plan.Actions) != 1 {
			t.Fatalf("delete actions = %d, want 1", len(plan.Actions))
		}
		if got := plan.Actions[0].Action; got != "delete_chart_version" {
			t.Fatalf("action = %q, want delete_chart_version", got)
		}
		if got := plan.Actions[0].SourceIdentity; got != sourceIdentity("blueking", "stable-charts", "bk-app", "02") {
			t.Fatalf("delete action = %#v", got)
		}

		reportBytes, err := os.ReadFile(reportPath)
		if err != nil {
			t.Fatalf("read cleanup report: %v", err)
		}
		report := string(reportBytes)
		if !strings.Contains(report, "Image deletion is deferred.") {
			t.Fatalf("cleanup report missing image deletion note:\n%s", report)
		}
	})

	t.Run("apply", func(t *testing.T) {
		outputDir := t.TempDir()
		planPath := filepath.Join(outputDir, "cleanup-plan.json")
		planReportPath := filepath.Join(outputDir, "cleanup-report.md")
		applyResultPath := filepath.Join(outputDir, "cleanup-apply-result.json")
		applyReportPath := filepath.Join(outputDir, "cleanup-apply-report.md")

		restorePlan := overrideCLIPlanDeps(fixtures.whitelist, fixtures.chartsByRepo, now)
		defer restorePlan()

		var planStdout strings.Builder
		var planStderr strings.Builder
		planCode := cli.Run(context.Background(), []string{
			"plan",
			"--config", configPath,
			"--output", planPath,
			"--report", planReportPath,
		}, &planStdout, &planStderr)
		if planCode != 0 {
			t.Fatalf("cli.Run(plan) code = %d, stderr = %q", planCode, planStderr.String())
		}

		var plan model.CleanupPlan
		readJSONFile(t, planPath, &plan)

		restoreApply := overrideCLIApplyDeps(fixtures.whitelist, fixtures.chartsByRepo, fixtures.deleteAudit, now)
		defer restoreApply()

		var stdout strings.Builder
		var stderr strings.Builder
		code := cli.Run(context.Background(), []string{
			"apply",
			"--config", configPath,
			"--plan", planPath,
			"--confirm-plan-id", plan.PlanID,
			"--report", applyReportPath,
			"--result", applyResultPath,
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("cli.Run(apply) code = %d, stderr = %q", code, stderr.String())
		}

		var result model.ApplyResult
		readJSONFile(t, applyResultPath, &result)

		if len(result.Deleted) != 1 {
			t.Fatalf("deleted entries = %d, want 1", len(result.Deleted))
		}
		if got := result.Deleted[0].SourceIdentity; got != sourceIdentity("blueking", "stable-charts", "bk-app", "02") {
			t.Fatalf("deleted entry = %#v", got)
		}
		if result.Deleted[0].AuditID == nil || *result.Deleted[0].AuditID != "audit-tcr-abc123-02" {
			t.Fatalf("audit_id = %#v, want audit-tcr-abc123-02", result.Deleted[0].AuditID)
		}

		reportBytes, err := os.ReadFile(applyReportPath)
		if err != nil {
			t.Fatalf("read apply report: %v", err)
		}
		report := string(reportBytes)
		if !strings.Contains(report, "| blueking | stable-charts | bk-app | 02 | deleted | audit-tcr-abc123-02 | null |") {
			t.Fatalf("apply report missing deleted entry row:\n%s", report)
		}
	})
}

func overrideCLIPlanDeps(whitelist model.Whitelist, chartsByRepo map[string][]model.ChartVersion, now time.Time) func() {
	original := cliPlanDeps
	cliPlanDeps.newStore = func(config.Config) (artifact.Store, error) {
		return fixtureStore{whitelist: whitelist}, nil
	}
	cliPlanDeps.newClient = func(config.Config) (tcr.Client, error) {
		return newFixtureClient(chartsByRepo, nil), nil
	}
	cliPlanDeps.now = func() time.Time {
		return now
	}
	return func() {
		cliPlanDeps = original
	}
}

func overrideCLIApplyDeps(whitelist model.Whitelist, chartsByRepo map[string][]model.ChartVersion, deleteAudit map[string]string, now time.Time) func() {
	original := cliApplyDeps
	cliApplyDeps.newStore = func(config.Config) (artifact.Store, error) {
		return fixtureStore{whitelist: whitelist}, nil
	}
	cliApplyDeps.newClient = func(config.Config) (tcr.Client, error) {
		return newFixtureClient(chartsByRepo, deleteAudit), nil
	}
	cliApplyDeps.now = func() time.Time {
		return now
	}
	return func() {
		cliApplyDeps = original
	}
}

func newFixtureClient(chartsByRepo map[string][]model.ChartVersion, deleteAudit map[string]string) *fixtureClient {
	known := make(map[string]model.SourceIdentity)
	for _, charts := range chartsByRepo {
		for _, chart := range charts {
			known[chart.Key()] = chart.SourceIdentity
		}
	}
	deleteAuditCopy := make(map[string]string, len(deleteAudit))
	for key, value := range deleteAudit {
		deleteAuditCopy[key] = value
	}
	return &fixtureClient{
		chartsByRepo: chartsByRepo,
		known:        known,
		deleteAudit:  deleteAuditCopy,
	}
}

type loadedFixtures struct {
	whitelist    model.Whitelist
	chartsByRepo map[string][]model.ChartVersion
	deleteAudit  map[string]string
}

func loadFixtures(t *testing.T, root string) loadedFixtures {
	t.Helper()

	whitelistPath := filepath.Join(root, "testdata", "e2e", "whitelist.json")
	chartsPath := filepath.Join(root, "testdata", "e2e", "charts.json")

	var whitelist model.Whitelist
	readJSONFile(t, whitelistPath, &whitelist)

	var fixture chartsFixture
	readJSONFile(t, chartsPath, &fixture)

	chartsByRepo := make(map[string][]model.ChartVersion)
	deleteAudit := map[string]string{
		sourceIdentity("blueking", "stable-charts", "bk-app", "02").Key(): "audit-tcr-abc123-02",
	}
	for _, item := range fixture.Charts {
		chart := model.ChartVersion{
			SourceIdentity: model.SourceIdentity{
				SourceInstanceID: item.SourceInstanceID,
				SourceNamespace:  item.SourceNamespace,
				SourceRepository: item.SourceRepository,
				ChartName:        item.ChartName,
				ChartVersion:     item.ChartVersion,
			},
			PushedAt:  parseTimePtr(t, item.PushedAt),
			CreatedAt: parseTimePtr(t, item.CreatedAt),
		}
		repoKey := item.SourceNamespace + "/" + item.SourceRepository
		chartsByRepo[repoKey] = append(chartsByRepo[repoKey], chart)
	}

	return loadedFixtures{
		whitelist:    whitelist,
		chartsByRepo: chartsByRepo,
		deleteAudit:  deleteAudit,
	}
}

func readJSONFile(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}

func parseTimePtr(t *testing.T, value *string) *time.Time {
	t.Helper()
	if value == nil {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, *value)
	if err != nil {
		t.Fatalf("parse time %q: %v", *value, err)
	}
	return &parsed
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func sourceIdentity(namespace, repository, chart, version string) model.SourceIdentity {
	return model.SourceIdentity{
		SourceInstanceID: "tcr-abc123",
		SourceNamespace:  namespace,
		SourceRepository: repository,
		ChartName:        chart,
		ChartVersion:     version,
	}
}
