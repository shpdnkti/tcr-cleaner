#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
smoke_script="${root}/scripts/smoke-test.sh"
runbook="${root}/docs/operator-runbook.md"

fail() {
  printf 'test-smoke-runbook: %s\n' "$1" >&2
  exit 1
}

[[ -x "${smoke_script}" ]] || fail "scripts/smoke-test.sh must exist and be executable"
bash -n "${smoke_script}"

[[ -f "${runbook}" ]] || fail "docs/operator-runbook.md must exist"

for needle in \
  "cleanup-plan.json" \
  "plan_id" \
  "skipped" \
  "deleted" \
  "failed" \
  "unexpired plan" \
  "missing whitelist" \
  "unsupported schema" \
  "provider auth errors" \
  "out-of-scope plan actions" \
  "delete-limit breaches" \
  "delete failures" \
  "delete event synchronization" \
  "rollback" \
  "escalation"; do
  grep -Fq "${needle}" "${runbook}" || fail "runbook missing ${needle}"
done

tmpdir="$(mktemp -d "${TMPDIR:-/tmp}/tcr-cleaner-smoke-test.XXXXXX")"
trap 'rm -rf "${tmpdir}"' EXIT

fake_binary="${tmpdir}/tcr-cleaner"
cat >"${fake_binary}" <<'FAKE'
#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
  version)
    printf 'version: v0.1.0\ncommit: smoke-test\nbuild_time: 2026-07-08T00:00:00Z\n'
    ;;
  validate-config)
    shift
    while [[ "$#" -gt 0 ]]; do
      case "$1" in
        --config)
          [[ -n "${2:-}" && -f "$2" ]] || exit 1
          exit 0
          ;;
      esac
      shift
    done
    exit 1
    ;;
  *)
    printf 'unexpected command: %s\n' "$*" >&2
    exit 1
    ;;
esac
FAKE
chmod +x "${fake_binary}"

noop_plan="${tmpdir}/cleanup-plan.json"
noop_report="${tmpdir}/cleanup-report.md"
cat >"${tmpdir}/noop-plan.sh" <<'NOOP'
#!/usr/bin/env bash
set -euo pipefail
cat >"${TCR_CLEANER_SMOKE_NOOP_PLAN_PATH}" <<'JSON'
{
  "schema_version": 1,
  "plan_id": "20260708-100000-tcr-abc123",
  "summary": {
    "delete_chart_versions": 0
  },
  "actions": []
}
JSON
printf '# Cleanup Report\n\nNo chart versions scheduled for deletion.\n' >"${TCR_CLEANER_SMOKE_NOOP_REPORT_PATH}"
NOOP
chmod +x "${tmpdir}/noop-plan.sh"

apply_result="${tmpdir}/cleanup-apply-result.json"
apply_report="${tmpdir}/cleanup-apply-report.md"
cat >"${tmpdir}/sandbox-apply.sh" <<'APPLY'
#!/usr/bin/env bash
set -euo pipefail
cat >"${TCR_CLEANER_SMOKE_APPLY_RESULT_PATH}" <<'JSON'
{
  "schema_version": 1,
  "plan_id": "20260708-100000-tcr-abc123",
  "deleted": [
    {
      "audit_id": "audit-123"
    }
  ],
  "skipped": [],
  "failed": []
}
JSON
printf '# Apply Report\n\n| audit_id |\n| --- |\n| audit-123 |\n' >"${TCR_CLEANER_SMOKE_APPLY_REPORT_PATH}"
APPLY
chmod +x "${tmpdir}/sandbox-apply.sh"

output="$(
  TCR_CLEANER_BINARY="${fake_binary}" \
  TCR_CLEANER_CONFIG="${root}/config/tcr-abc123.yaml" \
  TCR_CLEANER_SMOKE_TCR_PROBE_CMD="true" \
  TCR_CLEANER_SMOKE_ARTIFACT_READ_CMD="true" \
  TCR_CLEANER_SMOKE_ARTIFACT_WRITE_CMD="true" \
  TCR_CLEANER_SMOKE_NOOP_PLAN_CMD="${tmpdir}/noop-plan.sh" \
  TCR_CLEANER_SMOKE_NOOP_PLAN_PATH="${noop_plan}" \
  TCR_CLEANER_SMOKE_NOOP_REPORT_PATH="${noop_report}" \
  TCR_CLEANER_SMOKE_ALLOW_DELETE="controlled-sandbox" \
  TCR_CLEANER_SMOKE_SANDBOX_APPLY_CMD="${tmpdir}/sandbox-apply.sh" \
  TCR_CLEANER_SMOKE_APPLY_RESULT_PATH="${apply_result}" \
  TCR_CLEANER_SMOKE_APPLY_REPORT_PATH="${apply_report}" \
  "${smoke_script}"
)"

printf '%s\n' "${output}" | grep -Fq "Smoke test completed" || fail "smoke output missing completion"
printf '%s\n' "${output}" | grep -Fq "audit-123" || fail "smoke output missing audit id"
