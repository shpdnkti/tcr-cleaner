#!/usr/bin/env bash
set -euo pipefail

fail() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

: "${TCR_CLEANER_VERSION:?TCR_CLEANER_VERSION is required}"
: "${TCR_CLEANER_CONFIG:?TCR_CLEANER_CONFIG is required}"
: "${EXTERNAL_PUBLISH_SUCCEEDED:?EXTERNAL_PUBLISH_SUCCEEDED must be true after external publishing succeeds}"

if [[ "${EXTERNAL_PUBLISH_SUCCEEDED}" != "true" ]]; then
  fail "external publishing has not succeeded; refusing to run whitelist add"
fi

TCR_CLEANER_ARTIFACT_DIR="${TCR_CLEANER_ARTIFACT_DIR:-artifacts/tcr-cleaner}"
TCR_CLEANER_BIN_DIR="${TCR_CLEANER_BIN_DIR:-.tcr-cleaner/bin}"
TCR_CLEANER_BINARY="${TCR_CLEANER_BINARY:-${TCR_CLEANER_BIN_DIR}/tcr-cleaner}"
TCR_CLEANER_WHITELIST_SOURCE="${TCR_CLEANER_WHITELIST_SOURCE:-release-ci}"
TCR_CLEANER_WHITELIST_RESULT="${TCR_CLEANER_WHITELIST_RESULT:-${TCR_CLEANER_ARTIFACT_DIR}/whitelist-add-result.json}"

mkdir -p "$(dirname "${TCR_CLEANER_WHITELIST_RESULT}")"

"${script_dir}/download-tcr-cleaner.sh"

args=(
  "whitelist" "add"
  "--config" "${TCR_CLEANER_CONFIG}"
  "--source" "${TCR_CLEANER_WHITELIST_SOURCE}"
  "--result" "${TCR_CLEANER_WHITELIST_RESULT}"
)

if [[ -n "${TCR_CLEANER_WHITELIST_ENTRIES:-}" ]]; then
  args+=("--entries" "${TCR_CLEANER_WHITELIST_ENTRIES}")
else
  : "${TCR_CLEANER_SOURCE_NAMESPACE:?TCR_CLEANER_SOURCE_NAMESPACE is required without TCR_CLEANER_WHITELIST_ENTRIES}"
  : "${TCR_CLEANER_SOURCE_REPOSITORY:?TCR_CLEANER_SOURCE_REPOSITORY is required without TCR_CLEANER_WHITELIST_ENTRIES}"
  : "${TCR_CLEANER_CHART_NAME:?TCR_CLEANER_CHART_NAME is required without TCR_CLEANER_WHITELIST_ENTRIES}"
  : "${TCR_CLEANER_CHART_VERSION:?TCR_CLEANER_CHART_VERSION is required without TCR_CLEANER_WHITELIST_ENTRIES}"
  args+=(
    "--namespace" "${TCR_CLEANER_SOURCE_NAMESPACE}"
    "--repository" "${TCR_CLEANER_SOURCE_REPOSITORY}"
    "--chart" "${TCR_CLEANER_CHART_NAME}"
    "--version" "${TCR_CLEANER_CHART_VERSION}"
  )
fi

if [[ -n "${TCR_CLEANER_COMMIT:-}" ]]; then
  args+=("--commit" "${TCR_CLEANER_COMMIT}")
fi
if [[ -n "${TCR_CLEANER_OPERATOR:-}" ]]; then
  args+=("--operator" "${TCR_CLEANER_OPERATOR}")
fi
if [[ -n "${TCR_CLEANER_REASON:-}" ]]; then
  args+=("--reason" "${TCR_CLEANER_REASON}")
fi
if [[ -n "${TCR_CLEANER_TICKET_URL:-}" ]]; then
  args+=("--ticket-url" "${TCR_CLEANER_TICKET_URL}")
fi

"${TCR_CLEANER_BINARY}" "${args[@]}"
printf 'whitelist result: %s\n' "${TCR_CLEANER_WHITELIST_RESULT}"
