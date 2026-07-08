# TCR Cleaner V1 Go CLI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the v1 `tcr-cleaner` Go CLI that registers release whitelist protection, generates cleanup plans, and applies approved source chart version deletions through provider adapters.

**Architecture:** The CLI is a precompiled Go binary with command handlers over small internal packages. Core safety logic is provider-independent and tested with fakes; Tencent TCR and BlueKing Generic artifact repository integrations sit behind narrow interfaces.

**Tech Stack:** Go 1.22+, standard library CLI parsing, `gopkg.in/yaml.v3` for config, JSON artifacts via `encoding/json`, Markdown reports via string builders, release binary `linux-amd64`.

## Global Constraints

- V1 deletes source chart versions only; it never deletes container images.
- One config maps to exactly one source TCR instance.
- Source chart identity is `source_instance_id + source_namespace + source_repository + chart_name + chart_version`.
- Config files are repo-versioned and named by real TCR instance id, e.g. `config/tcr-abc123.yaml`.
- Top-level `environment` must equal `registry.source_instance_id`.
- Whitelist paths must use the same instance id segment, e.g. `whitelist/tcr-abc123/latest.json`.
- Batch whitelist entries omit `source_instance_id`; CLI injects it from config.
- `plan` is the non-deleting preview; v1 has no `--dry-run`.
- `apply` requires `--confirm-plan-id` matching the plan file.
- BlueKing CI runs a pinned precompiled `linux-amd64` Go binary from release assets.
- V1 does not require checksum verification for the downloaded binary.
- Exact Tencent TCR list/delete API or CLI commands and exact BlueKing Generic artifact API remain integration inputs; core packages must not depend on those details.

---

## File Structure

- Create `go.mod`: module declaration and YAML dependency.
- Create `cmd/tcr-cleaner/main.go`: binary entrypoint and injected version metadata.
- Create `internal/cli/cli.go`: subcommand dispatch and argument parsing.
- Create `internal/version/version.go`: version, commit, build time output.
- Create `internal/config/config.go`: config model, YAML loading, validation, credential reference checks.
- Create `internal/model/model.go`: shared domain and JSON artifact structs.
- Create `internal/tcr/client.go`: source chart listing/deleting interface plus in-memory fake for tests.
- Create `internal/artifact/store.go`: whitelist object store interface plus in-memory fake for tests.
- Create `internal/whitelist/service.go`: whitelist schema validation, exact-match protection, idempotent add/merge, batch entries validation.
- Create `internal/planner/planner.go`: retention rules, repository/chart delete limits, no-op plans.
- Create `internal/apply/apply.go`: plan validation, confirm-plan-id, whitelist revalidation, idempotent delete execution.
- Create `internal/report/report.go`: Markdown cleanup and apply reports.
- Create `internal/jsonfile/jsonfile.go`: atomic JSON read/write helpers for local artifacts.
- Create `config/tcr-abc123.yaml`: non-secret example config matching the design.
- Create `.github/workflows/release.yml` or the repo's BlueKing equivalent once the project standard is chosen; release gates are gofmt, `go test ./...`, `go vet ./...`, `linux-amd64` build.

## Adapter Binding Precondition

Core implementation can proceed immediately with interfaces and fakes.
Production adapter tasks are blocked by ADR 0009 until these concrete
integration choices are documented:

- Tencent TCR list/delete mechanism: exact Tencent Cloud Go SDK calls or exact `tccli` commands for listing source chart versions and deleting one source chart version.
- BlueKing Generic artifact mechanism: exact HTTP/API operations for get latest object, write history snapshot, conditional write latest when available, and read-after-write verification.

Production adapters must not be inferred without exact Tencent TCR and BlueKing
Generic artifact contracts. Do not let unresolved provider details leak into
planner, whitelist, apply, or report packages.

---

### Task 1: Go Module, Binary Entrypoint, Version Command

**Files:**
- Create: `go.mod`
- Create: `cmd/tcr-cleaner/main.go`
- Create: `internal/cli/cli.go`
- Create: `internal/version/version.go`
- Test: `internal/version/version_test.go`

**Interfaces:**
- Produces: `cli.Run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int`
- Produces: `version.Info{Version string, Commit string, BuildTime string}`
- Produces: `version.Write(io.Writer, Info) error`

- [x] **Step 1: Write version unit test**

Create `internal/version/version_test.go`:

```go
package version

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteIncludesVersionCommitAndBuildTime(t *testing.T) {
	var out bytes.Buffer
	err := Write(&out, Info{
		Version:   "v0.1.0",
		Commit:    "abc123",
		BuildTime: "2026-07-07T10:00:00Z",
	})
	if err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	got := out.String()
	for _, want := range []string{"version: v0.1.0", "commit: abc123", "build_time: 2026-07-07T10:00:00Z"} {
		if !strings.Contains(got, want) {
			t.Fatalf("version output missing %q in %q", want, got)
		}
	}
}
```

- [x] **Step 2: Run failing test**

Run: `go test ./internal/version`

Expected: fail because package does not exist.

- [x] **Step 3: Implement version package**

Create `internal/version/version.go`:

```go
package version

import (
	"fmt"
	"io"
)

type Info struct {
	Version   string
	Commit    string
	BuildTime string
}

func Write(w io.Writer, info Info) error {
	_, err := fmt.Fprintf(w, "version: %s\ncommit: %s\nbuild_time: %s\n", info.Version, info.Commit, info.BuildTime)
	return err
}
```

- [x] **Step 4: Add CLI dispatch and main**

Create `internal/cli/cli.go`:

```go
package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/shpdnkti/tcr-cleaner/internal/version"
)

type Deps struct {
	Version version.Info
}

func Run(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer, deps Deps) int {
	_ = ctx
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: tcr-cleaner <version|validate-config|whitelist|plan|apply>")
		return 2
	}
	switch args[0] {
	case "version":
		if err := version.Write(stdout, deps.Version); err != nil {
			fmt.Fprintf(stderr, "write version: %v\n", err)
			return 1
		}
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}
```

Create `cmd/tcr-cleaner/main.go`:

```go
package main

import (
	"context"
	"os"

	"github.com/shpdnkti/tcr-cleaner/internal/cli"
	"github.com/shpdnkti/tcr-cleaner/internal/version"
)

var (
	versionValue = "dev"
	commitValue = "unknown"
	buildTime    = "unknown"
)

func main() {
	code := cli.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, cli.Deps{
		Version: version.Info{
			Version:   versionValue,
			Commit:    commitValue,
			BuildTime: buildTime,
		},
	})
	os.Exit(code)
}
```

Create `go.mod`:

```go
module github.com/shpdnkti/tcr-cleaner

go 1.22
```

- [x] **Step 5: Verify**

Run: `go test ./...`

Expected: pass.

Run: `go run ./cmd/tcr-cleaner version`

Expected: output contains `version`, `commit`, and `build_time`.

- [x] **Step 6: Commit**

```bash
git add go.mod cmd/tcr-cleaner/main.go internal/cli/cli.go internal/version/version.go internal/version/version_test.go
git commit -m "feat: scaffold go cli version command"
```

---

### Task 2: Config Loader and Validation

**Files:**
- Modify: `go.mod`
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`
- Create: `config/tcr-abc123.yaml`

**Interfaces:**
- Consumes: none from earlier tasks.
- Produces: `config.Load(path string) (config.Config, error)`
- Produces: `config.Config` with `Environment`, `Registry`, `SourceRepositories`, `WhitelistStore`, `Retention`, `Safety`, `Plan`, `Cleanup`.

- [x] **Step 1: Add failing config tests**

Create `internal/config/config_test.go`:

```go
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
```

- [x] **Step 2: Run failing test**

Run: `go test ./internal/config`

Expected: fail because package does not exist.

- [x] **Step 3: Implement config loader**

Create `internal/config/config.go` with typed structs, YAML decode, and validation. Use `gopkg.in/yaml.v3`.

```go
package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	SchemaVersion      int                `yaml:"config_schema_version"`
	Environment        string             `yaml:"environment"`
	Registry           Registry           `yaml:"registry"`
	SourceRepositories []SourceRepository `yaml:"source_repositories"`
	WhitelistStore     WhitelistStore     `yaml:"whitelist_store"`
	Retention          Retention          `yaml:"retention"`
	Safety             Safety             `yaml:"safety"`
	Plan               Plan               `yaml:"plan"`
	Cleanup            Cleanup            `yaml:"cleanup"`
}

type Registry struct {
	SourceName       string      `yaml:"source_name"`
	SourceInstanceID string      `yaml:"source_instance_id"`
	Type             string      `yaml:"type"`
	Credentials      Credentials `yaml:"credentials"`
}

