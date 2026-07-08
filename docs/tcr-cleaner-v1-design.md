# TCR Cleaner V1 Design

## Background

Current artifact flow:

```text
internal CI build -> tcr-gz dev instance -> tcr-sh production instance
```

Continuous CI creates many chart and image artifacts. The immediate production problem is that chart index listing in `tcr-sh` has become slow. Cleanup must not affect software that has already been released externally.

All chart builds originate in the dev registry `tcr-gz`. Release flows synchronize
selected source chart versions to target registries such as `tcr-sh`. Delete
events can also be configured to synchronize from the source to target registries.

## V1 Goal

Reduce production chart index pressure by deleting old, unprotected source chart
versions from `tcr-gz` and relying on configured delete event synchronization to
remove synchronized target copies.

Cleanup is scoped by source repository. A single cleanup run can include multiple
configured source repositories, but v1 never treats an entire source namespace as
one implicit cleanup pool.

Each v1 config maps to exactly one source TCR instance. Cleaning multiple TCR
instances requires separate configs and separate pipeline runs.

## Non Goals

- Do not delete container images in v1.
- Do not infer release status from chart contents.
- Do not apply cleanup automatically without approval.
- Do not delete target registry copies directly in v1.
- Do not validate delete event synchronization during `plan` or `apply`.

## Core Safety Rules

V1 only deletes a source chart version when it is provably outside every
protection rule.

Protection rules:

1. Keep every whitelisted source chart version.
2. Keep chart versions whose effective timestamp is in the most recent 90 days.
3. Keep the latest 10 versions per `source_repository + chart_name`.
4. Keep chart versions with missing or unreliable timestamp metadata.
5. Fail closed if the whitelist cannot be fetched.
6. Fail closed if the whitelist JSON is invalid, has an unsupported schema, or
   cannot be validated.
7. Fail the plan if the deletion count exceeds configured limits.
8. Require manual approval before apply.
9. Expire cleanup plans after 24 hours.
10. Revalidate whitelist, source chart existence, and source identity before apply.

## Scope

```yaml
scope:
  source_instance_id: tcr-abc123
  source_repositories:
    - source_namespace: blueking
      source_repository: stable-charts
    - source_namespace: blueking
      source_repository: preview-charts
  cleanup_target: source_chart_versions
  target_deletion: delete_event_synchronization
  image_cleanup: deferred
```

Before a source repository is enabled for cleanup, operators must manually
confirm once that delete event synchronization from the source repository to its
target repositories is configured as intended. V1 does not validate that
synchronization during `plan` or `apply`.

The one-time confirmation is recorded in the repository onboarding change ticket
or operations record. It is not a required field in the cleanup config and is not
validated by the CLI.

## TCR Access Layer

Planner and apply logic must depend on a `TcrClient` abstraction, not on shelling
out to `helm` or embedding cloud-provider calls directly in cleanup rules.

V1 should implement the access layer with Tencent Cloud TCR API or CLI support
for listing source chart versions and deleting approved source chart versions. This keeps
cleanup rules testable while isolating provider-specific authentication,
pagination, deletion behavior, and error handling.

Production Tencent TCR and BlueKing Generic artifact adapters are intentionally
blocked until exact provider contracts are documented. Production adapters must
not be inferred from generic registry behavior or guessed API/CLI shapes. See
ADR 0009 for the adapter contract stop rule.

`helm` is not part of the v1 deletion path. It may be used in a later
report-only image-reference design, but v1 source chart deletion must go through
the TCR access layer.

## Retention Policy

```yaml
retention:
  whitelist: permanent
  recent_days: 90
  min_latest_per_chart: 10
  time_basis: pushed_at_then_created_at
  latest_sort_by: pushed_at_then_created_at
  on_missing_timestamp: keep_chart
```

Latest-per-chart retention is evaluated inside each configured source repository
and must sort by source registry metadata, not by chart version string. For both
recent-window and latest-per-chart rules, v1 uses `pushed_at` first and falls
back to `created_at` when `pushed_at` is unavailable. If neither timestamp is
present or reliable, v1 keeps that chart version. When both timestamps are
present, `pushed_at` wins even if it is much newer than `created_at`; a recently
repushed chart version re-enters the recent retention window.

