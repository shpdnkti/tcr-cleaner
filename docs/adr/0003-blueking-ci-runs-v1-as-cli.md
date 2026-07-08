# ADR 0003: BlueKing CI Runs V1 as CLI

## Status

Accepted

## Context

TCR cleanup is an operational workflow owned by CI. Release pipelines register whitelist protection, and scheduled cleanup pipelines generate and apply reviewed cleanup plans.

## Decision

V1 runs in BlueKing CI pipelines as a command-line tool. It is not a long-running service, web console, or background daemon.

V1 uses two separate BlueKing CI pipelines:

- A release or publish pipeline registers whitelist protection after external publishing succeeds.
- A scheduled cleanup pipeline generates cleanup plans, waits for manual approval, and applies approved plans.

After the scheduled cleanup pipeline's manual approval gate passes, BlueKing CI automatically runs `tcr-cleaner apply`. Operators do not copy commands from reports and execute them by hand.

The CLI writes plan and report artifacts for pipeline review, exits non-zero on safety failures, and relies on BlueKing CI approval gates instead of interactive prompts.

## Consequences

- Pipeline YAML owns scheduling, approval, credentials, and artifact retention.
- The cleanup core remains testable as local CLI commands.
- Release protection and deletion permissions can be separated between pipelines.
- Apply execution remains auditable in BlueKing CI logs after approval.
- Any online administration UI is out of scope for v1.