type Credentials struct {
	SecretIDEnv  string `yaml:"secret_id_env"`
	SecretKeyEnv string `yaml:"secret_key_env"`
	TokenEnv     string `yaml:"token_env"`
}

type SourceRepository struct {
	SourceNamespace  string `yaml:"source_namespace"`
	SourceRepository string `yaml:"source_repository"`
}

type WhitelistStore struct {
	Type                string      `yaml:"type"`
	Repository          string      `yaml:"repository"`
	Credentials         Credentials `yaml:"credentials"`
	LatestKey           string      `yaml:"latest_key"`
	HistoryPrefix       string      `yaml:"history_prefix"`
	OnFetchFailed       string      `yaml:"on_fetch_failed"`
	OnInvalidJSON       string      `yaml:"on_invalid_json"`
	OnUnsupportedSchema string      `yaml:"on_unsupported_schema"`
}

type Retention struct {
	RecentDays        int    `yaml:"recent_days"`
	MinLatestPerChart int    `yaml:"min_latest_per_chart"`
	TimeBasis         string `yaml:"time_basis"`
	LatestSortBy      string `yaml:"latest_sort_by"`
	OnMissingTimestamp string `yaml:"on_missing_timestamp"`
}

type Safety struct {
	MaxDeletePerRepository DeleteLimit `yaml:"max_delete_per_repository"`
	MaxDeletePerChart      DeleteLimit `yaml:"max_delete_per_chart"`
}

type DeleteLimit struct {
	MaxCount   int    `yaml:"max_count"`
	MaxPercent int    `yaml:"max_percent"`
	OnExceeded string `yaml:"on_exceeded"`
}

type Plan struct {
	ExpiresAfterHours              int  `yaml:"expires_after_hours"`
	ApplyRevalidatesWhitelist      bool `yaml:"apply_revalidates_whitelist"`
	ApplyRevalidatesSourceChartExists bool `yaml:"apply_revalidates_source_chart_exists"`
}

type Cleanup struct {
	DeleteImages bool `yaml:"delete_images"`
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if c.SchemaVersion != 1 {
		return fmt.Errorf("config_schema_version must be 1")
	}
	if c.Environment == "" {
		return fmt.Errorf("environment is required")
	}
	if c.Registry.SourceInstanceID == "" {
		return fmt.Errorf("registry.source_instance_id is required")
	}
	if c.Environment != c.Registry.SourceInstanceID {
		return fmt.Errorf("environment must equal registry.source_instance_id")
	}
	segment := "whitelist/" + c.Environment + "/"
	if !strings.HasPrefix(c.WhitelistStore.LatestKey, segment) || !strings.HasPrefix(c.WhitelistStore.HistoryPrefix, segment) {
		return fmt.Errorf("whitelist path must include environment segment %q", segment)
	}
	if len(c.SourceRepositories) == 0 {
		return fmt.Errorf("source_repositories must contain at least one repository")
	}
	seen := map[string]bool{}
	for _, repo := range c.SourceRepositories {
		key := repo.SourceNamespace + "/" + repo.SourceRepository
		if repo.SourceNamespace == "" || repo.SourceRepository == "" {
			return fmt.Errorf("source repository namespace and repository are required")
		}
		if seen[key] {
			return fmt.Errorf("duplicate source repository %s", key)
		}
		seen[key] = true
	}
	return nil
}

func (c Config) AllowsRepository(namespace, repository string) bool {
	for _, repo := range c.SourceRepositories {
		if repo.SourceNamespace == namespace && repo.SourceRepository == repository {
			return true
		}
	}
	return false
}
```

- [x] **Step 4: Add dependency and example config**

Run: `go get gopkg.in/yaml.v3`

Create `config/tcr-abc123.yaml` using the example from `docs/tcr-cleaner-v1-design.md`.

- [x] **Step 5: Verify**

Run: `gofmt -w internal/config/config.go internal/config/config_test.go`

Run: `go test ./...`

Expected: pass.

- [x] **Step 6: Commit**

```bash
git add go.mod go.sum internal/config config/tcr-abc123.yaml
git commit -m "feat: add repo-versioned config validation"
```

---

### Task 3: Shared Models and JSON Artifact Contracts

**Files:**
- Create: `internal/model/model.go`
- Create: `internal/jsonfile/jsonfile.go`
- Test: `internal/model/model_test.go`

**Interfaces:**
- Produces: `model.SourceIdentity`
- Produces: `model.Whitelist`
- Produces: `model.CleanupPlan`
- Produces: `model.ApplyResult`
- Produces: `jsonfile.Read(path string, v any) error`
- Produces: `jsonfile.Write(path string, v any) error`

- [x] **Step 1: Write schema tests**

Create `internal/model/model_test.go`:

```go
package model