V1 does not parse semantic versions or build numbers for retention ordering.
`chart_version` is an identity field only.

If multiple chart versions in the same `source_repository + chart_name` have the
same effective timestamp, latest-per-chart ordering uses `chart_version`
descending as a deterministic tie-breaker only. This tie-breaker is for stable
planning and tests; it does not give the version string semantic ordering
meaning.

## Delete Limits

```yaml
safety:
  max_delete_per_repository:
    max_count: 200
    max_percent: 20
  max_delete_per_chart:
    max_count: 10
    max_percent: 30
    on_exceeded: fail_plan
```

The planner should fail before producing an applicable plan when any repository
or per-chart limit is exceeded. Repository percentage is calculated separately
for each configured `source_repository`, using only chart versions scanned from
that repository as the denominator. Per-chart percentage is calculated against
scanned source versions of that `source_repository + chart_name`. Any repository
or per-chart limit breach fails the whole plan, not just that repository or
chart.

## Whitelist Store

The whitelist is stored in a BlueKing or BlueKing CI Generic artifact repository.
Release CI writes it after external publishing succeeds. Scheduled cleanup CI
reads it.

Whitelist entries are keyed by source chart identity:

```text
source_instance_id + source_namespace + source_repository + chart_name + chart_version
```

Target registries are not part of the protection key and are not direct cleanup
targets in v1. Cleanup evaluates source chart versions directly.

Whitelist protection requires an exact match on the full source chart identity.
The same `chart_name + chart_version` in another `source_repository` is not
protected by a whitelist entry for a different repository.

Suggested layout:

```text
artifact repository: tcr-cleaner-prod

keys:
  whitelist/tcr-abc123/latest.json
  whitelist/tcr-abc123/history/20260707T100000+0800-${PIPELINE_ID}.json
```

Suggested `latest.json`:

```json
{
  "schema_version": 1,
  "environment": "tcr-abc123",
  "updated_at": "2026-07-07T10:00:00+08:00",
  "entries": [
    {
      "source_instance_id": "tcr-abc123",
      "source_namespace": "blueking",
      "source_repository": "stable-charts",
      "chart_name": "bk-foo",
      "chart_version": "1.2.3-build.456",
      "source": "release-ci",
      "released_at": "2026-07-07T10:00:00+08:00",
      "commit": "abc123",
      "operator": "pipeline-or-user",
      "reason": "external release",
      "ticket_url": "https://example.com/change/123",
      "registered_without_source_presence": false
    }
  ]
}
```

V1 only supports whitelist `schema_version: 1`. Missing `schema_version`,
unsupported older shapes, or versions greater than 1 must fail closed. Future
schema upgrades should ship a CLI version that explicitly reads the old schema
and provides a migration path.

Multiple charts in one external release are represented as multiple entries.
If an external release contains charts from multiple source repositories, each
entry records its own `source_repository`.

Whitelist updates must be idempotent. If an entry already exists, release CI
should keep the existing protection. Existing non-empty audit fields must not be
overwritten silently. `whitelist add` may fill missing audit fields, but if a new
value conflicts with an existing non-empty field, it keeps the existing value and
reports `already_exists_conflict_ignored`.
This conflict status is a warning, not a failed registration, because protection
already exists.

Manual backfill is allowed for historical external releases that were not
registered by automation. Manual backfill must use the same `tcr-cleaner
whitelist add` command, set `source` to `manual-backfill`, and include auditable
metadata such as `operator`, `reason`, and a ticket or change URL when available.
Operators must not edit `latest.json` directly.
Manual backfill for a repository is allowed only after that repository is present
in config and its one-time delete event synchronization confirmation has been
recorded.
By default, `whitelist add` must verify that the requested source chart version
exists in TCR before modifying the whitelist. Manual backfill may use
`--allow-absent` for historical releases whose source chart version is no longer
present, but it must include audit metadata such as `operator`, `reason`, and a
ticket or change URL.

V1 does not support removing whitelist entries or canceling protection. There is
no regular `whitelist remove` workflow. The whitelist is treated as an
append-only protection source for v1.

