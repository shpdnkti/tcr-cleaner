# TCR Cleaner Operator Runbook

## Purpose

This runbook covers the v1 BlueKing CI cleanup smoke path and the normal
operator checks around plan and apply artifacts. It keeps production deletion
behind the reviewed cleanup pipeline and uses a controlled sandbox delete for
smoke testing.

## Smoke Flow

Run `scripts/smoke-test.sh` from BlueKing CI or an equivalent controlled runner.
The script verifies a pinned binary download or a supplied binary, `version`
output, config loading through `validate-config`, Tencent TCR access, BlueKing
Generic artifact read/write access, a no-op cleanup plan, and a controlled
sandbox deletion with audit id capture.

Required inputs:

| Variable | Purpose |
| --- | --- |
| `TCR_CLEANER_CONFIG` | Repo-versioned config path, for example `config/tcr-abc123.yaml`. |
| `TCR_CLEANER_VERSION` | Pinned release tag when the script downloads the binary. |
| `TCR_CLEANER_BINARY` | Optional pre-downloaded binary path for local or fixture runs. |
| `TCR_CLEANER_SMOKE_TCR_PROBE_CMD` | Non-deleting Tencent TCR list or auth probe. |
| `TCR_CLEANER_SMOKE_ARTIFACT_READ_CMD` | BlueKing Generic artifact read probe for the whitelist location. |
| `TCR_CLEANER_SMOKE_ARTIFACT_WRITE_CMD` | BlueKing Generic artifact write/read-back probe in a smoke prefix. |
| `TCR_CLEANER_SMOKE_NOOP_PLAN_CMD` | Command that writes `cleanup-plan.json` and `cleanup-report.md` for a no-op scope. |
| `TCR_CLEANER_SMOKE_SANDBOX_APPLY_CMD` | Command that applies only a controlled fixture or sandbox deletion. |
| `TCR_CLEANER_SMOKE_ALLOW_DELETE` | Must be `controlled-sandbox` before the sandbox apply command runs. |

The smoke script never chooses production chart versions for deletion. The
provider probe commands and sandbox apply command must be supplied by the
pipeline environment after the provider contracts and pipeline wiring are in
place. Keep the BlueKing Generic artifact write probe under a smoke-only key or
prefix, not under the production `latest.json` key.

## Reading `cleanup-plan.json`

Before approval, inspect `cleanup-plan.json` and `cleanup-report.md` together.
Confirm these fields:

- `schema_version` is `1`.
- `environment` and `source_instance_id` match the intended TCR instance.
- `cleanup_target` is `source_chart_versions`.
- `target_deletion` is `delete_event_synchronization`.
- `image_cleanup` is `deferred`.
- `plan_id` is copied exactly into the approval gate and later into
  `apply --confirm-plan-id`.
- `summary.delete_chart_versions` matches the number of proposed
  `delete_chart_version` actions.
- Repository and chart delete-limit checks passed.

If `summary.delete_chart_versions` is `0`, the plan is a no-op. Archive the plan
and report, skip manual approval, and do not run apply unless the pipeline is
explicitly testing no-op apply behavior.

## Applying A Plan

Apply only from BlueKing CI after approval. The pipeline passes the same
`cleanup-plan.json` and the exact `plan_id` to:

```bash
./tcr-cleaner apply \
  --config config/tcr-abc123.yaml \
  --plan cleanup-plan.json \
  --confirm-plan-id "$PLAN_ID" \
  --report cleanup-apply-report.md \
  --result cleanup-apply-result.json
```

An unexpired plan can be rerun safely. The CLI revalidates the plan age,
whitelist, source chart existence, and source identity each time. Already absent
source chart versions should appear as `skipped_already_absent`.

## Reading Apply Results

Read `cleanup-apply-result.json` first, then `cleanup-apply-report.md` for the
human summary.

- `deleted`: source chart versions deleted in this run. Record each `audit_id`
  when present.
- `skipped`: versions not deleted because they were newly whitelisted, already
  absent, or unverifiable.
- `failed`: the delete that failed. Apply stops after a delete failure and exits
  non-zero.

Treat `audit_id: null` as an audit gap to record, not as a successful external
provider trace. If a provider returns an id later in logs, attach that evidence
to the change record.

## Fail-Closed Outcomes

- missing whitelist: stop the cleanup run. Restore Generic artifact access or
  the expected `latest.json`; do not run apply.
- unsupported schema: stop and upgrade or migrate the artifact with a reviewed
  change. Do not hand-edit production whitelist JSON.
- provider auth errors: fix the BlueKing CI credential binding or provider
  permission. Do not fall back to a workstation profile.
- out-of-scope plan actions: reject the plan. Actions must match the configured
  source instance and repositories.
- delete-limit breaches: reject the plan and review retention or repository
  scope in Git before retrying.
- delete failures: stop further deletion, preserve the apply artifacts, and use
  the failed entry plus provider logs for diagnosis.

## Delete Event Synchronization

The CLI does not validate delete event synchronization during `plan` or
`apply`. Operators must confirm synchronization before onboarding a source
repository.

If delete event synchronization does not behave as expected after a smoke or
controlled sandbox delete, use this rollback and escalation path:

1. Stop scheduled cleanup and disable any apply stage for the affected source
   repository.
2. Preserve `cleanup-plan.json`, `cleanup-report.md`,
   `cleanup-apply-result.json`, provider audit logs, and target repository
   observations.
3. Escalate to the registry and BlueKing CI owners with the source identity and
   audit id.
4. Use the approved rollback path for the affected chart version, usually
   re-publishing or restoring the target chart artifact from the release source.
5. Re-enable cleanup only after synchronization is fixed and a new controlled
   smoke path passes.
