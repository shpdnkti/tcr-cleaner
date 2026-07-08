# BlueKing CI Pipeline Entrypoints

This directory contains repo-managed Bash entrypoints for BlueKing CI. Use them
from BlueKing Bash plugin steps so the pipeline behavior stays reviewed in Git
while credentials, workspace paths, and approval values remain runtime inputs.

The scripts assume the pinned release binary includes production Tencent TCR and
BlueKing Generic artifact adapters implemented after ADR 0009's provider
contract gate is satisfied. If a binary download, adapter, credential, whitelist
fetch, config validation, unsupported schema, or apply safety check fails, the
CLI exits non-zero and the pipeline must fail closed without a source-build or cached-binary fallback.

## Shared Runtime Inputs

- `TCR_CLEANER_VERSION`: required pinned semver tag, for example `v0.1.0`.
  `latest` is refused.
- `TCR_CLEANER_CONFIG`: repo-versioned cleanup policy, for example
  `config/tcr-abc123.yaml`.
- `TCR_CLEANER_REPOSITORY`: optional GitHub repository, defaults to
  `shpdnkti/tcr-cleaner`.
- `TCR_CLEANER_ARTIFACT_DIR`: optional output directory, defaults to
  `artifacts/tcr-cleaner`.
- Provider credentials such as `TCR_SECRET_ID`, `TCR_SECRET_KEY`, and
  `BK_ARTIFACT_TOKEN` are runtime inputs only. Their variable names come from
  the repo config; the scripts do not assign secret values.

The binary download URL is derived only from `TCR_CLEANER_VERSION`:

```text
https://github.com/shpdnkti/tcr-cleaner/releases/download/v0.1.0/tcr-cleaner-linux-amd64
```

The scripts print `tcr-cleaner version` after every download. V1 intentionally
does not use a floating `latest` URL, source checkout build, cached-binary
fallback, or checksum verification in the BlueKing CI execution path.

## Release Registration Pipeline

Run this Bash step after external publishing succeeds:

```bash
export EXTERNAL_PUBLISH_SUCCEEDED=true
export TCR_CLEANER_VERSION=v0.1.0
export TCR_CLEANER_CONFIG=config/tcr-abc123.yaml
export TCR_CLEANER_SOURCE_NAMESPACE=blueking
export TCR_CLEANER_SOURCE_REPOSITORY=stable-charts
export TCR_CLEANER_CHART_NAME=bk-foo
export TCR_CLEANER_CHART_VERSION=1.2.3-build.456
export TCR_CLEANER_COMMIT="${BK_CI_GIT_REPO_HEAD_COMMIT:-}"
export TCR_CLEANER_OPERATOR="${BK_CI_START_USER_NAME:-release-ci}"
export TCR_CLEANER_REASON="external release"

ci/blueking/release-register-whitelist.sh
```

For multi-chart releases, write a batch entries JSON file in the workspace and
set `TCR_CLEANER_WHITELIST_ENTRIES` instead of the single chart variables. The
script runs `whitelist add` only after external publishing succeeds and writes
`whitelist-add-result.json` under the artifact directory.

## Scheduled Cleanup Pipeline

The scheduled pipeline has three stages.

1. Plan stage:

```bash
export TCR_CLEANER_VERSION=v0.1.0
export TCR_CLEANER_CONFIG=config/tcr-abc123.yaml
export TCR_CLEANER_ARTIFACT_DIR="${BK_CI_BUILD_ARTIFACT_DIR:-artifacts}/tcr-cleaner"

ci/blueking/cleanup-plan.sh
```

Publish `cleanup-plan.json` and `cleanup-report.md` as BlueKing CI artifacts. A
no-op cleanup plan is a successful no-op when the CLI exits zero and the plan has
zero delete actions.

2. Manual approval:

Open `cleanup-plan.json`, review the Markdown report, and copy the exact
`plan_id` into the approval variable `TCR_CLEANER_CONFIRM_PLAN_ID`. Do not type
or transform the value by hand.

3. Apply stage:

```bash
export TCR_CLEANER_VERSION=v0.1.0
export TCR_CLEANER_CONFIG=config/tcr-abc123.yaml
export TCR_CLEANER_ARTIFACT_DIR="${BK_CI_BUILD_ARTIFACT_DIR:-artifacts}/tcr-cleaner"
export TCR_CLEANER_CONFIRM_PLAN_ID="${APPROVED_PLAN_ID_FROM_MANUAL_GATE}"

ci/blueking/cleanup-apply.sh
```

The apply script passes the approved value to `apply --confirm-plan-id`, writes
`cleanup-apply-result.json` and `cleanup-apply-report.md`, and fails closed if
the plan id, whitelist, source existence, delete limits, or provider delete call
cannot be revalidated.