Whitelist entries whose source chart version is no longer present do not fail
`plan`. They should be reported as `whitelisted_but_absent` for audit visibility.
This check only applies to whitelist entries that belong to the configured source
repositories in the current cleanup run; entries outside the current scope are
not evaluated.

V1 does not clean whitelist history snapshots. History is the audit trail for
protection changes and is expected to be much smaller than chart artifact
growth. History cleanup can be designed later if artifact repository retention
or compliance requirements demand it.

Concurrent whitelist updates must avoid silently losing entries when two release
pipelines publish at nearly the same time. `whitelist add` should:

1. Read `whitelist/tcr-abc123/latest.json`.
2. Merge the requested source chart version into the existing entries.
3. Write an immutable history snapshot.
4. Update `whitelist/tcr-abc123/latest.json` with a conditional write when the Generic
   artifact repository exposes an ETag, generation, version, or equivalent
   compare-and-swap mechanism.
5. If conditional writes are unavailable, read `latest.json` back after upload
   and verify the requested entry is present.

If a conditional write fails or write-back verification cannot prove the entry is
present, `whitelist add` must exit non-zero so the release pipeline can retry.

`whitelist add` writes a machine-readable result JSON to the path supplied by
`--result`. The result uses `schema_version: 1` and should include added entries,
already-existing entries, warnings such as `already_exists_conflict_ignored`,
failed entries, and the history snapshot key written for the update.

## Release CI Flow

V1 uses a dedicated BlueKing CI release or publish pipeline for whitelist
registration.

```text
publish externally
-> verify external publish succeeded
-> download whitelist/tcr-abc123/latest.json
-> add or update source_instance_id + source_namespace + source_repository + chart_name + chart_version
-> write a history snapshot
-> publish updated latest.json
```

Whitelist registration happens only after external publishing succeeds. Synchronizing
a source chart version from `tcr-gz` to a target registry is not enough to create
a whitelist entry.

If whitelist registration fails after external publishing succeeds, release CI should fail loudly so the missing protection is visible.

## Scheduled Cleanup CI Flow

V1 uses a separate scheduled BlueKing CI cleanup pipeline for planning and
approved apply.

```text
download whitelist/tcr-abc123/latest.json
-> list source chart versions from configured repositories in tcr-gz
-> build protected set
-> build delete candidates
-> enforce delete limits
-> write cleanup-plan.json
-> write cleanup-report.md
-> extract plan_id from cleanup-plan.json for approval and apply
-> wait for manual approval
```

Scheduled CI should run `plan` by default. It must not delete chart versions.
If any configured source repository cannot be listed, `plan` fails as a whole and
does not produce an applicable cleanup plan.
If there are no delete candidates, `plan` exits 0 and writes a no-op plan and
report. BlueKing CI should skip manual approval and `apply` when the plan summary
has `delete_chart_versions: 0`.

V1 does not provide a separate `--dry-run` flag. `plan` is the non-deleting
preview and approval artifact; `apply` is the deleting command.

V1 is executed from BlueKing CI pipelines as a CLI tool. It is not a long-running
service, web console, or background daemon. Pipeline jobs provide configuration,
credentials, and artifact paths to the CLI, then collect `cleanup-plan.json`,
`cleanup-report.md`, apply reports, and apply result JSON as pipeline artifacts.

The CLI is distributed as a precompiled Go binary published on the repository's
release page. BlueKing CI downloads a pinned release version and executes that
binary. CI must not build the CLI from source during cleanup runs, and it must
not download a floating `latest` release.

The release binary is built and uploaded by this repository's release pipeline
when a release tag is created. Operators should not manually upload or replace
binary release assets.

Before publishing a release binary, the release pipeline must at least run
`gofmt` checks, `go test ./...`, `go vet ./...`, and a `linux-amd64` build. V1
does not require binary signing or SLSA provenance.

The pinned CLI release version is stored in repo-versioned pipeline config or
repo config, for example `TCR_CLEANER_VERSION=v0.1.0`. The pipeline derives the
release download URL from that version. Operators should not paste ad hoc binary
URLs into pipeline variables.
Release tags use semver-style names such as `v0.1.0`; date tags, branch names,
and floating aliases are not used as cleanup CLI versions.

