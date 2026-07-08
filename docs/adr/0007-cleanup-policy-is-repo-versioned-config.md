# ADR 0007: Cleanup Policy Is Repo-Versioned Config

## Status

Accepted

## Context

TCR cleanup runs in BlueKing CI, but the cleanup policy controls which source repositories are scanned, how long chart versions are retained, and how much can be deleted in one run. Those values are safety-critical and should be reviewed like code.

## Decision

V1 stores cleanup policy in repo-versioned config files named by the real source TCR instance id, such as `config/tcr-abc123.yaml`.

BlueKing CI injects runtime values such as credentials, artifact paths, pipeline identifiers, and approval gates. It does not dynamically construct source repository scope, retention windows, or delete limits from pipeline variables.

## Consequences

- Cleanup policy changes go through code review and are auditable in Git.
- CI pipelines remain reusable execution wrappers instead of becoming the source of cleanup truth.
- Emergency policy changes require a config change rather than an ad hoc pipeline variable edit.