import (
	"encoding/json"
	"testing"
)

func TestSourceIdentityKeyIncludesInstanceRepositoryAndVersion(t *testing.T) {
	id := SourceIdentity{
		SourceInstanceID: "tcr-abc123",
		SourceNamespace:  "blueking",
		SourceRepository: "stable-charts",
		ChartName:        "bk-foo",
		ChartVersion:     "1.2.3",
	}
	if got, want := id.Key(), "tcr-abc123|blueking|stable-charts|bk-foo|1.2.3"; got != want {
		t.Fatalf("Key() = %q, want %q", got, want)
	}
}

func TestCleanupPlanCarriesSchemaVersionAndEnvironment(t *testing.T) {
	plan := CleanupPlan{SchemaVersion: 1, Environment: "tcr-abc123", PlanID: "20260707-100000-tcr-abc123"}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if decoded["schema_version"].(float64) != 1 || decoded["environment"].(string) != "tcr-abc123" {
		t.Fatalf("unexpected JSON: %s", data)
	}
}
```

- [x] **Step 2: Implement models**

Create `internal/model/model.go` with JSON structs matching the design:

```go
package model

import "time"

type SourceIdentity struct {
	SourceInstanceID string `json:"source_instance_id"`
	SourceNamespace  string `json:"source_namespace"`
	SourceRepository string `json:"source_repository"`
	ChartName        string `json:"chart_name"`
	ChartVersion     string `json:"chart_version"`
}

func (s SourceIdentity) Key() string {
	return s.SourceInstanceID + "|" + s.SourceNamespace + "|" + s.SourceRepository + "|" + s.ChartName + "|" + s.ChartVersion
}

type Whitelist struct {
	SchemaVersion int              `json:"schema_version"`
	Environment   string           `json:"environment"`
	UpdatedAt     string           `json:"updated_at"`
	Entries       []WhitelistEntry `json:"entries"`
}

type WhitelistEntry struct {
	SourceIdentity
	Source                          string `json:"source"`
	ReleasedAt                      string `json:"released_at,omitempty"`
	Commit                          string `json:"commit,omitempty"`
	Operator                        string `json:"operator,omitempty"`
	Reason                          string `json:"reason,omitempty"`
	TicketURL                       string `json:"ticket_url,omitempty"`
	RegisteredWithoutSourcePresence bool   `json:"registered_without_source_presence"`
}

type ChartVersion struct {
	SourceIdentity
	PushedAt  *time.Time
	CreatedAt *time.Time
}

type CleanupPlan struct {
	SchemaVersion     int                `json:"schema_version"`
	PlanID            string             `json:"plan_id"`
	Environment       string             `json:"environment"`
	CreatedAt         string             `json:"created_at"`
	ExpiresAt         string             `json:"expires_at"`
	SourceInstanceID  string             `json:"source_instance_id"`
	SourceName        string             `json:"source_name,omitempty"`
	SourceRepositories []SourceRepository `json:"source_repositories"`
	CleanupTarget     string             `json:"cleanup_target"`
	TargetDeletion    string             `json:"target_deletion"`
	ImageCleanup      string             `json:"image_cleanup"`
	Summary           PlanSummary        `json:"summary"`
	Actions           []PlanAction       `json:"actions"`
}

type SourceRepository struct {
	SourceNamespace  string `json:"source_namespace"`
	SourceRepository string `json:"source_repository"`
}

type PlanSummary struct {
	TotalChartVersions              int                   `json:"total_chart_versions"`
	DeleteChartVersions             int                   `json:"delete_chart_versions"`
	DeleteLimitsByRepository        []RepositoryLimitCheck `json:"delete_limits_by_repository"`
	DeleteLimitsByChart             []ChartLimitCheck      `json:"delete_limits_by_chart"`
	ProtectedByWhitelist            int                   `json:"protected_by_whitelist"`
	ProtectedByRecentDays           int                   `json:"protected_by_recent_days"`
	ProtectedByLatestPerChart       int                   `json:"protected_by_latest_per_chart"`
	ProtectedByMissingTimestamp     int                   `json:"protected_by_missing_timestamp"`
}

