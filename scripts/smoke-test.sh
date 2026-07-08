#!/usr/bin/env bash
set -euo pipefail

cleanup_temp_dir=""
cleanup_workdir=""

cleanup() {
  [[ -z "${cleanup_temp_dir}" ]] || rm -rf "${cleanup_temp_dir}"
  [[ -z "${cleanup_workdir}" ]] || rm -rf "${cleanup_workdir}"
}
trap cleanup EXIT

log() {
  printf '[tcr-cleaner-smoke] %s\n' "$*"
}

fail() {
  printf '[tcr-cleaner-smoke] ERROR: %s\n' "$*" >&2
  exit 1
}

require_env() {
  local name="$1"
  [[ -n "${!name:-}" ]] || fail "${name} is required"
}

require_file() {
  local path="$1"
  local label="$2"
  [[ -s "${path}" ]] || fail "${label} was not written: ${path}"
}

run_probe() {
  local label="$1"
  local var_name="$2"
  local command="${!var_name:-}"
  [[ -n "${command}" ]] || fail "${var_name} is required"

  log "running ${label}"
  sh -c "${command}"
}

extract_first_audit_id() {
  local path="$1"
  local line
  line="$(grep -E '"audit_id"[[:space:]]*:[[:space:]]*"[^"]+"' "${path}" | head -n 1 || true)"
  [[ -n "${line}" ]] || return 0
  printf '%s\n' "${line}" | sed 's/.*"audit_id"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/'
}

download_binary() {
  local target_dir="$1"
  local version="$2"
  local url="${TCR_CLEANER_RELEASE_URL:-}"

  if [[ -z "${url}" ]]; then
    local repository="${TCR_CLEANER_REPOSITORY:-shpdnkti/tcr-cleaner}"
    url="https://github.com/${repository}/releases/download/${version}/tcr-cleaner-linux-amd64"
  fi

  local binary="${target_dir}/tcr-cleaner"
  curl -fsSL "${url}" -o "${binary}"
  chmod +x "${binary}"
  printf '%s\n' "${binary}"
}

main() {
  require_env TCR_CLEANER_CONFIG

  local binary="${TCR_CLEANER_BINARY:-}"
  if [[ -z "${binary}" ]]; then
    require_env TCR_CLEANER_VERSION
    cleanup_temp_dir="$(mktemp -d "${TMPDIR:-/tmp}/tcr-cleaner-smoke.XXXXXX")"
    log "downloading pinned binary ${TCR_CLEANER_VERSION}"
    binary="$(download_binary "${cleanup_temp_dir}" "${TCR_CLEANER_VERSION}")"
  fi
  [[ -x "${binary}" ]] || fail "TCR_CLEANER_BINARY is not executable: ${binary}"

  local workdir="${TCR_CLEANER_SMOKE_WORKDIR:-}"
  if [[ -z "${workdir}" ]]; then
    cleanup_workdir="$(mktemp -d "${TMPDIR:-/tmp}/tcr-cleaner-smoke-artifacts.XXXXXX")"
    workdir="${cleanup_workdir}"
  else
    mkdir -p "${workdir}"
  fi

  export TCR_CLEANER_SMOKE_BINARY="${binary}"
  export TCR_CLEANER_SMOKE_CONFIG="${TCR_CLEANER_CONFIG}"
  export TCR_CLEANER_SMOKE_NOOP_PLAN_PATH="${TCR_CLEANER_SMOKE_NOOP_PLAN_PATH:-${workdir}/cleanup-plan.json}"
  export TCR_CLEANER_SMOKE_NOOP_REPORT_PATH="${TCR_CLEANER_SMOKE_NOOP_REPORT_PATH:-${workdir}/cleanup-report.md}"
  export TCR_CLEANER_SMOKE_APPLY_RESULT_PATH="${TCR_CLEANER_SMOKE_APPLY_RESULT_PATH:-${workdir}/cleanup-apply-result.json}"
  export TCR_CLEANER_SMOKE_APPLY_REPORT_PATH="${TCR_CLEANER_SMOKE_APPLY_REPORT_PATH:-${workdir}/cleanup-apply-report.md}"

  log "checking binary version"
  "${binary}" version

  log "validating config"
  "${binary}" validate-config --config "${TCR_CLEANER_CONFIG}" >/dev/null

  run_probe "Tencent TCR non-deleting access probe" TCR_CLEANER_SMOKE_TCR_PROBE_CMD
  run_probe "BlueKing Generic artifact read probe" TCR_CLEANER_SMOKE_ARTIFACT_READ_CMD
  run_probe "BlueKing Generic artifact write probe" TCR_CLEANER_SMOKE_ARTIFACT_WRITE_CMD

  run_probe "no-op cleanup plan" TCR_CLEANER_SMOKE_NOOP_PLAN_CMD
  require_file "${TCR_CLEANER_SMOKE_NOOP_PLAN_PATH}" "no-op cleanup-plan.json"
  require_file "${TCR_CLEANER_SMOKE_NOOP_REPORT_PATH}" "no-op cleanup-report.md"
  if ! grep -Eq '"delete_chart_versions"[[:space:]]*:[[:space:]]*0' "${TCR_CLEANER_SMOKE_NOOP_PLAN_PATH}"; then
    fail "no-op cleanup-plan.json must have summary.delete_chart_versions equal to 0"
  fi
  if ! grep -Eq '"actions"[[:space:]]*:[[:space:]]*(\[\]|null)' "${TCR_CLEANER_SMOKE_NOOP_PLAN_PATH}"; then
    fail "no-op cleanup-plan.json must have no actions"
  fi

  local require_sandbox_delete="${TCR_CLEANER_SMOKE_REQUIRE_SANDBOX_DELETE:-1}"
  if [[ "${require_sandbox_delete}" == "1" || -n "${TCR_CLEANER_SMOKE_SANDBOX_APPLY_CMD:-}" ]]; then
    [[ "${TCR_CLEANER_SMOKE_ALLOW_DELETE:-}" == "controlled-sandbox" ]] || fail "set TCR_CLEANER_SMOKE_ALLOW_DELETE=controlled-sandbox before sandbox deletion smoke"
    run_probe "controlled sandbox apply" TCR_CLEANER_SMOKE_SANDBOX_APPLY_CMD
    require_file "${TCR_CLEANER_SMOKE_APPLY_RESULT_PATH}" "cleanup-apply-result.json"
    require_file "${TCR_CLEANER_SMOKE_APPLY_REPORT_PATH}" "cleanup-apply-report.md"

    local audit_id
    audit_id="$(extract_first_audit_id "${TCR_CLEANER_SMOKE_APPLY_RESULT_PATH}")"
    [[ -n "${audit_id}" ]] || fail "controlled sandbox apply did not capture an audit_id"
    log "captured sandbox delete audit id: ${audit_id}"
  else
    log "controlled sandbox apply skipped by TCR_CLEANER_SMOKE_REQUIRE_SANDBOX_DELETE=0"
  fi

  log "Smoke test completed"
}

main "$@"
