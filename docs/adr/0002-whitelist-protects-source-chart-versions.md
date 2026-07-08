# ADR 0002: Whitelist Protects Source Chart Versions

## Status

Accepted

## Context

All chart builds originate in the dev registry `tcr-gz`, then selected chart versions are synchronized to target repositories such as `tcr-sh`. Delete events can also be synchronized, so cleanup only needs to operate on the source chart version.

## Decision

V1 whitelist entries protect source chart versions identified by `source_instance_id + source_namespace + source_repository + chart_name + chart_version`.

Cleanup planning lists and evaluates source chart versions directly. Apply deletes approved source chart versions, and configured delete event synchronization propagates the delete to target repositories.

## Consequences

- A release whitelist entry can protect the same source artifact wherever it is synchronized.
- Target repositories are not cleanup identities in v1.
- Planning and apply do not need target-to-source mapping.
- Deleting a source chart version affects every target repository that receives synchronized delete events for that source.
