# ADR 0005: V1 Cleans Configured Source Repositories

## Status

Accepted

## Context

All cleanup decisions are made against source chart versions. The source registry can contain multiple chart repositories, and v1 should avoid treating an entire namespace as one cleanup pool.

## Decision

V1 cleans configured source repositories. A cleanup run can include multiple repositories, but each source repository is scanned, planned, reported, and safety-checked as an explicit cleanup scope.

Source chart identity includes `source_repository` so whitelist protection and cleanup plans do not collide across repositories.

Repository delete limits are calculated independently per configured source repository, not across all repositories as one global pool.

## Consequences

- Operators can roll out cleanup repository by repository.
- Retention and per-chart limits are evaluated within the source repository that owns the chart.
- One large repository cannot consume another repository's delete budget.
- Whitelist entries and cleanup reports must include `source_repository`.