V1 only requires a `linux-amd64` release binary for the BlueKing CI execution
environment. Additional platforms can be added later without changing the cleanup
workflow.

If the pinned release binary cannot be downloaded, the pipeline fails. It must
not fall back to a cached older binary, a developer-provided local binary, or a
source build.

V1 does not require checksum verification for the downloaded binary. The control
for v1 is an explicitly pinned release version plus the repository release
process.

Cleanup config files such as `config/tcr-abc123.yaml` are stored in this repository and
versioned through normal code review. BlueKing CI injects runtime values such as
credentials, artifact output paths, pipeline identifiers, and approval gates. It
should not dynamically construct core cleanup policy such as source repository
scope, retention windows, or delete limits from pipeline variables.

Repo-versioned config may name the environment variables or mounted credential
files that the CLI should read, but it must not contain secret values. BlueKing
CI is responsible for injecting the actual credentials at runtime.

The release/publish pipeline and scheduled cleanup pipeline are separate
pipelines. The release/publish pipeline owns whitelist writes after external
publishing succeeds. The scheduled cleanup pipeline owns plan generation, manual
approval, and approved apply.

After the scheduled cleanup pipeline's manual approval gate passes, BlueKing CI
automatically runs `tcr-cleaner apply`. Operators should not copy commands from
the report and execute them by hand. The CLI still revalidates the whitelist,
source chart existence, and plan age immediately before deleting.

The scheduled cleanup pipeline reads `plan_id` from `cleanup-plan.json`, exposes
it in the approval context, and passes the same value to
`apply --confirm-plan-id`. The CLI does not bind itself to BlueKing variable
names.

## Apply Flow

```text
manual approval
-> BlueKing CI runs tcr-cleaner apply
-> read cleanup-plan.json
-> verify --confirm-plan-id matches plan_id
-> check plan age <= 24 hours
-> fetch latest whitelist again
-> list current source chart versions again
-> skip newly whitelisted versions
-> skip versions that no longer exist
-> delete remaining approved source chart versions one by one through Tencent Cloud TCR API or CLI
-> write apply report and machine-readable apply result
```

`helm` is not the deletion interface. Source deletion should use Tencent Cloud
TCR API or CLI so errors, permissions, and audit logs are reliable. Target
deletion is handled by configured delete event synchronization, not by direct
target-registry deletes from this tool.

`plan` and `apply` do not inspect or validate the delete event synchronization
configuration. That synchronization is a one-time manual confirmation made when
a source repository is onboarded for cleanup.

Apply must verify that the source identity of an approved source chart version
still matches the cleanup plan before deletion. If the source identity cannot be
verified, apply must skip that chart version.

If deletion of an approved source chart version fails, apply must stop deleting
further source chart versions, write an apply report listing deleted, skipped, and failed
entries, and exit non-zero.
`apply` writes a human-readable Markdown report and a separate machine-readable
JSON result. When the TCR API or CLI returns a request id, task id, trace id, or
similar audit identifier for a delete operation, apply must record it in both
artifacts. Missing audit identifiers should be recorded as `null` and should not
fail apply by themselves.

Every machine-readable JSON artifact written by v1 uses `schema_version: 1`,
including whitelist files, whitelist add results, cleanup plans, and apply
results. These JSON artifacts also include top-level `environment`, whose value
is the TCR instance id from config. Markdown reports do not need a schema version.

The CLI does not bind a plan to a BlueKing CI pipeline id. BlueKing CI should
normally pass the `cleanup-plan.json` generated earlier in the same pipeline run,
but `apply` validates the plan by its contents, schema, `plan_id`, and
`expires_at`. `apply` requires `--confirm-plan-id`; the value must match the
plan file's `plan_id` before any deletion. Expired plans are always refused.

Re-running `apply` with the same unexpired plan is allowed. Source chart versions
that were already deleted or are no longer present in the source registry must be
reported as `skipped_already_absent` rather than treated as deletion failures.
Plan age, whitelist, source chart existence, and source identity revalidation
still apply on every run.

Applying a no-op plan exits 0 and writes an apply report showing that no source
chart versions were deleted.

## Plan Format

The plan should be machine-readable and include enough data for review.
When multiple source repositories are configured, `plan` writes one combined
`cleanup-plan.json` for the BlueKing CI approval gate. The plan and report group
actions by `source_repository`.