type RepositoryLimitCheck struct {
	SourceRepository    string `json:"source_repository"`
	ScannedChartVersions int   `json:"scanned_chart_versions"`
	DeleteChartVersions  int   `json:"delete_chart_versions"`
	MaxCount             int   `json:"max_count"`
	MaxPercent           int   `json:"max_percent"`
	Passed               bool  `json:"passed"`
}

type ChartLimitCheck struct {
	SourceRepository     string `json:"source_repository"`
	ChartName            string `json:"chart_name"`
	ScannedChartVersions int    `json:"scanned_chart_versions"`
	DeleteChartVersions  int    `json:"delete_chart_versions"`
	MaxCount             int    `json:"max_count"`
	MaxPercent           int    `json:"max_percent"`
	Passed               bool   `json:"passed"`
}

type PlanAction struct {
	Action                   string `json:"action"`
	SourceIdentity
	EffectiveTimestamp       string `json:"effective_timestamp"`
	EffectiveTimestampSource string `json:"effective_timestamp_source"`
	Reason                   string `json:"reason"`
	ImageCleanup             string `json:"image_cleanup"`
}

type ApplyResult struct {
	SchemaVersion int           `json:"schema_version"`
	Environment   string        `json:"environment"`
	PlanID        string        `json:"plan_id"`
	Deleted       []ApplyEntry  `json:"deleted"`
	Skipped       []ApplyEntry  `json:"skipped"`
	Failed        []ApplyEntry  `json:"failed"`
}

type ApplyEntry struct {
	SourceIdentity
	Status          string  `json:"status"`
	AuditID         *string `json:"audit_id"`
	Message         string  `json:"message,omitempty"`
}
```

- [x] **Step 3: Implement JSON helpers**

Create `internal/jsonfile/jsonfile.go`:

```go
package jsonfile

import (
	"encoding/json"
	"os"
)

func Read(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func Write(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0600)
}
```

- [x] **Step 4: Verify**

Run: `gofmt -w internal/model/model.go internal/model/model_test.go internal/jsonfile/jsonfile.go`

Run: `go test ./...`

Expected: pass.

- [x] **Step 5: Commit**

```bash
git add internal/model internal/jsonfile
git commit -m "feat: define v1 json artifact models"
```

---

### Task 4: Whitelist Add Core With Fake Store

**Files:**
- Create: `internal/artifact/store.go`
- Create: `internal/whitelist/service.go`
- Test: `internal/whitelist/service_test.go`
- Modify: `internal/cli/cli.go`

**Interfaces:**
- Consumes: `config.Config`, `model.Whitelist`, `model.SourceIdentity`.
- Produces: `artifact.Store` with `Get`, `PutHistory`, `PutLatest`, `VerifyLatestContains`.
- Produces: `whitelist.Add(ctx, cfg, store, tcrClient, request) (Result, error)`.

- [x] **Step 1: Write whitelist tests**

Create tests for:

- Reject batch entries without `entries_schema_version: 1`.
- Reject unknown `source_namespace + source_repository`.
- Release CI requires source chart existence.
- Manual backfill allows absent only with `allow_absent`.
- Existing audit-field conflicts produce warning, not failure.
- Result JSON uses `schema_version: 1`.

Run: `go test ./internal/whitelist`

Expected: fail because package does not exist.

- [x] **Step 2: Implement artifact store interface**

Create `internal/artifact/store.go`:

```go
package artifact

