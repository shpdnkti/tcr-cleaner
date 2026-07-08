#!/usr/bin/env bash
set -euo pipefail

fail() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

is_semver_tag() {
  [[ "$1" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$ ]]
}

: "${TCR_CLEANER_VERSION:?TCR_CLEANER_VERSION is required}"

TCR_CLEANER_REPOSITORY="${TCR_CLEANER_REPOSITORY:-shpdnkti/tcr-cleaner}"
TCR_CLEANER_BIN_DIR="${TCR_CLEANER_BIN_DIR:-.tcr-cleaner/bin}"
TCR_CLEANER_BINARY="${TCR_CLEANER_BINARY:-${TCR_CLEANER_BIN_DIR}/tcr-cleaner}"

if [[ "${TCR_CLEANER_VERSION}" == "latest" ]]; then
  fail "refusing floating latest release; set a pinned semver tag such as v0.1.0"
fi

if ! is_semver_tag "${TCR_CLEANER_VERSION}"; then
  fail "TCR_CLEANER_VERSION must be a pinned semver tag such as v0.1.0"
fi

mkdir -p "${TCR_CLEANER_BIN_DIR}"

download_url="https://github.com/${TCR_CLEANER_REPOSITORY}/releases/download/${TCR_CLEANER_VERSION}/tcr-cleaner-linux-amd64"
tmp_binary="$(mktemp "${TCR_CLEANER_BIN_DIR}/tcr-cleaner.XXXXXX")"
cleanup_tmp_binary() {
  if [[ -n "${tmp_binary:-}" && -f "${tmp_binary}" ]]; then
    rm -f "${tmp_binary}"
  fi
}
trap cleanup_tmp_binary EXIT

curl --fail --location --show-error --silent --output "${tmp_binary}" "${download_url}"
chmod 0755 "${tmp_binary}"
mv "${tmp_binary}" "${TCR_CLEANER_BINARY}"
trap - EXIT

"${TCR_CLEANER_BINARY}" version
printf 'TCR_CLEANER_BINARY=%s\n' "${TCR_CLEANER_BINARY}"
