#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

: "${TCR_CLEANER_VERSION:?TCR_CLEANER_VERSION is required}"
: "${TCR_CLEANER_CONFIG:?TCR_CLEANER_CONFIG is required}"

TCR_CLEANER_ARTIFACT_DIR="${TCR_CLEANER_ARTIFACT_DIR:-artifacts/tcr-cleaner}"
TCR_CLEANER_BIN_DIR="${TCR_CLEANER_BIN_DIR:-.tcr-cleaner/bin}"
TCR_CLEANER_BINARY="${TCR_CLEANER_BINARY:-${TCR_CLEANER_BIN_DIR}/tcr-cleaner}"
TCR_CLEANER_PLAN_PATH="${TCR_CLEANER_PLAN_PATH:-${TCR_CLEANER_ARTIFACT_DIR}/cleanup-plan.json}"
TCR_CLEANER_REPORT_PATH="${TCR_CLEANER_REPORT_PATH:-${TCR_CLEANER_ARTIFACT_DIR}/cleanup-report.md}"

mkdir -p "${TCR_CLEANER_ARTIFACT_DIR}"

"${script_dir}/download-tcr-cleaner.sh"

args=(
  "plan"
  "--config" "${TCR_CLEANER_CONFIG}"
  "--output" "${TCR_CLEANER_PLAN_PATH}"
  "--report" "${TCR_CLEANER_REPORT_PATH}"
)

if [[ -n "${TCR_CLEANER_DEBUG_KEPT_PATH:-}" ]]; then
  args+=("--debug-kept-output" "${TCR_CLEANER_DEBUG_KEPT_PATH}")
fi

"${TCR_CLEANER_BINARY}" "${args[@]}"
printf 'cleanup plan: %s\n' "${TCR_CLEANER_PLAN_PATH}"
printf 'cleanup report: %s\n' "${TCR_CLEANER_REPORT_PATH}"
