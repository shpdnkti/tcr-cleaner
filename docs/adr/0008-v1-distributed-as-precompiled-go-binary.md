# ADR 0008: V1 Distributed as Precompiled Go Binary

## Status

Accepted

## Context

The cleanup CLI runs inside BlueKing CI. Cleanup runs should be simple and repeatable, with as few runtime dependencies as possible.

## Decision

V1 is implemented and distributed as a precompiled Go binary published on the repository's release page.

The binary is built and uploaded by this repository's release pipeline when a release tag is created. Operators do not manually upload or replace binary release assets.

The release pipeline gates publication on gofmt checks, `go test ./...`, `go vet ./...`, and a `linux-amd64` build. V1 does not require binary signing or SLSA provenance.

BlueKing CI downloads a pinned release version and executes it. The pinned version is a semver-style tag such as `v0.1.0`, stored in repo-versioned pipeline config or repo config, and the pipeline derives the release download URL from that version. CI does not build the CLI from source during cleanup runs and does not use a floating `latest` release or ad hoc binary URL.

V1 only requires a `linux-amd64` release binary.

If the pinned release binary cannot be downloaded, the pipeline fails. It does not fall back to a cached older binary, local binary, or source build.

V1 does not require checksum verification for the downloaded binary.

BlueKing CI may print the binary version for audit, but v1 does not require the pipeline to compare that output against the pinned version or fail on mismatch.

## Consequences

- Cleanup jobs avoid Python packaging or source-build dependency drift.
- Release creation becomes the packaging boundary for the CLI.
- Manual binary uploads are avoided; the repository release pipeline owns release asset creation.
- Release publication has basic Go quality gates before the binary is uploaded.
- Binary provenance depends on the repository release process and pinned release version rather than checksum verification in v1.
- CLI upgrades are reviewed as version bumps in repo-managed configuration.
- CLI release tags follow semver-style naming.
- Non-Linux or non-amd64 builds can be added later if another execution environment needs them.
- Version output is an audit aid, not an additional release gate in v1.
- Availability of the pinned release artifact is required for cleanup execution.
