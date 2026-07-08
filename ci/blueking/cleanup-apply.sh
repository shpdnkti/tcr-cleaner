#!/usr/bin/env bash
set -euo pipefail

fail() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

: "${TCR_CLEANER_VERSION:?TCR_CLEANER_VERSION is required}"
: "${TCR_CLEANER_CONFIG:?TCR_CLEANER_CONFIG is required}"
: "${TCR_CLEANER_CONFIRM_PLAN_ID:?TCR_CLEANER_CONFIRM_PLAN_ID must be copied from the approved cleanup-plan.json plan_id}"

if [[ "${TCR_CLEANER_CONFIRM_PLAN_ID}" == "TODO" || "${TCR_CLEANER_CONFIRM_PLAN_ID}" == "CHANGE_ME" ]]; then
  fail "TCR_CLEANER_CONFIRM_PLAN_ID must be the exact approved plan_id"
fi

TCR_CLEANER_ARTIFACT_DIR="${TCR_CLEANER_ARTIFACT_DIR:-artifacts/tcr-cleaner}"
TCR_CLEANER_BIN_DIR="${TCR_CLEANER_BIN_DIR:-.tcr-cleaner/bin}"
TCR_CLEANER_BINARY="${TCR_CLEANER_BINARY:-${TCR_CLEANER_BIN_DIR}/tcr-cleaner}"
TCR_CLEANER_PLAN_PATH="${TCR_CLEANER_PLAN_PATH:-${TCR_CLEANER_ARTIFACT_DIR}/cleanup-plan.json}"
TCR_CLEANER_APPLY_RESULT_PATH="${TCR_CLEANER_APPLY_RESULT_PATH:-${TCR_CLEANER_ARTIFACT_DIR}/cleanup-apply-result.json}"
TCR_CLEANER_APPLY_REPORT_PATH="${TCR_CLEANER_APPLY_REPORT_PATH:-${TCR_CLEANER_ARTIFACT_DIR}/cleanup-apply-report.md}"

mkdir -p "${TCR_CLEANER_ARTIFACT_DIR}"

"${script_dir}/download-tcr-cleaner.sh"

"${TCR_CLEANER_BINARY}" apply \
  --config "${TCR_CLEANER_CONFIG}" \
  --plan "${TCR_CLEANER_PLAN_PATH}" \
  --confirm-plan-id "${TCR_CLEANER_CONFIRM_PLAN_ID}" \
  --report "${TCR_CLEANER_APPLY_REPORT_PATH}" \
  --result "${TCR_CLEANER_APPLY_RESULT_PATH}"

printf 'cleanup apply result: %s\n' "${TCR_CLEANER_APPLY_RESULT_PATH}"
printf 'cleanup apply report: %s\n' "${TCR_CLEANER_APPLY_REPORT_PATH}"