The JSON plan contains delete actions and summary counts. It does not include
every retained chart version by default.
V1 `apply` only accepts plan `schema_version: 1`. Missing or unsupported plan
schema versions must fail before any deletion.

`plan_id` uses a readable timestamp and cloud TCR instance id format:
`YYYYMMDD-HHMMSS-${tcr_instance_id}`, for example
`20260707-153000-tcr-abc123`. If concurrent plans in the same second are possible,
append a short random suffix. `${tcr_instance_id}` comes from repo-versioned
config, not a transient pipeline variable.

Example:

```json
{
  "schema_version": 1,
  "plan_id": "20260707-100000-tcr-abc123",
  "environment": "tcr-abc123",
  "created_at": "2026-07-07T10:00:00+08:00",
  "expires_at": "2026-07-08T10:00:00+08:00",
  "source_instance_id": "tcr-abc123",
  "source_name": "tcr-gz",
  "source_repositories": [
    {
      "source_namespace": "blueking",
      "source_repository": "stable-charts"
    },
    {
      "source_namespace": "blueking",
      "source_repository": "preview-charts"
    }
  ],
  "cleanup_target": "source_chart_versions",
  "target_deletion": "delete_event_synchronization",
  "image_cleanup": "deferred",
  "summary": {
    "total_chart_versions": 1200,
    "delete_chart_versions": 128,
    "delete_limits_by_repository": [
      {
        "source_repository": "stable-charts",
        "scanned_chart_versions": 800,
        "delete_chart_versions": 90,
        "max_count": 200,
        "max_percent": 20,
        "passed": true
      }
    ],
    "delete_limits_by_chart": [
      {
        "source_repository": "stable-charts",
        "chart_name": "bk-foo",
        "scanned_chart_versions": 42,
        "delete_chart_versions": 8,
        "max_count": 10,
        "max_percent": 30,
        "passed": true
      }
    ],
    "protected_by_whitelist": 35,
    "protected_by_recent_days": 420,
    "protected_by_latest_per_chart": 180,
    "protected_by_missing_timestamp": 2
  },
  "actions": [
    {
      "action": "delete_chart_version",
      "source_instance_id": "tcr-abc123",
      "source_namespace": "blueking",
      "source_repository": "stable-charts",
      "chart_name": "bk-foo",
      "chart_version": "1.2.3-build.456",
      "effective_timestamp": "2026-02-01T12:00:00+08:00",
      "effective_timestamp_source": "pushed_at",
      "reason": "older_than_90_days_and_not_latest_10_and_not_whitelisted",
      "image_cleanup": "deferred"
    }
  ]
}
```

## Report Requirements

`cleanup-report.md` should show:

- Total chart versions scanned.
- Total chart versions proposed for deletion.
- Deletion list grouped by `source_repository`, then `chart_name`.
- Report header shows the source registry and source namespaces. Deletion tables show `source_repository`, `chart_name`, `chart_version`, effective timestamp, timestamp source, and delete reason.
- Every configured source repository, including repositories with zero delete candidates, with scanned/protected/delete counts.
- Retention counts by reason.
- Whitelist entries that are not present in the scanned source repositories, reported as `whitelisted_but_absent`.
- Whitelist metadata version and update time.
- Whether repository and per-chart delete limits were checked and passed.
- Plan expiration time.
- Explicit note that image deletion is deferred.

The JSON plan keeps the full source identity for every action. The Markdown
report is optimized for human review and should avoid repeating registry and
namespace on every row when the header already identifies them.
When a timestamp is shown, the report should show whether it came from
`pushed_at` or fallback `created_at`. Kept entries with no reliable timestamp
should be counted under `missing_timestamp`.
The default Markdown report should not list every retained chart version; it
shows retention counts by reason. A separate debug artifact can be requested when
kept-entry details are needed for troubleshooting.
BlueKing CI should not enable or retain `--debug-kept-output` by default because
it can be large and may expose internal version inventory.

## CLI Shape

Suggested commands:

```bash
TCR_CLEANER_VERSION=v0.1.0
TCR_CLEANER_RELEASE_URL="https://example.com/tcr-cleaner/releases/download/${TCR_CLEANER_VERSION}/tcr-cleaner-linux-amd64"
curl -fsSL "$TCR_CLEANER_RELEASE_URL" -o tcr-cleaner
chmod +x tcr-cleaner
./tcr-cleaner version
./tcr-cleaner validate-config --config config/tcr-abc123.yaml

./tcr-cleaner whitelist add --config config/tcr-abc123.yaml --namespace blueking --repository stable-charts --chart bk-foo --version 1.2.3-build.456 --source release-ci --commit "$CI_COMMIT_SHA" --result whitelist-add-result.json
./tcr-cleaner whitelist add --config config/tcr-abc123.yaml --entries release-charts.json --source release-ci --commit "$CI_COMMIT_SHA" --result whitelist-add-result.json
./tcr-cleaner whitelist add --config config/tcr-abc123.yaml --namespace blueking --repository stable-charts --chart bk-foo --version 1.2.3-build.456 --source manual-backfill --operator "$BK_CI_OPERATOR" --reason "historical external release" --ticket-url "$CHANGE_URL" --allow-absent --result whitelist-add-result.json
./tcr-cleaner plan --config config/tcr-abc123.yaml --output cleanup-plan.json --report cleanup-report.md
./tcr-cleaner plan --config config/tcr-abc123.yaml --output cleanup-plan.json --report cleanup-report.md --debug-kept-output kept.json
./tcr-cleaner apply --config config/tcr-abc123.yaml --plan cleanup-plan.json --confirm-plan-id "$PLAN_ID" --report cleanup-apply-report.md --result cleanup-apply-result.json
```

`./tcr-cleaner version` must print at least `version`, `commit`, and
`build_time`. BlueKing CI should run it before operational commands so the logs
show which binary actually executed. V1 does not require the pipeline to compare
this output against `TCR_CLEANER_VERSION`, and a mismatch is not a CLI-level
failure condition.

`validate-config` only loads and validates the repo-versioned config. It does
not construct Tencent TCR or BlueKing Generic artifact adapters, so CI can use it
as an early policy check before provider credentials are available.

`whitelist add` supports both single-entry and batch registration. Release
pipelines should prefer batch registration with an entries file when one external
release contains multiple charts. Single-entry registration is still useful for
manual backfill and focused troubleshooting.

Batch entries files are machine-readable inputs and must include
`entries_schema_version: 1`. Missing or unsupported batch entries schema versions
must fail before modifying the whitelist. Single-entry command-line arguments do
not need an entries schema.

Example `release-charts.json`:

```json
{
  "entries_schema_version": 1,
  "entries": [
    {
      "source_namespace": "blueking",
      "source_repository": "stable-charts",
      "chart_name": "bk-foo",
      "chart_version": "1.2.3-build.456"
    }
  ]
}
```

Manual backfill can also use an entries file. For manual backfill only, each
entry may set `allow_absent: true` when the historical source chart version is no
longer present. Command-level `--operator`, `--reason`, and `--ticket-url`
provide defaults for the batch. Individual entries may override `reason` and
`ticket_url`; `operator` comes from the command-level current operator.

```json
{
  "entries_schema_version": 1,
  "entries": [
    {
      "source_namespace": "blueking",
      "source_repository": "stable-charts",
      "chart_name": "bk-foo",
      "chart_version": "1.2.3-build.456",
      "allow_absent": true,
      "reason": "historical external release",
      "ticket_url": "https://example.com/change/123"
    }
  ]
}
```

Every batch entry must explicitly include `source_namespace`,
`source_repository`, `chart_name`, and `chart_version`. These fields are not
inferred from config because one config can include multiple repositories or
namespaces. Single-entry registration must pass the namespace and repository
explicitly through CLI arguments.

Batch entries do not include `source_instance_id`. The CLI injects
`source_instance_id` from config because one config maps to exactly one source
TCR instance. This avoids duplicating instance ids in release pipeline inputs.
Single-entry registration also derives `source_instance_id` from config; callers
pass namespace, repository, chart, and version only.

`whitelist add` only accepts entries whose `source_namespace + source_repository`
exists in the config's `source_repositories`. Unknown repositories fail before
the whitelist is modified.

