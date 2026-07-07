package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tcr-abc123.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadValidConfig(t *testing.T) {
	path := writeTempConfig(t, `
config_schema_version: 1
environment: tcr-abc123
registry:
  source_name: tcr-gz
  source_instance_id: tcr-abc123
  type: tcr
  credentials:
    secret_id_env: TCR_SECRET_ID
    secret_key_env: TCR_SECRET_KEY
source_repositories:
  - source_namespace: blueking
    source_repository: stable-charts
whitelist_store:
  type: blueking_generic_artifact_repository
  repository: tcr-cleaner-prod
  credentials:
    token_env: BK_ARTIFACT_TOKEN
  latest_key: whitelist/tcr-abc123/latest.json
  history_prefix: whitelist/tcr-abc123/history/
  on_fetch_failed: fail_closed
  on_invalid_json: fail_closed
  on_unsupported_schema: fail_closed
retention:
  recent_days: 90
  min_latest_per_chart: 10
  time_basis: pushed_at_then_created_at
  latest_sort_by: pushed_at_then_created_at
  on_missing_timestamp: keep_chart
safety:
  max_delete_per_repository:
    max_count: 200
    max_percent: 20
  max_delete_per_chart:
    max_count: 10
    max_percent: 30
    on_exceeded: fail_plan
plan:
  expires_after_hours: 24
  apply_revalidates_whitelist: true
  apply_revalidates_source_chart_exists: true
cleanup:
  delete_images: false
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.Environment != "tcr-abc123" {
		t.Fatalf("environment = %q", cfg.Environment)
	}
}

func TestLoadRejectsEnvironmentMismatch(t *testing.T) {
	path := writeTempConfig(t, `
config_schema_version: 1
environment: tcr-other
registry:
  source_instance_id: tcr-abc123
whitelist_store:
  latest_key: whitelist/tcr-other/latest.json
  history_prefix: whitelist/tcr-other/history/
`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "environment must equal registry.source_instance_id") {
		t.Fatalf("expected environment mismatch error, got %v", err)
	}
}

func TestLoadRejectsWhitelistPathMismatch(t *testing.T) {
	path := writeTempConfig(t, `
config_schema_version: 1
environment: tcr-abc123
registry:
  source_instance_id: tcr-abc123
whitelist_store:
  latest_key: whitelist/tcr-other/latest.json
  history_prefix: whitelist/tcr-abc123/history/
`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "whitelist path must include environment segment") {
		t.Fatalf("expected whitelist path error, got %v", err)
	}
}

func TestLoadRejectsApplyWhitelistRevalidationDisabled(t *testing.T) {
	path := writeTempConfig(t, `
config_schema_version: 1
environment: tcr-abc123
registry:
  source_instance_id: tcr-abc123
source_repositories:
  - source_namespace: blueking
    source_repository: stable-charts
whitelist_store:
  latest_key: whitelist/tcr-abc123/latest.json
  history_prefix: whitelist/tcr-abc123/history/
plan:
  apply_revalidates_whitelist: false
  apply_revalidates_source_chart_exists: true
`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "plan.apply_revalidates_whitelist must be true") {
		t.Fatalf("expected apply whitelist revalidation error, got %v", err)
	}
}

func TestLoadRejectsApplySourceExistenceRevalidationOmitted(t *testing.T) {
	path := writeTempConfig(t, `
config_schema_version: 1
environment: tcr-abc123
registry:
  source_instance_id: tcr-abc123
source_repositories:
  - source_namespace: blueking
    source_repository: stable-charts
whitelist_store:
  latest_key: whitelist/tcr-abc123/latest.json
  history_prefix: whitelist/tcr-abc123/history/
plan:
  apply_revalidates_whitelist: true
`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "plan.apply_revalidates_source_chart_exists must be true") {
		t.Fatalf("expected apply source existence revalidation error, got %v", err)
	}
}
