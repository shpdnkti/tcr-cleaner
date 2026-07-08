# ADR 0006: Delete Event Synchronization Is Manually Confirmed

## Status

Accepted

## Context

V1 deletes source chart versions and relies on registry delete event synchronization to remove synchronized target copies. The synchronization configuration is operational infrastructure, not cleanup data.

## Decision

Before enabling a source repository for cleanup, operators manually confirm once that delete event synchronization is configured as intended.

V1 does not validate delete event synchronization during `plan` or `apply`.

The confirmation is recorded in the source repository onboarding change ticket or operations record, not in CLI-required config.

## Consequences

- The CLI stays focused on source chart cleanup, whitelist protection, and approval artifacts.
- Cleanup correctness depends on repository onboarding discipline.
- The cleanup config lists repositories to clean, but does not become a synchronization audit record.
- If synchronization is misconfigured, source deletion can succeed without reducing target chart index pressure.
