# ADR 0004: Whitelist Stored in BlueKing Generic Artifact Repository

## Status

Accepted

## Context

The release pipeline must persist whitelist protection after external publishing, and the scheduled cleanup pipeline must read the same whitelist later. The store must work across pipelines, keep an auditable history, and avoid coupling protection state to a developer workstation or a single pipeline run.

## Decision

V1 stores whitelist files in a BlueKing or BlueKing CI Generic artifact repository.

The current whitelist is stored under a real cloud TCR instance id environment segment such as `whitelist/tcr-abc123/latest.json`. Every update also writes an immutable history snapshot under the matching history prefix, such as `whitelist/tcr-abc123/history/`.

`whitelist add` handles concurrent release pipelines by merging with the current `latest.json` and using a conditional write when the repository exposes an ETag, generation, version, or similar mechanism. If conditional writes are unavailable, it must read back `latest.json` after upload and verify the requested entry is present. Failure to prove the entry is present is a failed whitelist registration.

V1 does not clean whitelist history snapshots. History is retained as the audit trail for protection changes.

## Consequences

- Release and cleanup pipelines can share whitelist state without committing back to Git.
- Pipeline permissions can separate whitelist write access from cleanup execution.
- Normal pipeline artifacts are not used as the source of truth because they may expire and are awkward to read across pipelines.
- Concurrent release pipelines retry instead of silently overwriting each other's whitelist entries.
- History retention is intentionally conservative in v1; artifact repository cleanup can be designed later if needed.