import (
	"context"

	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

type Store interface {
	GetLatest(ctx context.Context) (model.Whitelist, error)
	PutHistory(ctx context.Context, key string, whitelist model.Whitelist) error
	PutLatest(ctx context.Context, whitelist model.Whitelist) error
	VerifyLatestContains(ctx context.Context, ids []model.SourceIdentity) error
}
```

- [x] **Step 3: Implement whitelist service**

Implement request structs:

```go
type AddRequest struct {
	Source       string
	Commit       string
	Operator     string
	Reason       string
	TicketURL    string
	Entries      []EntryRequest
}

type EntryRequest struct {
	SourceNamespace  string
	SourceRepository string
	ChartName        string
	ChartVersion     string
	AllowAbsent      bool
	Reason           string
	TicketURL        string
}
```

Implementation rules:

- Inject `cfg.Registry.SourceInstanceID` into every entry.
- Use `cfg.AllowsRepository`.
- Call `tcr.Exists(ctx, identity)` unless manual backfill allows absent.
- Merge by `SourceIdentity.Key()`.
- Fill empty audit fields only.
- Preserve existing non-empty audit fields and add warning `already_exists_conflict_ignored`.
- Write history before latest.
- Verify latest contains requested identities after write.

- [x] **Step 4: Wire minimal CLI command**

Extend `internal/cli/cli.go` to parse:

```text
whitelist add --config ... --namespace ... --repository ... --chart ... --version ... --source ... --result ...
whitelist add --config ... --entries ... --source ... --result ...
```

For this task, use an in-memory fake store and fake TCR only in tests. Production store wiring is a later adapter task.

- [x] **Step 5: Verify**

Run: `gofmt -w internal/artifact internal/whitelist internal/cli`

Run: `go test ./...`

Expected: pass.

- [x] **Step 6: Commit**

```bash
git add internal/artifact internal/whitelist internal/cli
git commit -m "feat: add whitelist registration core"
```

---

### Task 5: Planner Core

**Files:**
- Create: `internal/tcr/client.go`
- Create: `internal/planner/planner.go`
- Test: `internal/planner/planner_test.go`
- Modify: `internal/cli/cli.go`

**Interfaces:**
- Produces: `tcr.Client` with `ListChartVersions`, `Exists`, `Delete`.
- Produces: `planner.Build(ctx, cfg, whitelist, charts, now) (model.CleanupPlan, DebugKept, error)`.

- [x] **Step 1: Write planner tests**

Cover these exact cases:

- Whitelisted source chart version is kept by full identity match.
- Same chart/version in another repository is not protected by a different repository's whitelist entry.
- Effective timestamp uses `pushed_at`, falling back to `created_at`.
- Missing timestamps are kept.
- Latest 10 are kept by effective timestamp, with `chart_version` descending tie-breaker.
- Repository delete limit is calculated per repository.
- Per-chart delete limit is calculated per `source_repository + chart_name`.
- Any repository or chart limit breach fails the whole plan.
- No delete candidates returns plan with `delete_chart_versions: 0`.
- Whitelist entries absent in configured repositories are reported as `whitelisted_but_absent`.

- [x] **Step 2: Implement TCR interface**

Create `internal/tcr/client.go`:

```go
package tcr

import (
	"context"

	"github.com/shpdnkti/tcr-cleaner/internal/model"
)

type Client interface {
	ListChartVersions(ctx context.Context, namespace string, repository string) ([]model.ChartVersion, error)
	Exists(ctx context.Context, id model.SourceIdentity) (bool, error)
	Delete(ctx context.Context, id model.SourceIdentity) (DeleteResult, error)
}

type DeleteResult struct {
	AuditID *string
}
```

- [x] **Step 3: Implement planner**

Implementation details:

- Build a protected set from whitelist entries matching configured repositories.
- For each chart version, compute effective timestamp:
  - `pushed_at` when present.
  - Else `created_at`.
  - Else keep with `missing_timestamp`.
- Group by `source_repository + chart_name`.
- Sort each group by effective timestamp descending, then `chart_version` descending.
- Keep first `min_latest_per_chart`.
- Delete only versions outside whitelist, recent window, latest N, and missing timestamp.
- Enforce repository and chart limits after candidate selection.
- Generate `plan_id` using `YYYYMMDD-HHMMSS-${source_instance_id}`.

- [x] **Step 4: Wire `plan` command with fake adapter in tests**

CLI parses:

```text
plan --config config/tcr-abc123.yaml --output cleanup-plan.json --report cleanup-report.md [--debug-kept-output kept.json]
```

The command implementation calls package-level dependencies so tests can inject fake TCR and fake whitelist store.

- [x] **Step 5: Verify**

Run: `gofmt -w internal/tcr internal/planner internal/cli`

Run: `go test ./...`

Expected: pass.

- [x] **Step 6: Commit**

```bash
git add internal/tcr internal/planner internal/cli
git commit -m "feat: add cleanup planner core"
```

---

### Task 6: Markdown Reports

**Files:**
- Create: `internal/report/report.go`
- Test: `internal/report/report_test.go`
- Modify: `internal/planner/planner.go`
- Modify: `internal/apply/apply.go` after Task 7 exists.

**Interfaces:**
- Produces: `report.Cleanup(plan model.CleanupPlan, reportData planner.ReportData) string`
- Produces: `report.Apply(result model.ApplyResult) string`

- [x] **Step 1: Write report tests**

Tests assert cleanup report contains:

- Source instance id and source name.
- Every configured source repository, including zero-delete repositories.
- Deletion table grouped by `source_repository`, then `chart_name`.
- Effective timestamp and timestamp source.
- Retention counts by reason.
- `whitelisted_but_absent`.
- Plan expiration.
- Note that image deletion is deferred.

- [x] **Step 2: Implement cleanup report**

Generate Markdown with deterministic ordering. Do not list every kept chart by default.

- [x] **Step 3: Implement apply report**

Generate Markdown with deleted, skipped, failed sections and audit id values when present; show `null` when absent.

- [x] **Step 4: Verify**

Run: `gofmt -w internal/report`

Run: `go test ./...`

Expected: pass.

- [x] **Step 5: Commit**

```bash
git add internal/report internal/planner
git commit -m "feat: add markdown reports"
```

---

### Task 7: Apply Core

**Files:**
- Create: `internal/apply/apply.go`
- Test: `internal/apply/apply_test.go`
- Modify: `internal/cli/cli.go`

**Interfaces:**
- Consumes: `model.CleanupPlan`, `model.Whitelist`, `tcr.Client`.
- Produces: `apply.Run(ctx, cfg, plan, confirmPlanID, whitelist, tcrClient, now) (model.ApplyResult, error)`.

- [x] **Step 1: Write apply tests**

Cover these cases:

- Missing `--confirm-plan-id` fails.
- Mismatched `--confirm-plan-id` fails.
- Expired plan fails.
- Unsupported plan schema fails.
- Newly whitelisted action is skipped.
- Already absent source chart version is `skipped_already_absent`.
- Unverifiable source identity is skipped.
- Delete failure stops further deletions and returns non-zero error.
- No-op plan exits success with empty deleted list.

- [x] **Step 2: Implement apply package**

Rules:

- Validate `schema_version == 1`.
- Validate `confirmPlanID == plan.PlanID`.
- Validate `now <= expires_at`.
- Re-fetch whitelist before delete.
- Check each action still exists before delete.
- Delete sequentially.
- Stop after first delete error.
- Record `AuditID` from TCR delete result when present; otherwise `null`.

- [x] **Step 3: Wire CLI apply command**

CLI parses:

```text
apply --config config/tcr-abc123.yaml --plan cleanup-plan.json --confirm-plan-id "$PLAN_ID" --report cleanup-apply-report.md --result cleanup-apply-result.json
```

Exit codes:

- `0` for complete success and no-op.
- `1` for safety/runtime failure.
- `2` for usage/config validation failure.

- [x] **Step 4: Verify**

Run: `gofmt -w internal/apply internal/cli`

Run: `go test ./...`

Expected: pass.

- [x] **Step 5: Commit**

```bash
git add internal/apply internal/cli
git commit -m "feat: add approved apply execution"
```

---

### Task 8: Production Adapters (Blocked)

**Files:**
- Create: `internal/tcr/tencent.go`
- Create: `internal/artifact/blueking.go`
- Test: `internal/tcr/tencent_test.go`
- Test: `internal/artifact/blueking_test.go`
- Modify: `internal/cli/cli.go`

**Interfaces:**
- Implements: `tcr.Client`
- Implements: `artifact.Store`

- [ ] **Step 1: Resolve adapter command/API contract**

Update or supersede `docs/adr/0009-provider-adapter-contracts-required.md` after
confirming:

- Exact Tencent TCR list command/API response fields for chart version, `pushed_at`, `created_at`.
- Exact Tencent TCR delete command/API response and audit id field.
- Exact BlueKing Generic artifact get/put APIs and whether conditional writes are supported.

ADR 0009 currently blocks production adapter code because these provider details
affect deletion safety. Do not implement production adapters from guessed
Tencent TCR or BlueKing Generic artifact behavior.

- [ ] **Step 2: Implement Tencent adapter tests with fake command/server**

Use a fake `CommandRunner` or `httptest.Server` depending on ADR 0009. Tests must parse:

- Two chart versions with timestamps.
- Missing timestamp behavior.
- Delete success with audit id.
- Delete failure with provider error.

- [ ] **Step 3: Implement BlueKing artifact adapter tests**

Tests must cover:

- Fetch latest whitelist.
- Write history snapshot.
- Conditional latest write when supported.
- Read-after-write verification when conditional write is unavailable.
- Redacted error output for token-auth failures.

- [ ] **Step 4: Implement adapters**

Adapters convert provider payloads to internal models and return typed errors. They must not decide retention, whitelist, or apply policy.

- [ ] **Step 5: Wire real adapters from config**

After ADR 0009 is resolved or superseded with exact contracts, CLI uses
production adapters by default. Unit tests keep using fakes.

- [ ] **Step 6: Verify**

Run: `gofmt -w internal/tcr internal/artifact internal/cli`

Run: `go test ./...`

Expected: pass.

- [ ] **Step 7: Commit**

```bash
git add docs/adr/0009-provider-adapter-contracts-required.md internal/tcr internal/artifact internal/cli
git commit -m "feat: add provider adapters"
```

---

### Task 9: Release Pipeline and Binary Build

**Files:**
- Create: `.github/workflows/release.yml` or BlueKing release pipeline config file used by this repo.
- Create: `scripts/build-release.sh`
- Test: command-level verification from shell.

**Interfaces:**
- Produces: `tcr-cleaner-linux-amd64` release asset.
- Produces: version metadata via `-ldflags`.

- [x] **Step 1: Add build script**

Create `scripts/build-release.sh`:

```bash
#!/usr/bin/env bash
set -euo pipefail

version="${TCR_CLEANER_VERSION:?TCR_CLEANER_VERSION is required}"
commit="$(git rev-parse --short=12 HEAD)"
build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

GOOS=linux GOARCH=amd64 go build \
  -ldflags "-X main.versionValue=${version} -X main.commitValue=${commit} -X main.buildTime=${build_time}" \
  -o dist/tcr-cleaner-linux-amd64 \
  ./cmd/tcr-cleaner
```

- [x] **Step 2: Add release gates**

Pipeline runs:

```bash
test -z "$(gofmt -l .)"
go test ./...
go vet ./...
TCR_CLEANER_VERSION="${GIT_TAG}" scripts/build-release.sh
```

- [x] **Step 3: Verify locally**

Run:

```bash
mkdir -p dist
TCR_CLEANER_VERSION=v0.1.0 scripts/build-release.sh
./dist/tcr-cleaner-linux-amd64 version
```

Expected: version output includes `v0.1.0`, current commit, and build time.

- [x] **Step 4: Commit**

```bash
git add scripts/build-release.sh .github/workflows/release.yml
git commit -m "ci: build release binary"
```

---

### Task 10: End-to-End Fixture Tests and Documentation Sync

**Files:**
- Create: `testdata/e2e/whitelist.json`
- Create: `testdata/e2e/charts.json`
- Create: `internal/e2e/e2e_test.go`
- Modify: `docs/tcr-cleaner-v1-design.md` only if implementation names drift.

**Interfaces:**
- Consumes: CLI binary commands.
- Produces: regression coverage for the v1 happy path.

- [x] **Step 1: Create fixtures**

Fixtures include:

- Two repositories.
- One whitelisted chart version.
- One recent chart version.
- One latest-10 protected chart version.
- One missing timestamp chart version.
- One delete candidate.

- [x] **Step 2: Test plan command**

Run `plan` against fixtures using fake adapters and assert:

- `cleanup-plan.json` has `schema_version: 1`.
- `plan_id` contains `tcr-abc123`.
- one delete action is present.
- `cleanup-report.md` contains image deletion deferred note.

- [x] **Step 3: Test apply command**

Run `apply --confirm-plan-id` against generated plan and fake TCR delete. Assert:

- `cleanup-apply-result.json` has one deleted entry.
- audit id is recorded when fake TCR returns it.
- Markdown report lists deleted entry.

- [x] **Step 4: Verify**

Run:

```bash
test -z "$(gofmt -l .)"
go test ./...
go vet ./...
```

Expected: all pass.

- [x] **Step 5: Commit**

```bash
git add testdata internal/e2e docs/tcr-cleaner-v1-design.md
git commit -m "test: cover v1 cleanup flow"
```

---

## Self-Review

**Spec coverage:** The plan covers Go binary distribution, config validation, source identity, whitelist registration, planning, reporting, apply, release gates, and provider adapter boundaries.

**Known integration dependency:** Production deletion cannot be safely completed until exact Tencent TCR list/delete and BlueKing Generic artifact APIs are confirmed and ADR 0009 is updated or superseded.

**Gap scan:** The plan avoids unresolved implementation gaps in core packages. Provider adapter details are isolated as an explicit binding precondition rather than hidden inside core tasks.

**Type consistency:** `source_instance_id`, `source_namespace`, `source_repository`, `chart_name`, and `chart_version` are the only identity fields used in models, whitelist, plan, and apply artifacts.