`whitelist add` verifies source chart existence before modifying the whitelist
unless `--allow-absent` is explicitly supplied for manual backfill.
For batch registration, per-entry `allow_absent: true` is accepted only when the
command source is `manual-backfill`. `release-ci` entries must always correspond
to existing source chart versions.
`allow_absent` is a registration-time validation override, not a persisted
protection attribute. Whitelist entries may record
`registered_without_source_presence: true` for audit when manual backfill used
the override.

For batch registration, the command must exit non-zero if any requested entry is
invalid or cannot be proven present in `latest.json`. The report or logs must
identify which entries already existed, which were written, and which failed.
Already-written protection must not be rolled back; whitelist registration is an
idempotent merge, and the release pipeline can retry safely.
Existing entries with ignored audit-field conflicts are reported as warnings but
do not make the command fail.

All CLI subcommands, including `whitelist add`, `plan`, and `apply`, must load
and validate the config through the same config loader.

The CLI must be suitable for BlueKing CI execution:

- Run as a precompiled Go binary downloaded from a pinned repository release.
- Build and upload release binaries through this repository's release pipeline, not manual uploads.
- Gate release binary publication on gofmt, `go test ./...`, `go vet ./...`, and a `linux-amd64` build.
- Require only a `linux-amd64` binary for v1.
- Store the pinned CLI version in repo-versioned pipeline config or repo config and derive the release URL from that version.
- Use semver-style release tags such as `v0.1.0` for CLI versions.
- Fail the pipeline if the pinned release binary cannot be downloaded; do not fall back to cached binaries, local binaries, or source builds.
- Provide a `version` command that prints `version`, `commit`, and `build_time`.
- Avoid source builds during cleanup pipeline runs.
- Do not require checksum verification for the downloaded binary in v1.
- Accept only config files with `config_schema_version: 1`; missing or unsupported config schema versions fail before whitelist registration, planning, or applying.
- Require `--result` for `whitelist add` so release pipelines can archive a machine-readable registration result.
- Exit non-zero when whitelist fetch fails, delete limits are exceeded, a plan is expired, or apply safety revalidation fails.
- Exit non-zero when `apply --confirm-plan-id` is missing or does not match the plan file's `plan_id`.
- Exit non-zero when any configured source repository cannot be listed during `plan`.
- Exit non-zero when whitelist registration cannot prove that the requested entry is present in `latest.json`.
- Exit non-zero when an apply deletion fails.
- Exit 0 for no-op plans and no-op applies.
- Write machine-readable JSON artifacts and human-readable Markdown reports to paths supplied by pipeline arguments.
- Avoid interactive prompts; BlueKing CI approval gates should happen outside the CLI.
- Do not provide `--dry-run`; use `plan` for non-deleting preview and `apply` for deletion.
- Read credentials from pipeline-provided environment variables or mounted credential files, not from a developer workstation profile.
- Treat repo-versioned config as the source of cleanup policy; pipeline variables provide runtime inputs, not cleanup scope or retention policy.
- Treat credential fields in repo config as references such as environment variable names, never as secret values.
- Fail fast when a configured credential environment variable or credential file is missing; never fall back to a developer workstation profile or ambient default credentials.
- Logs may name missing credential references such as environment variable names, but must never print credential values, tokens, or secret file contents.
- Print concise progress logs that are safe for CI output and do not expose credentials.
- Do not produce kept-entry debug artifacts unless `--debug-kept-output` is explicitly supplied for troubleshooting.

Suggested Go package layout:

```text
cmd/tcr-cleaner/
  main.go
internal/config/
internal/tcr/
internal/whitelist/
internal/planner/
internal/report/
internal/apply/
```

## Example Config

```yaml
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
  - source_namespace: blueking
    source_repository: preview-charts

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
```

The environment value is the real cloud TCR instance id, not a human-readable
alias. `registry.source_name` can keep a readable alias such as `tcr-gz`, but
`environment`, `registry.source_instance_id`, `plan_id`, and whitelist paths use
the real instance id. The environment segment in `whitelist_store.latest_key` and
`whitelist_store.history_prefix` must match top-level `environment`. For example,
`environment: tcr-abc123` must use keys under `whitelist/tcr-abc123/`. A mismatch
fails config validation.

