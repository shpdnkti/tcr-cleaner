# ADR 0001: V1 Cleans Chart Versions Only

## Status

Accepted

## Context

Internal CI continuously produces chart and image artifacts. These artifacts originate in the dev TCR instance, then flow to production target repositories. The production chart index has become slow because too many chart versions are retained.

Already released external software must not be affected. The trusted cleanup identity is the source chart version: `source_instance_id + source_namespace + source_repository + chart_name + chart_version`.

Although container images may be discoverable by rendering charts with `helm template`, v1 does not need image deletion to solve the immediate chart index problem. Deleting images also has a larger blast radius because one chart may reference multiple images and the same image may be shared by multiple chart versions.

## Decision

V1 deletes only chart versions. It issues deletion against source chart versions, and configured delete event synchronization propagates those deletes to target repositories.

V1 does not delete container images. It may collect image references as report-only data in the future, but image deletion is deferred to a later design.

V1 protects chart versions by whitelist, recent retention window, latest-per-chart retention, and fail-closed metadata handling.

## Consequences

- The first release directly addresses chart index slowdown through source chart cleanup plus delete event synchronization.
- The safety model is simpler because deletion decisions are made at source chart version granularity.
- Image storage growth is not solved by v1.
- A later image cleanup design can reuse the protected chart set and add `helm template` based image reference extraction.
