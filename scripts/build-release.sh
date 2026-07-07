#!/usr/bin/env bash
set -euo pipefail

version="${TCR_CLEANER_VERSION:?TCR_CLEANER_VERSION is required}"
commit="$(git rev-parse --short=12 HEAD)"
build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

GOOS=linux GOARCH=amd64 go build \
  -ldflags "-X main.versionValue=${version} -X main.commitValue=${commit} -X main.buildTime=${build_time}" \
  -o dist/tcr-cleaner-linux-amd64 \
  ./cmd/tcr-cleaner