Top-level `environment` must equal `registry.source_instance_id`. A mismatch
fails config validation.

Config file names should use the real source TCR instance id, for example
`config/tcr-abc123.yaml`. Human-readable aliases such as `tcr-gz` belong inside
the config as `registry.source_name`. This is a repository convention, not a CLI
validation rule; CLI validation uses config content.

## Acceptance Criteria

- CLI commands fail if the config file is missing `config_schema_version` or uses a version other than `1`.
- BlueKing CI runs a precompiled Go binary from a pinned repository release and does not build the CLI from source during cleanup runs.
- Release binaries are built and uploaded by this repository's release pipeline.
- Release binary publication is gated by gofmt, tests, vet, and a `linux-amd64` build.
- V1 release assets include a `linux-amd64` binary for BlueKing CI.
- The pinned CLI version is repo-versioned, and pipelines do not use floating `latest` or ad hoc binary URLs.
- CLI release versions use semver-style tags such as `v0.1.0`.
- The pipeline fails when the pinned release binary cannot be downloaded.
- `tcr-cleaner version` prints `version`, `commit`, and `build_time`.
- V1 does not require checksum verification for the downloaded Go binary.
- Cleanup policy is loaded from repo-versioned config; BlueKing CI variables are limited to runtime inputs such as credentials and artifact paths.
- The plan environment used in `plan_id` is the real cloud TCR instance id from repo-versioned config.
- Config validation fails if top-level `environment` does not equal `registry.source_instance_id`.
- Config validation fails if the whitelist key environment segment does not match top-level `environment`.
- Each config contains exactly one source TCR instance; multi-instance cleanup uses separate configs and runs.
- Config filenames should use the source TCR instance id, but CLI validation does not parse the filename.
- Repo-versioned config names credential sources such as environment variables but does not contain secret values.
- CLI commands fail fast if a configured credential source is missing and never use workstation default profiles as fallback.
- Logs can show credential reference names but never expose credential values.
- `whitelist add` fails before modifying the whitelist if a batch entries file is missing `entries_schema_version` or uses a version other than `1`.
- `whitelist add` fails before modifying the whitelist if an entry references a source repository not listed in config.
- `whitelist add` verifies source chart existence unless manual backfill explicitly allows absent source chart versions.
- `whitelist add` writes a `schema_version: 1` result JSON.
- `plan` fails if whitelist fetch fails.
- `plan` fails if whitelist JSON is invalid, `schema_version` is missing, or `schema_version` is not `1`.
- `plan` fails as a whole if any configured source repository cannot be listed.
- `plan` exits 0 and writes a no-op plan when there are no delete candidates.
- V1 does not expose `--dry-run`; `plan` is the non-deleting preview stage.
- `plan` keeps all whitelisted source chart versions within the configured source repositories.
- `plan` reports whitelist entries that are absent from scanned source repositories without failing.
- `plan` keeps source chart versions whose effective timestamp is in the latest 90 days.
- `plan` keeps the latest 10 source versions per source repository and chart using `pushed_at`, falling back to `created_at`.
- `plan` uses `chart_version` descending only as a deterministic tie-breaker when effective timestamps are equal.
- `plan` keeps source chart versions with missing timestamp metadata.
- `plan` fails as a whole when repository or per-chart delete limits are exceeded.
- `apply` refuses expired plans.
- `apply` refuses plans whose `schema_version` is missing or not `1`.
- `apply` refuses to delete unless `--confirm-plan-id` matches the plan file's `plan_id`.
- `apply` re-fetches whitelist and skips newly whitelisted versions.
- `apply` skips approved chart versions whose source identity cannot be verified.
- `apply` can be rerun with an unexpired plan and reports already-absent chart versions as skipped.
- `apply` exits 0 for a no-op plan.
- `apply` stops deleting and exits non-zero when deleting an approved chart version fails.
- `apply` never deletes images in v1.
- Reports make every delete and retention reason count visible.

## Open Implementation Details

- Exact Tencent Cloud TCR API or CLI commands for listing and deleting source chart versions.
- Exact BlueKing or BlueKing CI Generic artifact repository client and authentication method.
- Exact CI approval mechanism.
