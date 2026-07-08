# ADR 0009: Provider Adapter Contracts Required Before Production Binding

## Status

Accepted

## Context

The v1 CLI already has provider-independent safety logic for whitelist
registration, cleanup planning, reporting, and approved apply. Production
execution still needs two provider bindings:

- Tencent TCR listing and deletion of source chart versions.
- BlueKing Generic artifact repository reads and writes for whitelist state.

Those bindings affect deletion safety because they define timestamp fields,
pagination behavior, source identity verification, delete success semantics,
audit identifiers, authentication errors, conditional writes, and
read-after-write verification.

## Decision

Production adapters must not be inferred without exact Tencent TCR and
BlueKing Generic artifact contracts.

Until those contracts are recorded, v1 keeps production Tencent TCR and
BlueKing Generic artifact adapters blocked. Core packages may define and test
narrow interfaces and fakes, but they must not embed guessed provider payloads,
guessed CLI flags, or guessed API behavior.

Before production adapters are implemented, tracked docs must identify:

- The exact Tencent TCR list mechanism and response fields for chart version,
  `pushed_at`, `created_at`, pagination, and source repository identity.
- The exact Tencent TCR delete mechanism, success/failure semantics, and any
  request id, task id, trace id, or audit id field.
- The exact BlueKing Generic artifact get, history write, latest write,
  conditional-write support, and read-after-write verification behavior.
- Authentication and authorization failure shapes that should be redacted in
  CLI output.

If a future implementation learns these contracts, it should update or
supersede this ADR before adding production adapter code.

## Consequences

- The implemented Go CLI can ship its core safety behavior with interfaces and
  test fakes while production provider binding remains explicit future work.
- Future agents have a tracked stop rule instead of relying on chat history.
- Adapter code can be reviewed against concrete provider contracts rather than
  generic registry assumptions.
- Cleanup cannot perform real production deletion until the blocked contracts
  are resolved and wired intentionally.
